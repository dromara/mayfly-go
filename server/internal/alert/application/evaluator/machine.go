package evaluator

import (
	"context"

	"mayfly-go/internal/alert/domain/service"
	"mayfly-go/internal/alert/imsg"
	machineapp "mayfly-go/internal/machine/application"
	pkgconsts "mayfly-go/internal/pkg/consts"
)

// 机器指标名（与 machine/application MetricProvider 同口径）
const (
	MetricCpuRate   = machineapp.MetricCpuRate
	MetricMemRate   = machineapp.MetricMemRate
	MetricDiskUsage = machineapp.MetricDiskUsage
	MetricStatus    = machineapp.MetricStatus
)

// MachineEvaluator 机器指标评估器。
//
// 指标取数统一走资源模块注册的 MetricProvider（批量采样同一时间快照），
// 本评估器只负责条件组合、下标对齐与告警生命周期判定，不直接依赖机器应用服务。
type MachineEvaluator struct{}

var _ service.AlertEvaluator = (*MachineEvaluator)(nil)

func init() {
	registerEvaluator(&MachineEvaluator{})
}

// machineMetricDefinitions 机器指标元信息（按 key 升序，供前端下拉与保存校验共用）
var machineMetricDefinitions = []service.MetricDefinition{
	{Key: MetricCpuRate, Label: "alert.metricCpuRate", LabelMsgId: imsg.MetricCpuRate, Unit: "%", IsPercent: true, HasRange: true, Min: 0, Max: 100},
	{Key: MetricDiskUsage, Label: "alert.metricDiskUsage", LabelMsgId: imsg.MetricDiskUsage, Unit: "%", IsPercent: true, HasRange: true, Min: 0, Max: 100},
	{Key: MetricMemRate, Label: "alert.metricMemRate", LabelMsgId: imsg.MetricMemRate, Unit: "%", IsPercent: true, HasRange: true, Min: 0, Max: 100},
	{Key: MetricStatus, Label: "alert.metricStatus", LabelMsgId: imsg.MetricStatus, Unit: "", HasRange: true, Min: 0, Max: 1},
}

func (e *MachineEvaluator) ResourceType() int8 {
	return pkgconsts.ResourceTypeMachine
}

func (e *MachineEvaluator) Metrics() []service.MetricDefinition {
	defs := make([]service.MetricDefinition, len(machineMetricDefinitions))
	copy(defs, machineMetricDefinitions)
	return defs
}

// ResourceExists 机器是否存在（已逻辑删除由读取条件统一排除，停用不算不存在）
func (e *MachineEvaluator) ResourceExists(resourceCode string) bool {
	_, ok := lookupResourceName(context.Background(), pkgconsts.ResourceTypeMachine, resourceCode)
	return ok
}

// ResourceName 机器展示名，取不到时返回空串（不影响告警主流程）
func (e *MachineEvaluator) ResourceName(resourceCode string) string {
	name, _ := lookupResourceName(context.Background(), pkgconsts.ResourceTypeMachine, resourceCode)
	return name
}

// Evaluate 评估机器告警条件。
//
// 结果严格保持 Items 与 rule.Condition.Items 下标对齐：指标无法取值时不跳过，而是记录 Err。
// 若本次有条件无法取值导致判定结论不可靠，则 Evaluated=false，调用方必须跳过状态迁移，
// 避免把"取不到数据"误判为"已恢复"。
func (e *MachineEvaluator) Evaluate(ctx context.Context, param *service.EvalParam) (*service.EvalResult, error) {
	return evaluateResource(ctx, pkgconsts.ResourceTypeMachine, "machine", param), nil
}
