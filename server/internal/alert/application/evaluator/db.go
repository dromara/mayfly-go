package evaluator

import (
	"context"

	"mayfly-go/internal/alert/domain/service"
	"mayfly-go/internal/alert/imsg"
	dbapp "mayfly-go/internal/db/application"
	pkgconsts "mayfly-go/internal/pkg/consts"
)

// 数据库实例指标名（与 db/application MetricProvider 同口径）
const (
	// MetricDbPingFail 实例不可达（1 不可达 / 0 可达）：存活类指标，取不到样本也能给出结论
	MetricDbPingFail = dbapp.MetricDbPingFail
	// MetricDbSessionsActive 活动会话数
	MetricDbSessionsActive = dbapp.MetricDbSessionsActive
	// MetricDbSessionMaxElapsed 最长会话已执行秒数（「跑太久的查询」用阈值表达，平台不内置慢查询门限）
	MetricDbSessionMaxElapsed = dbapp.MetricDbSessionMaxElapsed
	// MetricDbLockWaitCount 处于等锁状态的会话数
	MetricDbLockWaitCount = dbapp.MetricDbLockWaitCount
	// MetricDbSchemaDrift 与结构基线不一致的表数（不依赖会话内省能力，来自主自己的基线表）
	MetricDbSchemaDrift = dbapp.MetricDbSchemaDrift
	// MetricDbTLSCertDaysLeft 已配置证书中最早到期的剩余天数（负数=已过期）
	MetricDbTLSCertDaysLeft = dbapp.MetricDbTLSCertDaysLeft
	// MetricDbPitrNotReady 不具备时间点恢复前提（1 未就绪 / 0 就绪）
	MetricDbPitrNotReady = dbapp.MetricDbPitrNotReady
)

// DbEvaluator 数据库实例指标评估器。
//
// 指标取数统一走资源模块注册的 MetricProvider（一次 Health 采样得到同一时间快照），
// 本评估器只负责条件组合、下标对齐与告警生命周期判定，不直接依赖 db 实例应用服务。
type DbEvaluator struct{}

var _ service.AlertEvaluator = (*DbEvaluator)(nil)

func init() {
	registerEvaluator(&DbEvaluator{})
}

// dbMetricDefinitions 数据库实例指标元信息（按 key 升序）
var dbMetricDefinitions = []service.MetricDefinition{
	{Key: MetricDbLockWaitCount, Label: "alert.metricDbLockWaitCount", LabelMsgId: imsg.MetricDbLockWaitCount, Unit: "", HasRange: false, Min: 0},
	{Key: MetricDbPingFail, Label: "alert.metricDbPingFail", LabelMsgId: imsg.MetricDbPingFail, Unit: "", HasRange: true, Min: 0, Max: 1},
	{Key: MetricDbPitrNotReady, Label: "alert.metricDbPitrNotReady", LabelMsgId: imsg.MetricDbPitrNotReady, HasRange: false, Min: 0, Max: 1},
	{Key: MetricDbSchemaDrift, Label: "alert.metricDbSchemaDrift", LabelMsgId: imsg.MetricDbSchemaDrift, Unit: "", HasRange: false, Min: 0},
	{Key: MetricDbSessionMaxElapsed, Label: "alert.metricDbSessionMaxElapsed", LabelMsgId: imsg.MetricDbSessionMaxElapsed, Unit: "s", HasRange: false, Min: 0},
	{Key: MetricDbSessionsActive, Label: "alert.metricDbSessionsActive", LabelMsgId: imsg.MetricDbSessionsActive, Unit: "", HasRange: false, Min: 0},
	{Key: MetricDbTLSCertDaysLeft, Label: "alert.metricDbTlsCertDaysLeft", LabelMsgId: imsg.MetricDbTlsCertDaysLeft, Unit: "d", HasRange: false, Min: 0},
}

func (e *DbEvaluator) ResourceType() int8 {
	return pkgconsts.ResourceTypeDbInstance
}

func (e *DbEvaluator) Metrics() []service.MetricDefinition {
	defs := make([]service.MetricDefinition, len(dbMetricDefinitions))
	copy(defs, dbMetricDefinitions)
	return defs
}

// ResourceExists 实例是否存在（已逻辑删除由读取条件统一排除，停用不算不存在）
func (e *DbEvaluator) ResourceExists(resourceCode string) bool {
	_, ok := lookupResourceName(context.Background(), pkgconsts.ResourceTypeDbInstance, resourceCode)
	return ok
}

func (e *DbEvaluator) ResourceName(resourceCode string) string {
	name, _ := lookupResourceName(context.Background(), pkgconsts.ResourceTypeDbInstance, resourceCode)
	return name
}

// Evaluate 评估数据库实例告警条件；下标对齐与可靠性语义与机器评估器一致（见 contract checklist）
func (e *DbEvaluator) Evaluate(ctx context.Context, param *service.EvalParam) (*service.EvalResult, error) {
	return evaluateResource(ctx, pkgconsts.ResourceTypeDbInstance, "db instance", param), nil
}
