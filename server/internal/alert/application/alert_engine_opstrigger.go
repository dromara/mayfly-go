package application

import (
	"context"
	"mayfly-go/internal/alert/domain/entity"
	pkgconsts "mayfly-go/internal/pkg/consts"
	opsevent "mayfly-go/internal/pkg/event"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"strconv"
	"time"
)

// publishOpsTrigger 把已成功通知的告警事件归一化为中立 OpsTriggerEvent 并发布到全局事件总线。
//
// fail-open：Publish 本身无返回值、订阅方（agentops）异步消费；此处再以 recover 兜底，确保
// 归一化/发布的任何异常都不会回流影响告警通知主链路。维持依赖不变式——alert 不依赖
// ai/agentops，仅经 internal/pkg/event 中立契约 + global.EventBus 与之解耦通信。
func (a *alertEngineAppImpl) publishOpsTrigger(ev *entity.AlertEvent) {
	// 恢复语义统一走 gox.Recover（本包其余异步派发同此）：自写 recover 会让「是否记日志、
	// 日志格式」在各调用点漂移；回调里补上事件 id，否则只能看到一条笼统的 panic
	defer gox.Recover(func(err error) {
		logx.Errorf("[alert] publish ops trigger event failed (ignored): event[%d] %v", ev.Id, err)
	})

	// OccurredAt 取最近触发时间：同一事件再次越限（LastTriggerTime 前移）即视为新事件、可再派生，
	// 未前移则被上游新鲜度闸门拦下不会重复通知（也就不会重复发布）
	occurredAt := ev.LastTriggerTime.Unix()
	if ev.LastTriggerTime.IsZero() {
		occurredAt = time.Now().Unix()
	}
	evt := &opsevent.OpsTriggerEvent{
		Source:       opsevent.OpsTriggerSourceAlert,
		SourceRef:    strconv.FormatUint(ev.Id, 10),
		ResourceType: opsTriggerResourceType(ev.ResourceType),
		ResourceCode: ev.ResourceCode,
		ResourceName: ev.ResourceName,
		Severity:     ev.Priority.Code(),
		Metric:       ev.Metric,
		Value:        ev.CurrentValue,
		OccurredAt:   occurredAt,
		Payload: map[string]any{
			"ruleId":       ev.RuleId,
			"ruleName":     ev.RuleName,
			"threshold":    ev.Threshold,
			"labels":       ev.Labels,
			"status":       int8(ev.Status),
			"triggerCount": ev.TriggerCount,
		},
	}
	global.EventBus.Publish(context.Background(), opsevent.EventTopicOpsTrigger, evt)
	logx.Debugf("[alert] published ops trigger event: event[%d] resource=%s/%s severity=%s", ev.Id, evt.ResourceType, evt.ResourceCode, evt.Severity)
}

// opsTriggerResourceType 把告警资源类型枚举映射为中立事件里的资源类型字符串（供触发器匹配/诊断上下文）。
//
// 键名唯一真源在 consts.resourceTypeKeys（与 AI 工具入参说明、资源可见面判定同源），本函数不再自写 switch。
// 未登记键名的类型（凭证/库名等非资源主体）回退为数值串，保证信息不丢失；新增「可被触发器按类型
// 匹配」的资源类型时必须去那张表登记，否则这里的数字串与触发器条件里的类型名永远对不上
func opsTriggerResourceType(rt int8) string {
	if key, ok := pkgconsts.ResourceTypeKey(rt); ok {
		return key
	}
	return strconv.Itoa(int(rt))
}
