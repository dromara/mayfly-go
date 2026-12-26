package application

import (
	"context"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/internal/alert/domain/service"
	"mayfly-go/internal/alert/imsg"
	labelapp "mayfly-go/internal/label/application"
	labelentity "mayfly-go/internal/label/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"sort"
	"strings"
	"sync"
	"time"
)

type AlertEscalation interface {
	base.App[*entity.AlertEscalation]

	SaveAlertEscalation(ctx context.Context, escalation *entity.AlertEscalation) error
	GetAlertEscalationList(ctx context.Context, condition *entity.AlertEscalationQuery, orderBy ...string) (*model.PageResult[*entity.AlertEscalation], error)
	DeleteEscalation(ctx context.Context, id uint64) error
	StartEscalationLoop(ctx context.Context)
	StopEscalationLoop()
}

// eventLockEntry 事件级锁条目：引用计数归零后从 map 移除
// （sync.Map 无法安全清理：解锁后 delete 时可能已有等待者持有旧锁，新调用会新建另一把锁并发进入）
type eventLockEntry struct {
	mu   sync.Mutex
	refs int
}

type alertEscalationAppImpl struct {
	base.AppImpl[*entity.AlertEscalation, repository.AlertEscalation]

	eventApp        AlertEvent            `inject:"T"`
	notifier        service.AlertNotifier `inject:"T"`
	ruleApp         AlertRule             `inject:"T"`
	labelBindingApp labelapp.LabelBinding `inject:"T"`

	// 事件级锁，防止多个升级策略并发修改同一事件的 EscalationLvl
	eventLocksMu sync.Mutex
	eventLocks   map[uint64]*eventLockEntry

	// 升级扫描并发限制
	escSem chan struct{}
}

var _ AlertEscalation = (*alertEscalationAppImpl)(nil)

func (a *alertEscalationAppImpl) SaveAlertEscalation(ctx context.Context, escalation *entity.AlertEscalation) error {
	if err := validateAlertEscalation(ctx, escalation); err != nil {
		return err
	}
	// 保存前按 DelayMinutes 递增排序，确保升级链有序
	sort.Slice(escalation.Rules, func(i, j int) bool {
		return escalation.Rules[i].DelayMinutes < escalation.Rules[j].DelayMinutes
	})

	// 提取 matchLabels 用于保存标签绑定，然后清空实体中的瞬态字段
	matchLabelsJSON := escalation.MatchLabels
	escalation.MatchLabels = ""

	if escalation.Id == 0 {
		if err := a.Insert(ctx, escalation); err != nil {
			return err
		}
	} else if err := a.GetRepo().UpdateAllColumns(ctx, escalation); err != nil {
		return err
	}

	// 仅当 MatchLabels 显式提供时才更新标签绑定（避免 ChangeStatus 等操作误清空）；
	// 显式提供时全量覆盖，空集（"{}"/"null"）会清空旧绑定
	if matchLabelsJSON != "" {
		if err := saveTargetLabelBindings(ctx, a.labelBindingApp, labelentity.LabelTargetAlertEscalation, labelTargetCode(escalation.Id), matchLabelsJSON); err != nil {
			return err
		}
	}

	// 回填 MatchLabels 以便 API 响应包含标签信息
	escalation.MatchLabels = matchLabelsJSON
	return nil
}

func (a *alertEscalationAppImpl) DeleteEscalation(ctx context.Context, id uint64) error {
	if _, err := a.GetById(ctx, id); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrEscalationNotFound, "id", id)
	}
	// 清理标签绑定记录
	if err := a.labelBindingApp.DeleteByTarget(ctx, labelentity.LabelTargetAlertEscalation, labelTargetCode(id)); err != nil {
		return err
	}
	return a.DeleteById(ctx, id)
}

