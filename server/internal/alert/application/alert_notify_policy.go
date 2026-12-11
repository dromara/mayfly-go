package application

import (
	"context"
	"encoding/json"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/internal/alert/imsg"
	labelapp "mayfly-go/internal/label/application"
	labelentity "mayfly-go/internal/label/domain/entity"
	msgapp "mayfly-go/internal/msg/application"
	msgentity "mayfly-go/internal/msg/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"strings"
)

// AlertNotifyPolicy 通知策略应用接口
type AlertNotifyPolicy interface {
	base.App[*entity.AlertNotifyPolicy]

	SaveAlertNotifyPolicy(ctx context.Context, policy *entity.AlertNotifyPolicy) error
	GetAlertNotifyPolicyList(condition *entity.AlertNotifyPolicyQuery, orderBy ...string) (*model.PageResult[*entity.AlertNotifyPolicy], error)
	DeleteNotifyPolicy(ctx context.Context, id uint64) error
	ChangeStatus(ctx context.Context, id uint64, status int8) error

	// ListEnabledWithLabels 返回所有启用策略并回填各策略的 MatchLabels（JSON）。
	// 调用方（告警引擎）拿到列表后用 matchRuleLabelsMap 自行匹配，
	// 与静默/升级策略的匹配方式保持一致，且便于引擎按周期缓存避免逐次通知全量查库
	ListEnabledWithLabels(ctx context.Context) ([]*entity.AlertNotifyPolicy, error)

	// GetChannelDistribution 按渠道统计关联的启用策略数（概览用）
	GetChannelDistribution(ctx context.Context) (map[string]int64, error)
}

type alertNotifyPolicyAppImpl struct {
	base.AppImpl[*entity.AlertNotifyPolicy, repository.AlertNotifyPolicy]

	labelBindingApp labelapp.LabelBinding `inject:"T"`
	msgChannelApp   msgapp.MsgChannel     `inject:"T"`
}

var _ AlertNotifyPolicy = (*alertNotifyPolicyAppImpl)(nil)

func (a *alertNotifyPolicyAppImpl) SaveAlertNotifyPolicy(ctx context.Context, policy *entity.AlertNotifyPolicy) error {
	if err := validateAlertNotifyPolicy(ctx, policy); err != nil {
		return err
	}

	// 提取 matchLabels 用于保存标签绑定，然后清空实体中的瞬态字段
	matchLabelsJSON := policy.MatchLabels
	policy.MatchLabels = ""

	var err error
	if policy.Id == 0 {
		err = a.Insert(ctx, policy)
	} else {
		err = a.UpdateById(ctx, policy)
	}
	if err != nil {
		return err
	}

	// 保存标签绑定到 t_label_binding 表
	if matchLabelsJSON != "" && matchLabelsJSON != "{}" {
		var labels map[string]string
		if err := json.Unmarshal([]byte(matchLabelsJSON), &labels); err == nil && len(labels) > 0 {
			if err := a.labelBindingApp.SaveBindingsByLabels(ctx, labelentity.LabelTargetAlertNotifyPolicy, policy.Id, labels); err != nil {
				return err
			}
		}
	} else {
		if err := a.labelBindingApp.DeleteByTarget(ctx, labelentity.LabelTargetAlertNotifyPolicy, policy.Id); err != nil {
			return err
		}
	}

	// 回填 MatchLabels 以便 API 响应包含标签信息
	policy.MatchLabels = matchLabelsJSON
	return nil
}

func (a *alertNotifyPolicyAppImpl) GetAlertNotifyPolicyList(condition *entity.AlertNotifyPolicyQuery, orderBy ...string) (*model.PageResult[*entity.AlertNotifyPolicy], error) {
	return a.GetRepo().GetAlertNotifyPolicyList(condition, orderBy...)
}

func (a *alertNotifyPolicyAppImpl) DeleteNotifyPolicy(ctx context.Context, id uint64) error {
	if _, err := a.GetById(id); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrNotifyPolicyNotFound, "id", id)
	}
	if err := a.labelBindingApp.DeleteByTarget(ctx, labelentity.LabelTargetAlertNotifyPolicy, id); err != nil {
		return err
	}
	return a.DeleteById(ctx, id)
}

func (a *alertNotifyPolicyAppImpl) ChangeStatus(ctx context.Context, id uint64, status int8) error {
	policy, err := a.GetById(id)
	if err != nil {
		return errorx.NewBizI(ctx, imsg.ErrNotifyPolicyNotFound, "id", id)
	}
	if status != entity.AlertNotifyPolicyStatusEnable && status != entity.AlertNotifyPolicyStatusDisable {
		return errorx.NewBizI(ctx, imsg.ErrRuleStatusInvalid)
	}
	policy.Status = status
	return a.UpdateById(ctx, policy)
}

