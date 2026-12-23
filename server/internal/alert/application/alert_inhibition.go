package application

import (
	"context"
	"encoding/json"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/internal/alert/imsg"
	labelapp "mayfly-go/internal/label/application"
	labelentity "mayfly-go/internal/label/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"strings"
	"sync"
	"time"
)

// inhibitionCacheTTL 启用抑制规则列表缓存时长。
// 引擎对每个活跃事件都会调用 IsInhibited，逐次全量查库会放大为 O(N*M) 次查询；
// 本实例内的配置变更通过 invalidateInhibitionsCache 立即失效
const inhibitionCacheTTL = 60 * time.Second

type AlertInhibition interface {
	base.App[*entity.AlertInhibition]

	SaveAlertInhibition(ctx context.Context, inhibition *entity.AlertInhibition) error
	GetAlertInhibitionList(condition *entity.AlertInhibitionQuery, orderBy ...string) (*model.PageResult[*entity.AlertInhibition], error)
	ChangeStatus(ctx context.Context, id uint64, status int8) error
	DeleteInhibition(ctx context.Context, id uint64) error
	// IsInhibited 检查目标事件是否被源事件抑制
	IsInhibited(sourceEvent *entity.AlertEvent, targetEvent *entity.AlertEvent) bool
}

type alertInhibitionAppImpl struct {
	base.AppImpl[*entity.AlertInhibition, repository.AlertInhibition]
	labelBindingApp labelapp.LabelBinding `inject:"T"`

	inhibitionsMu      sync.Mutex
	inhibitionsCache   []*entity.AlertInhibition
	inhibitionsCacheAt time.Time
}

var _ AlertInhibition = (*alertInhibitionAppImpl)(nil)

func (a *alertInhibitionAppImpl) SaveAlertInhibition(ctx context.Context, inhibition *entity.AlertInhibition) error {
	if err := validateAlertInhibition(ctx, inhibition); err != nil {
		return err
	}

	if inhibition.Id == 0 {
		if err := a.Insert(ctx, inhibition); err != nil {
			return err
		}
	} else if err := a.GetRepo().UpdateAllColumns(ctx, inhibition); err != nil {
		return err
	}

	// 全量覆盖源/目标标签绑定：SaveBindingsByLabels 对空集自动清空旧绑定，
	// 无需前置 DeleteByTarget，也避免“先删后写失败”导致旧绑定丢失且错误被吞
	if err := saveTargetLabelBindings(ctx, a.labelBindingApp, labelentity.LabelTargetAlertInhibitionSource, labelTargetCode(inhibition.Id), inhibition.SourceMatch); err != nil {
		return err
	}
	if err := saveTargetLabelBindings(ctx, a.labelBindingApp, labelentity.LabelTargetAlertInhibitionTarget, labelTargetCode(inhibition.Id), inhibition.TargetMatch); err != nil {
		return err
	}

	a.invalidateInhibitionsCache()
	return nil
}

func (a *alertInhibitionAppImpl) GetAlertInhibitionList(condition *entity.AlertInhibitionQuery, orderBy ...string) (*model.PageResult[*entity.AlertInhibition], error) {
	return a.GetRepo().GetAlertInhibitionList(condition, orderBy...)
}

func (a *alertInhibitionAppImpl) ChangeStatus(ctx context.Context, id uint64, status int8) error {
	if status != entity.AlertInhibitionStatusEnable && status != entity.AlertInhibitionStatusDisable {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionStatusInvalid)
	}
	if _, err := a.GetById(id); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionNotFound, "id", id)
	}
	if err := a.GetRepo().UpdateById(ctx, &entity.AlertInhibition{
		Model:  model.Model{Id: id},
		Status: status,
	}, "status"); err != nil {
		return err
	}
	a.invalidateInhibitionsCache()
	return nil
}

func (a *alertInhibitionAppImpl) DeleteInhibition(ctx context.Context, id uint64) error {
	if _, err := a.GetById(id); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionNotFound, "id", id)
	}
	// 清理源标签绑定记录
	if err := a.labelBindingApp.DeleteByTarget(ctx, labelentity.LabelTargetAlertInhibitionSource, labelTargetCode(id)); err != nil {
		return err
	}
	// 清理目标标签绑定记录
	if err := a.labelBindingApp.DeleteByTarget(ctx, labelentity.LabelTargetAlertInhibitionTarget, labelTargetCode(id)); err != nil {
		return err
	}
	if err := a.GetRepo().DeleteById(ctx, id); err != nil {
		return err
	}
	a.invalidateInhibitionsCache()
	return nil
}

// IsInhibited 检查目标事件是否被源事件抑制
// 逻辑：遍历所有启用的抑制规则，检查是否满足抑制条件
func (a *alertInhibitionAppImpl) IsInhibited(sourceEvent *entity.AlertEvent, targetEvent *entity.AlertEvent) bool {
	inhibitions := a.listEnabledInhibitions()
	if len(inhibitions) == 0 {
		return false
	}

	sourceLabels := parseRuleLabels(sourceEvent.Labels)
	targetLabels := parseRuleLabels(targetEvent.Labels)

	for _, inh := range inhibitions {
		if checkInhibition(inh, sourceLabels, targetLabels) {
			return true
		}
	}
	return false
}