// validateAlertEscalation 升级策略保存校验。
//
// 延迟分钟数为 0 会让第一级升级在事件创建后的首次扫描立即触发（等于跳过升级语义）；
// 某级别既无渠道又无接收人则该级别永远不会产生通知，但升级级别仍会推进，
// 导致后续级别被误判为"已升级过"，因此两者都必须拒绝。
func validateAlertEscalation(ctx context.Context, escalation *entity.AlertEscalation) error {
	if strings.TrimSpace(escalation.Name) == "" {
		return errorx.NewBizI(ctx, imsg.ErrEscalationNameRequired)
	}
	if escalation.Status != entity.AlertEscalationStatusEnable && escalation.Status != entity.AlertEscalationStatusDisable {
		return errorx.NewBizI(ctx, imsg.ErrEscalationStatusInvalid)
	}
	if len(escalation.Rules) == 0 {
		return errorx.NewBizI(ctx, imsg.ErrEscalationRulesRequired)
	}
	for i, rule := range escalation.Rules {
		index := i + 1
		if rule.DelayMinutes <= 0 {
			return errorx.NewBizI(ctx, imsg.ErrEscalationRuleDelayInvalid, "index", index)
		}
		if len(rule.ChannelIds) == 0 && len(rule.ReceiverIds) == 0 {
			return errorx.NewBizI(ctx, imsg.ErrEscalationRuleReceiverRequired, "index", index)
		}
	}
	if _, err := parseLabelBindingJSON(escalation.MatchLabels); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrEscalationMatchLabelsInvalid)
	}
	return nil
}

func (a *alertEscalationAppImpl) GetAlertEscalationList(ctx context.Context, condition *entity.AlertEscalationQuery, orderBy ...string) (*model.PageResult[*entity.AlertEscalation], error) {
	return a.GetRepo().GetAlertEscalationList(ctx, condition, orderBy...)
}

func (a *alertEscalationAppImpl) StartEscalationLoop(ctx context.Context) {
	logx.Info("[alert] start escalation scan loop")
	// 初始化升级扫描信号量（最多同时扫描 5 个策略）
	if a.escSem == nil {
		a.escSem = make(chan struct{}, 5)
	}
	// 使用分布式锁调度，多实例部署时只有一个实例执行升级扫描
	_ = taskx.BindCronTaskWithLock("alert-escalation", "@every 1m", 50*time.Second, true, func() {
		defer gox.Recover()
		a.scanEscalations(ctx)
	})
}

func (a *alertEscalationAppImpl) StopEscalationLoop() {
	taskx.UnbindCronTask("alert-escalation")
}

func (a *alertEscalationAppImpl) scanEscalations(ctx context.Context) {
	escalations, err := a.GetRepo().ListEnabled(ctx)
	if err != nil {
		logx.Errorf("[alert] list escalations error: %s", err.Error())
		return
	}
	if len(escalations) == 0 {
		return
	}

	// 一次性加载所有启用规则（避免每个策略重复查询）
	rules, err := a.ruleApp.ListEnabled(ctx)
	if err != nil {
		logx.Errorf("[alert] scan escalations list rules error: %s", err.Error())
		return
	}

	// 批量加载所有升级策略的标签绑定（一次查询代替 N 次）
	escCodes := make([]string, len(escalations))
	for i, e := range escalations {
		escCodes[i] = labelTargetCode(e.Id)
	}
	allLabels, err := a.labelBindingApp.ListByTargets(context.Background(), labelentity.LabelTargetAlertEscalation, escCodes)
	if err != nil {
		logx.Errorf("[alert] scan escalations load labels error: %s", err.Error())
		return
	}

	for _, esc := range escalations {
		e := esc // capture loop variable
		escLabels := bindingsToMap(allLabels[labelTargetCode(e.Id)])
		a.escSem <- struct{}{}
		gox.Go(func() {
			defer func() { <-a.escSem }()
			a.processEscalation(ctx, e, escLabels, rules)
		}, func(err error) {
			logx.ErrorTrace("[alert] process escalation error", err)
		})
	}
}

func (a *alertEscalationAppImpl) processEscalation(ctx context.Context, esc *entity.AlertEscalation, escLabels map[string]string, rules []*entity.AlertRule) {
	for _, rule := range rules {
		// 标签匹配：升级策略的 matchLabels 为空则匹配所有规则，非空则要求规则标签包含升级策略的所有标签
		if !matchRuleLabelsMap(escLabels, parseRuleLabels(rule.Labels)) {
			continue
		}

		activeEvents, err := a.eventApp.ListByCond(ctx, model.NewCond().
			Eq("rule_id", rule.Id).
			In("status", []entity.AlertEventStatus{
				entity.AlertEventStatusFiring,
				entity.AlertEventStatusAcknowledged,
			}))
		if err != nil {
			logx.Errorf("[alert] escalation list events error: rule[%d] %s", rule.Id, err.Error())
			continue
		}

		for _, event := range activeEvents {
			a.checkAndEscalate(ctx, esc, rule, event)
		}
	}
}