// ListEnabledWithLabels 返回所有启用策略并回填各策略的 MatchLabels（JSON）。
// 标签绑定批量加载（一次查询代替 N 次）；回填后的标签值由调用方用 parseRuleLabels 解析。
// 匹配语义：策略 MatchLabels 为空匹配所有事件，非空要求事件标签包含其全部键值对（AND 子集）
func (a *alertNotifyPolicyAppImpl) ListEnabledWithLabels(ctx context.Context) ([]*entity.AlertNotifyPolicy, error) {
	policies, err := a.GetRepo().ListEnabled()
	if err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, nil
	}

	// 批量加载所有启用策略的标签绑定
	policyIds := make([]uint64, len(policies))
	for i, p := range policies {
		policyIds[i] = p.Id
	}
	allLabels, err := a.labelBindingApp.ListByTargets(ctx, labelentity.LabelTargetAlertNotifyPolicy, policyIds)
	if err != nil {
		return nil, err
	}

	for _, p := range policies {
		if labels := bindingsToMap(allLabels[p.Id]); len(labels) > 0 {
			b, err := json.Marshal(labels)
			if err != nil {
				return nil, err
			}
			p.MatchLabels = string(b)
		}
	}
	return policies, nil
}

func (a *alertNotifyPolicyAppImpl) GetChannelDistribution(ctx context.Context) (map[string]int64, error) {
	policies, err := a.GetRepo().ListEnabled()
	if err != nil {
		return nil, err
	}
	channelIds := collectChannelIds(policies)
	if len(channelIds) == 0 {
		return map[string]int64{}, nil
	}
	// 只取名称列。渠道被删除后查不出来，该渠道因此不计入分布（与旧 INNER JOIN 同义）
	channels, err := a.msgChannelApp.GetByIds(channelIds, "name")
	if err != nil {
		return nil, err
	}
	return channelDistribution(policies, channels), nil
}

// collectChannelIds 汇总各策略引用的渠道 id（去重，避免向 GetByIds 传重复值）
func collectChannelIds(policies []*entity.AlertNotifyPolicy) []uint64 {
	seen := make(map[uint64]struct{})
	ids := make([]uint64, 0, len(policies))
	for _, policy := range policies {
		for _, channelId := range policy.ChannelIds {
			if _, ok := seen[channelId]; ok {
				continue
			}
			seen[channelId] = struct{}{}
			ids = append(ids, channelId)
		}
	}
	return ids
}

// channelDistribution 聚合出「渠道名 -> 引用它的启用策略数」。
//
// 为什么在 Go 侧算而不是 SQL JOIN：渠道与策略的关系存在 t_alert_notify_policy.channel_ids
// （JSON 列表）里，从来没有中间表。此处曾 JOIN 一张从未建过的 t_alert_notify_policy_channel，
// 于是每次打开告警概览 MySQL 都报「Table doesn't exist」刷进日志，而调用方把错误吞掉，
// 界面上只剩一个空标题的区块。改在内存聚合还顺带绕开了 JSON 函数的方言差异
// （原生 SQL 只能取 MySQL/PG/SQLite 的交集，JSON 展开不在交集内）。
//
// policies 须是启用且未删除的策略；channels 是按 id 加载好的渠道，顺序无关。
func channelDistribution(policies []*entity.AlertNotifyPolicy, channels []*msgentity.MsgChannel) map[string]int64 {
	nameOf := make(map[uint64]string, len(channels))
	for _, channel := range channels {
		nameOf[channel.Id] = channel.Name
	}
	// 口径是「渠道名 → 引用它的启用策略数」，按「策略 × 渠道名」去重计数：
	// 同一条策略引用了两个同名渠道时只算它覆盖了这个渠道名一次——渠道名没有唯一约束、
	// 重名真实存在，若先按渠道 id 累加再按名合并，这样的策略会被重复计数
	dist := make(map[string]int64, len(channels))
	for _, policy := range policies {
		seen := make(map[string]struct{}, len(policy.ChannelIds))
		for _, channelId := range policy.ChannelIds {
			name, ok := nameOf[channelId]
			if !ok {
				// 渠道已删除（查不出来）不计入，与旧 INNER JOIN 同义
				continue
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			dist[name]++
		}
	}
	return dist
}

// validateAlertNotifyPolicy 通知策略保存校验
func validateAlertNotifyPolicy(ctx context.Context, policy *entity.AlertNotifyPolicy) error {
	if strings.TrimSpace(policy.Name) == "" {
		return errorx.NewBizI(ctx, imsg.ErrNotifyPolicyNameRequired)
	}
	if policy.Status != entity.AlertNotifyPolicyStatusEnable && policy.Status != entity.AlertNotifyPolicyStatusDisable {
		return errorx.NewBizI(ctx, imsg.ErrRuleStatusInvalid)
	}
	if len(policy.ChannelIds) == 0 && len(policy.ReceiverIds) == 0 {
		return errorx.NewBizI(ctx, imsg.ErrNotifyPolicyChannelRequired)
	}

	if policy.MatchLabels != "" && policy.MatchLabels != "{}" {
		var labels map[string]string
		if err := json.Unmarshal([]byte(policy.MatchLabels), &labels); err != nil {
			return errorx.NewBizI(ctx, imsg.ErrNotifyPolicyMatchLabelsInvalid)
		}
	}
	return nil
}
