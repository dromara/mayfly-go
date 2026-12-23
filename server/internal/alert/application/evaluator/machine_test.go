package evaluator

import (
	"testing"

	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/service"
	resourceapp "mayfly-go/internal/resource/application"
)

// ==================== compareValue 测试 ====================

func TestCompareValue_Gt(t *testing.T) {
	tests := []struct {
		name      string
		current   float64
		threshold float64
		want      bool
	}{
		{"90 > 80 → true", 90, 80, true},
		{"80 > 80 → false", 80, 80, false},
		{"70 > 80 → false", 70, 80, false},
		{"0.1 > 0 → true", 0.1, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareValue(tt.current, "gt", tt.threshold)
			if got != tt.want {
				t.Errorf("compareValue(%v, gt, %v) = %v, want %v", tt.current, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestCompareValue_Gte(t *testing.T) {
	tests := []struct {
		name      string
		current   float64
		threshold float64
		want      bool
	}{
		{"90 >= 80 → true", 90, 80, true},
		{"80 >= 80 → true", 80, 80, true},
		{"70 >= 80 → false", 70, 80, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareValue(tt.current, "gte", tt.threshold)
			if got != tt.want {
				t.Errorf("compareValue(%v, gte, %v) = %v, want %v", tt.current, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestCompareValue_Lt(t *testing.T) {
	tests := []struct {
		name      string
		current   float64
		threshold float64
		want      bool
	}{
		{"70 < 80 → true", 70, 80, true},
		{"80 < 80 → false", 80, 80, false},
		{"90 < 80 → false", 90, 80, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareValue(tt.current, "lt", tt.threshold)
			if got != tt.want {
				t.Errorf("compareValue(%v, lt, %v) = %v, want %v", tt.current, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestCompareValue_Lte(t *testing.T) {
	tests := []struct {
		name      string
		current   float64
		threshold float64
		want      bool
	}{
		{"70 <= 80 → true", 70, 80, true},
		{"80 <= 80 → true", 80, 80, true},
		{"90 <= 80 → false", 90, 80, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareValue(tt.current, "lte", tt.threshold)
			if got != tt.want {
				t.Errorf("compareValue(%v, lte, %v) = %v, want %v", tt.current, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestCompareValue_Eq(t *testing.T) {
	tests := []struct {
		name      string
		current   float64
		threshold float64
		want      bool
	}{
		{"80 == 80 → true", 80, 80, true},
		{"80.0 == 80 → true", 80.0, 80, true},
		{"79.9 == 80 → false", 79.9, 80, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareValue(tt.current, "eq", tt.threshold)
			if got != tt.want {
				t.Errorf("compareValue(%v, eq, %v) = %v, want %v", tt.current, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestCompareValue_Neq(t *testing.T) {
	tests := []struct {
		name      string
		current   float64
		threshold float64
		want      bool
	}{
		{"80 != 80 → false", 80, 80, false},
		{"79 != 80 → true", 79, 80, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareValue(tt.current, "neq", tt.threshold)
			if got != tt.want {
				t.Errorf("compareValue(%v, neq, %v) = %v, want %v", tt.current, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestCompareValue_UnknownOperator(t *testing.T) {
	if compareValue(80, "unknown", 80) {
		t.Error("unknown operator should return false")
	}
}

// ==================== 判定可靠性测试 ====================

// TestIsTriggered_AndWithUnevaluableItem AND 下含不可判定项时整体不触发，
// 由 Evaluated=false 阻止调用方据此做状态迁移
func TestIsTriggered_AndWithUnevaluableItem(t *testing.T) {
	items := []service.ConditionEval{
		{Metric: MetricCpuRate, Satisfied: true},
		{Metric: "ghost_metric", Err: "unknown metric: ghost_metric"},
	}
	if isTriggered("and", items) {
		t.Error("AND with an unevaluable item must not trigger")
	}
}

// TestIsTriggered_OrSatisfiedBySingleItem OR 下任一满足即触发，不受另一项取值失败影响
func TestIsTriggered_OrSatisfiedBySingleItem(t *testing.T) {
	items := []service.ConditionEval{
		{Metric: "ghost_metric", Err: "unknown metric: ghost_metric"},
		{Metric: MetricMemRate, Satisfied: true},
	}
	if !isTriggered("or", items) {
		t.Error("OR with one satisfied item must trigger")
	}
}

// TestHasUnevaluableItem 取不到值的条件项必须被标记：跳过它会让 result.Items 与
// rule.Condition.Items 下标错位，Duration 因此取错条件项
func TestHasUnevaluableItem(t *testing.T) {
	if !hasUnevaluableItem([]service.ConditionEval{{Metric: MetricCpuRate}, {Metric: "x", Err: "boom"}}) {
		t.Error("item with Err must be reported as unevaluable")
	}
	if hasUnevaluableItem([]service.ConditionEval{{Metric: MetricCpuRate, Satisfied: true}}) {
		t.Error("all-evaluable items must not be reported")
	}
}

// ==================== 快照评估（一次批量采样，同一时间快照） ====================

func TestCollectConditionMetricsDedup(t *testing.T) {
	cond := &entity.AlertCondition{Items: []entity.ConditionItem{
		{Metric: MetricCpuRate},
		{Metric: MetricMemRate},
		{Metric: MetricCpuRate},
	}}
	got := collectConditionMetrics(cond)
	if len(got) != 2 || got[0] != MetricCpuRate || got[1] != MetricMemRate {
		t.Fatalf("collectConditionMetrics = %v, want [cpu_rate mem_rate]", got)
	}
	if collectConditionMetrics(nil) != nil {
		t.Error("nil condition must yield nil metrics")
	}
}

func TestEvaluateWithSnapshot_IndexAlignedAndFailClosed(t *testing.T) {
	cond := &entity.AlertCondition{
		Operator: "and",
		Items: []entity.ConditionItem{
			{Metric: MetricCpuRate, Compare: "gt", Value: 80},
			{Metric: MetricMemRate, Compare: "gt", Value: 80},
		},
	}
	snap := &resourceapp.MetricSnapshot{
		Values:      map[string]float64{MetricCpuRate: 90},
		Unavailable: map[string]string{MetricMemRate: "machine stats unavailable"},
	}

	res := evaluateWithSnapshot(cond, snap, "machine", "m1")
	if len(res.Items) != 2 {
		t.Fatalf("items len = %d, want 2 (index aligned with condition)", len(res.Items))
	}
	if !res.Items[0].Satisfied || res.Items[0].CurrentValue != 90 {
		t.Errorf("item[0] = %+v, want satisfied with current 90", res.Items[0])
	}
	if res.Items[1].Err != "machine stats unavailable" {
		t.Errorf("item[1].Err = %q, want unavailable reason", res.Items[1].Err)
	}
	if res.Triggered {
		t.Error("AND with an unevaluable item must not trigger")
	}
	if res.Evaluated {
		t.Error("unevaluable item with no trigger must be marked unreliable (Evaluated=false)")
	}
}

func TestEvaluateWithSnapshot_TriggeredIsReliable(t *testing.T) {
	cond := &entity.AlertCondition{
		Operator: "or",
		Items: []entity.ConditionItem{
			{Metric: MetricCpuRate, Compare: "gt", Value: 80},
			{Metric: MetricMemRate, Compare: "gt", Value: 80},
		},
	}
	snap := &resourceapp.MetricSnapshot{
		Values:      map[string]float64{MetricCpuRate: 90},
		Unavailable: map[string]string{MetricMemRate: "unavailable"},
	}
	res := evaluateWithSnapshot(cond, snap, "machine", "m1")
	if !res.Triggered || !res.Evaluated {
		t.Errorf("OR with one satisfied item must trigger and be reliable: %+v", res)
	}
}

func TestEvaluateWithSnapshot_MissingMetricAndInvalidCompare(t *testing.T) {
	cond := &entity.AlertCondition{
		Operator: "and",
		Items: []entity.ConditionItem{
			{Metric: MetricMemRate, Compare: "gt", Value: 80},
			{Metric: MetricCpuRate, Compare: "badop", Value: 80},
		},
	}
	snap := &resourceapp.MetricSnapshot{Values: map[string]float64{MetricCpuRate: 90}}
	res := evaluateWithSnapshot(cond, snap, "machine", "m1")
	if res.Items[0].Err != "metric not collected" {
		t.Errorf("missing metric Err = %q, want metric not collected", res.Items[0].Err)
	}
	if res.Items[1].Err == "" {
		t.Error("invalid compare operator must be recorded as Err")
	}
	if res.Evaluated {
		t.Error("unreliable evaluation must be fail-closed")
	}

	// 空快照同样 fail-closed 且保持下标对齐
	empty := evaluateWithSnapshot(cond, nil, "machine", "m1")
	if len(empty.Items) != 2 || empty.Items[0].Err == "" || empty.Evaluated {
		t.Errorf("nil snapshot must produce unevaluable items: %+v", empty)
	}
}