// lockEvent 获取事件级互斥锁（带引用计数，等待者共享同一把锁）
func (a *alertEscalationAppImpl) lockEvent(eventId uint64) *eventLockEntry {
	a.eventLocksMu.Lock()
	if a.eventLocks == nil {
		a.eventLocks = make(map[uint64]*eventLockEntry)
	}
	entry, ok := a.eventLocks[eventId]
	if !ok {
		entry = &eventLockEntry{}
		a.eventLocks[eventId] = entry
	}
	entry.refs++
	a.eventLocksMu.Unlock()

	entry.mu.Lock()
	return entry
}

// unlockEvent 释放事件级互斥锁；引用计数归零时移除条目，防止 map 无限增长
func (a *alertEscalationAppImpl) unlockEvent(eventId uint64, entry *eventLockEntry) {
	entry.mu.Unlock()
	a.eventLocksMu.Lock()
	entry.refs--
	if entry.refs == 0 {
		delete(a.eventLocks, eventId)
	}
	a.eventLocksMu.Unlock()
}

// checkAndEscalate 检查并执行升级通知
// 通过 event.EscalationLevel 追踪已升级到的级别，避免重复升级
// 使用事件级锁防止并发修改
func (a *alertEscalationAppImpl) checkAndEscalate(ctx context.Context, esc *entity.AlertEscalation, rule *entity.AlertRule, event *entity.AlertEvent) {
	entry := a.lockEvent(event.Id)
	defer a.unlockEvent(event.Id, entry)

	// 重新从 DB 读取最新状态，避免使用过期的 EscalationLvl
	freshEvent, err := a.eventApp.GetById(ctx, event.Id)
	if err != nil {
		logx.Errorf("[alert] escalation re-read event error: event[%d] %s", event.Id, err.Error())
		return
	}
	// 仅处理仍然活跃的事件
	if freshEvent.Status != entity.AlertEventStatusFiring && freshEvent.Status != entity.AlertEventStatusAcknowledged {
		return
	}

	elapsed := time.Since(freshEvent.FirstTriggerTime).Minutes()
	needSave := false

	for i, escRule := range esc.Rules {
		if elapsed < float64(escRule.DelayMinutes) {
			continue
		}
		if freshEvent.EscalationLvl > i {
			continue
		}
		if freshEvent.EscalationLvl == i {
			if len(escRule.ChannelIds) > 0 || len(escRule.ReceiverIds) > 0 {
				// 渠道归因到升级策略（带来源类型），通知日志可追溯到具体策略表与行
				target := service.NotifyTarget{
					ChannelIds:  escRule.ChannelIds,
					ReceiverIds: escRule.ReceiverIds,
				}.WithEscalationBinding(esc.Id, escRule.ChannelIds)

				notifyCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				sent, err := a.notifier.NotifyWithTarget(notifyCtx, freshEvent, rule, target)
				cancel()
				if err != nil {
					logx.Errorf("[alert] escalation notify error: esc[%s] rule[%d] event[%d] level[%d] %s",
						esc.Name, rule.Id, freshEvent.Id, i, err.Error())
					// 通知失败时不推进级别，下次扫描重试当前级别
					break
				}
				if sent == 0 {
					logx.Warnf("[alert] escalation[%s] level[%d] has no available channel for event[%d]",
						esc.Name, i, freshEvent.Id)
					// 无可用渠道时不推进级别，下次扫描重试当前级别
					break
				}
			}
			freshEvent.EscalationLvl = i + 1
			needSave = true
		}
	}

	if needSave {
		// 仅推进升级级别列：通知发送期间评估/通知链路可能已更新同一事件的其他字段，
		// 全量写回旧快照会覆盖它们
		if err := a.eventApp.UpdateEscalationLvl(context.Background(), freshEvent); err != nil {
			logx.Errorf("[alert] save escalation level error: event[%d] %s", freshEvent.Id, err.Error())
		}
	}
}