// listEnabledInhibitions 带 TTL 缓存读取启用抑制规则；查询失败时沿用上次缓存（fail-safe 不抑制）
func (a *alertInhibitionAppImpl) listEnabledInhibitions() []*entity.AlertInhibition {
	a.inhibitionsMu.Lock()
	defer a.inhibitionsMu.Unlock()

	if !a.inhibitionsCacheAt.IsZero() && time.Since(a.inhibitionsCacheAt) < inhibitionCacheTTL {
		return a.inhibitionsCache
	}
	inhibitions, err := a.GetRepo().ListEnabled()
	if err != nil {
		logx.Errorf("[alert] list enabled inhibitions error: %s", err.Error())
		return a.inhibitionsCache
	}
	a.inhibitionsCache = inhibitions
	a.inhibitionsCacheAt = time.Now()
	return inhibitions
}

func (a *alertInhibitionAppImpl) invalidateInhibitionsCache() {
	a.inhibitionsMu.Lock()
	a.inhibitionsCache = nil
	a.inhibitionsCacheAt = time.Time{}
	a.inhibitionsMu.Unlock()
}

// validateAlertInhibition 抑制规则保存校验并归一化 Equal。
// 源/目标匹配器为空或非法会让规则永不生效；Equal 非法会让抑制范围被静默丢弃
func validateAlertInhibition(ctx context.Context, inhibition *entity.AlertInhibition) error {
	if strings.TrimSpace(inhibition.Name) == "" {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionNameRequired)
	}
	if inhibition.Status != entity.AlertInhibitionStatusEnable && inhibition.Status != entity.AlertInhibitionStatusDisable {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionStatusInvalid)
	}
	sourceMatch, err := parseLabelBindingJSON(inhibition.SourceMatch)
	if err != nil || len(sourceMatch) == 0 {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionMatchLabelsInvalid)
	}
	targetMatch, err := parseLabelBindingJSON(inhibition.TargetMatch)
	if err != nil || len(targetMatch) == 0 {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionMatchLabelsInvalid)
	}
	return validateInhibitionEqual(ctx, inhibition)
}

// validateInhibitionEqual 校验并归一化相等标签为去重后的 JSON 字符串数组
func validateInhibitionEqual(ctx context.Context, inhibition *entity.AlertInhibition) error {
	trimmed := strings.TrimSpace(inhibition.Equal)
	if trimmed == "" || trimmed == "null" {
		inhibition.Equal = "[]"
		return nil
	}
	var equal []string
	if err := json.Unmarshal([]byte(trimmed), &equal); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionEqualInvalid)
	}
	seen := make(map[string]struct{}, len(equal))
	keys := make([]string, 0, len(equal))
	for _, key := range equal {
		key = strings.TrimSpace(key)
		if key == "" {
			return errorx.NewBizI(ctx, imsg.ErrInhibitionEqualInvalid)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	normalized, err := json.Marshal(keys)
	if err != nil {
		return errorx.NewBizI(ctx, imsg.ErrInhibitionEqualInvalid)
	}
	inhibition.Equal = string(normalized)
	return nil
}

// checkInhibition 检查单条抑制规则是否满足
func checkInhibition(inh *entity.AlertInhibition, sourceLabels, targetLabels map[string]string) bool {
	// 解析源匹配标签
	sourceMatch, err := parseLabelBindingJSON(inh.SourceMatch)
	if err != nil || len(sourceMatch) == 0 {
		return false
	}
	// 解析目标匹配标签
	targetMatch, err := parseLabelBindingJSON(inh.TargetMatch)
	if err != nil || len(targetMatch) == 0 {
		return false
	}
	// 解析相等标签
	var equal []string
	if trimmed := strings.TrimSpace(inh.Equal); trimmed != "" && trimmed != "null" {
		if err := json.Unmarshal([]byte(trimmed), &equal); err != nil {
			equal = nil
		}
	}

	// 检查源事件是否匹配源匹配器
	if !matchLabels(sourceMatch, sourceLabels) {
		return false
	}
	// 检查目标事件是否匹配目标匹配器
	if !matchLabels(targetMatch, targetLabels) {
		return false
	}
	// 检查相等标签
	for _, key := range equal {
		if sourceLabels[key] != targetLabels[key] {
			return false
		}
	}

	return true
}

// matchLabels 检查 labels 是否匹配 matchers（所有 matcher 都必须满足）
func matchLabels(matchers, labels map[string]string) bool {
	if len(matchers) == 0 {
		return false
	}
	for k, v := range matchers {
		if labels[k] != v {
			return false
		}
	}
	return true
}
