package imsg

import (
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"
)

func init() {
	i18n.AppendLangMsg(i18n.Zh_CN, Zh_CN)
	i18n.AppendLangMsg(i18n.En, En)
}

const (
	LogAlertRuleSave = iota + consts.ImsgNumAlert
	LogAlertRuleDelete
	LogAlertRuleChangeStatus
	LogAlertEventAck
	LogAlertEventClose
	LogAlertSilenceSave
	LogAlertSilenceDelete
	LogAlertSilenceChangeStatus
	LogAlertEscalationSave
	LogAlertEscalationDelete
	LogAlertEscalationChangeStatus

	// ---- 业务校验错误 ----
	ErrRuleNameRequired
	ErrRuleResourceTypeRequired
	ErrRuleResourceTypeUnsupported
	ErrRuleConditionRequired
	ErrRuleConditionMetricRequired
	ErrRuleConditionMetricUnknown
	ErrRuleConditionCompareRequired
	ErrRuleConditionCompareInvalid
	ErrRuleConditionDurationInvalid
	ErrRuleOperatorInvalid
	ErrRuleScopeTypeInvalid
	ErrRuleScopeValueRequired
	ErrRuleScopeValueInvalid
	ErrRuleEvalIntervalInvalid
	ErrRuleCountInvalid
	ErrRuleStatusInvalid
	ErrRulePriorityInvalid
	ErrRuleConditionValueInvalid
	ErrEventNotFound
	ErrEventAckInvalidStatus
	ErrEventCloseInvalidStatus
	ErrRuleNotFound
	ErrSilenceNotFound
	ErrEscalationNotFound
	ErrSilenceNameRequired
	ErrSilenceResourceTypeRequired
	ErrSilenceTimeRequired
	ErrSilenceTimeInvalid
	ErrSilenceMatchLabelsInvalid
	ErrEscalationNameRequired
	ErrEscalationResourceTypeRequired
	ErrEscalationRulesRequired
	ErrEscalationRuleDelayInvalid
	ErrEscalationRuleReceiverRequired

	// 静默/升级策略的资源类型同样需要评估器支撑：无评估器时不会产生任何告警，配置形同虚设，
	// 保存时必须拒绝。新增常量只能追加在末尾，避免已入库日志的 msgId 漂移
	ErrSilenceResourceTypeUnsupported
	ErrEscalationResourceTypeUnsupported
	ErrEventDeleteActive

	ErrEscalationMatchLabelsInvalid

	// ---- 通知策略 ----
	LogAlertNotifyPolicySave
	LogAlertNotifyPolicyDelete
	LogAlertNotifyPolicyChangeStatus

	ErrNotifyPolicyNotFound
	ErrNotifyPolicyNameRequired
	ErrNotifyPolicyChannelRequired
	ErrNotifyPolicyMatchLabelsInvalid

	// 新增日志常量追加在末尾，避免已入库日志的 msgId 漂移
	LogAlertEventDelete
	LogAlertInhibitionSave
	LogAlertInhibitionDelete
	LogAlertInhibitionChangeStatus

	// ---- 指标名称（用于通知模板） ----
	MetricCpuRate
	MetricMemRate
	MetricDiskUsage
	MetricStatus

	// ---- 抑制规则 ----
	ErrInhibitionMatchLabelsInvalid

	// ---- 升级/抑制/通知策略状态校验 ----
	ErrEscalationStatusInvalid
	ErrInhibitionStatusInvalid
	ErrNotifyPolicyStatusInvalid

	// ---- 默认通知模板 ----
	// Body 为模板正文骨架：text/template 占位符（{{.ruleName}} 等）在 i18n 无参调用时
	// 原样返回，由发送链路的模板渲染填充，因此可安全地随语言切换
	TmplAlertNotifyName
	TmplAlertNotifyTitle
	TmplAlertRecoverName
	TmplAlertRecoverTitle
	TmplAlertNotifyBody
	TmplAlertRecoverBody
	// TmplStageAlertNotify / TmplStageEscalation 通知阶段：升级链路必须与首报/重复告警在正文里
	// 可直接区分（两者共用同一份模板与同一集参数，不加阶段字段则正文逐字相同，见下）
	TmplStageAlertNotify
	TmplStageEscalation

	// ---- 数据库实例指标名称 ----
	MetricDbPingFail
	MetricDbSessionsActive
	MetricDbSessionMaxElapsed
	MetricDbLockWaitCount
	// MetricDbSchemaDrift 与表结构基线不一致的表数
	MetricDbSchemaDrift
	// MetricDbTlsCertDaysLeft 已配置证书中最早到期的剩余天数（负数=已过期）
	MetricDbTlsCertDaysLeft
	// MetricDbPitrNotReady 不具备时间点恢复前提（1 未就绪 / 0 就绪）
	MetricDbPitrNotReady

	// ---- 校验错误（追加末尾，index 不可重排，避免已入库日志 msgId 漂移） ----
	ErrRuleLabelsInvalid
	ErrSilenceStatusInvalid
	ErrInhibitionNameRequired
	ErrInhibitionNotFound
	ErrInhibitionEqualInvalid
)
