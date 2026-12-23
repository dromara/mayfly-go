package evaluator

import (
	"context"
	"fmt"

	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/service"
	resourceapp "mayfly-go/internal/resource/application"
	"mayfly-go/pkg/logx"
)

// 各评估器共用的判定原语。
//
// 放在这里而不是每个评估器里各写一份：AND/OR 组合语义、下标对齐与「不可判定」处理是告警引擎的
// 统一约定（见 service.EvalResult 的不变式注释）。多份实现必然随规则语义演进而漂移，
// 导致同一条件组合在不同资源类型上得出不同结论。

// isTriggered 按组合方式判定是否触发：
//   - or：任一条件满足即触发；无任一满足时不触发（结论是否可靠由 hasUnevaluableItem 另行标记）
//   - 其余（默认 and）：所有条件都满足才触发；条件为空视为不触发
func isTriggered(operator string, items []service.ConditionEval) bool {
	if operator == "or" {
		for _, item := range items {
			if item.Satisfied {
				return true
			}
		}
		return false
	}
	// 默认 and
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		if !item.Satisfied {
			return false
		}
	}
	return true
}

// hasUnevaluableItem 是否存在无法取值的条件项
func hasUnevaluableItem(items []service.ConditionEval) bool {
	for _, item := range items {
		if item.Err != "" {
			return true
		}
	}
	return false
}

// collectConditionMetrics 汇总条件项涉及的指标（去重，保持出现顺序），供一次批量采样使用。
// 同一指标在 AND/OR 中重复出现时只采一次，且所有条件项共享同一时间快照。
func collectConditionMetrics(condition *entity.AlertCondition) []string {
	if condition == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(condition.Items))
	out := make([]string, 0, len(condition.Items))
	for _, item := range condition.Items {
		if _, ok := seen[item.Metric]; ok {
			continue
		}
		seen[item.Metric] = struct{}{}
		out = append(out, item.Metric)
	}
	return out
}

// evaluateWithSnapshot 用一次批量采样得到的同一时间快照评估条件项：
//   - Items 与 condition.Items 下标严格对齐：指标不可判定时记录 Err 而非跳过，
//     否则 AND/OR 语义与 Duration 计算都会因下标错位失真；
//   - 未触发且存在不可判定项时 Evaluated=false（fail-closed），调用方必须跳过状态迁移，
//     防止把"取不到数据"误判为"已恢复"。
func evaluateWithSnapshot(condition *entity.AlertCondition, snap *resourceapp.MetricSnapshot, logPrefix, resourceCode string) *service.EvalResult {
	result := &service.EvalResult{Evaluated: true}
	for _, item := range condition.Items {
		eval := service.ConditionEval{
			Metric:    item.Metric,
			Threshold: item.Value,
			Compare:   item.Compare,
		}
		if snap == nil {
			eval.Err = "metric snapshot is empty"
		} else if msg, unavailable := snap.Unavailable[item.Metric]; unavailable {
			eval.Err = msg
		} else if currentValue, ok := snap.Values[item.Metric]; !ok {
			eval.Err = "metric not collected"
		} else if !entity.IsValidCompare(item.Compare) {
			eval.Err = fmt.Sprintf("invalid compare operator: %s", item.Compare)
		} else {
			eval.CurrentValue = currentValue
			eval.Satisfied = compareValue(currentValue, item.Compare, item.Value)
		}
		if eval.Err != "" {
			logx.Warnf("[alert] %s[%s] metric[%s] eval error: %s", logPrefix, resourceCode, item.Metric, eval.Err)
		}
		result.Items = append(result.Items, eval)
	}

	result.Triggered = isTriggered(condition.Operator, result.Items)
	// 判定可靠性：已触发即为可靠；未触发但存在无法取值的条件项时结论不可靠，
	// 必须禁止调用方据此把告警置为"已恢复"
	result.Evaluated = result.Triggered || !hasUnevaluableItem(result.Items)
	return result
}

// lookupResourceName 读取资源展示名并回答它是否仍存在（按类型单一口径）。
//
// 存在性与展示名都不受停用闸门影响：停用只是禁止该资源再被构建连接，它仍是一个合法
// 的规则目标（告警范围不按状态筛），历史告警事件也必须能还原资源名。
// 取数失败返回 ok=false 并留日志：调用方据此拒绝保存指向不可判定目标的规则配置
func lookupResourceName(ctx context.Context, typ int8, code string) (string, bool) {
	if code == "" {
		return "", false
	}
	names, err := resourceapp.LookupNames(ctx, typ, []string{code})
	if err != nil {
		logx.Warnf("[alert] lookup resource[%s] name error: %v", code, err)
		return "", false
	}
	name, ok := names[code]
	return name, ok
}

// compareValue 比较当前值与阈值；未知比较方式返回 false（保存侧已校验，此处为兜底）
func compareValue(current float64, compare string, threshold float64) bool {
	switch compare {
	case "gt":
		return current > threshold
	case "gte":
		return current >= threshold
	case "lt":
		return current < threshold
	case "lte":
		return current <= threshold
	case "eq":
		return current == threshold
	case "neq":
		return current != threshold
	default:
		return false
	}
}

// evaluateResource 按资源类型采集条件所需指标并评估（各资源评估器共用的评估骨架）。
//
// 结果严格保持 Items 与 rule.Condition.Items 下标对齐：指标无法取值时不跳过，而是记录 Err。
// 本次有条件无法取值导致判定结论不可靠时 Evaluated=false（fail-closed），调用方必须跳过
// 状态迁移，避免把“取不到数据”误判为“已恢复”。
func evaluateResource(ctx context.Context, resourceType int8, label string, param *service.EvalParam) *service.EvalResult {
	condition := param.Rule.Condition
	if condition == nil || len(condition.Items) == 0 {
		return &service.EvalResult{Evaluated: true}
	}

	snap, err := resourceapp.CollectMetrics(ctx, resourceType, param.ResourceCode, collectConditionMetrics(condition))
	if err != nil {
		logx.Warnf("[alert] %s[%s] collect metrics error: %s, evaluation unreliable", label, param.ResourceCode, err.Error())
		return &service.EvalResult{Evaluated: false}
	}
	logx.Debugf("[alert] %s[%s] metrics snapshot collected at %s", label, param.ResourceCode, snap.SampledAt.Format("2006-01-02 15:04:05"))
	return evaluateWithSnapshot(condition, snap, label, param.ResourceCode)
}
