package application

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	labelapp "mayfly-go/internal/label/application"
	"mayfly-go/pkg/logx"
)

// labelTargetCode 非资源目标（告警规则/静默/抑制/升级/通知策略）在 t_label_binding 中的 target_code：
// 统一为十进制 id 字符串（运维资源目标则使用资源 code，target_type='resource'）
func labelTargetCode(id uint64) string {
	return strconv.FormatUint(id, 10)
}

// parseRuleLabels 解析规则 Labels JSON 为 map。
// JSON 为空或解析失败时返回 nil（视为无标签）。
func parseRuleLabels(labelsJSON string) map[string]string {
	if labelsJSON == "" {
		return nil
	}
	var labels map[string]string
	if err := json.Unmarshal([]byte(labelsJSON), &labels); err != nil {
		logx.Warnf("[alert] parse rule labels[%s] error: %s", labelsJSON, err.Error())
		return nil
	}
	return labels
}

// matchRuleLabelsMap 标签子集匹配：
// matchLabels 为空表示匹配所有；非空要求 ruleLabels 包含 matchLabels 的全部键值对。
func matchRuleLabelsMap(matchLabels map[string]string, ruleLabels map[string]string) bool {
	if len(matchLabels) == 0 {
		return true
	}
	if len(ruleLabels) == 0 {
		return false
	}
	for k, v := range matchLabels {
		if ruleLabels[k] != v {
			return false
		}
	}
	return true
}

// parseLabelBindingJSON 解析配置类实体的标签绑定 JSON 对象。
// 空串/空白、"null"、"{}" 均归一为 nil（表示无绑定）；非法 JSON（非对象/非字符串值）返回 error。
// 统一入口避免各配置模块各自 Unmarshal 时对 "null"/空白对象的处理分叉
func parseLabelBindingJSON(labelsJSON string) (map[string]string, error) {
	trimmed := strings.TrimSpace(labelsJSON)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var labels map[string]string
	if err := json.Unmarshal([]byte(trimmed), &labels); err != nil {
		return nil, err
	}
	if len(labels) == 0 {
		return nil, nil
	}
	return labels, nil
}

// saveTargetLabelBindings 全量覆盖目标在 t_label_binding 中的标签绑定。
// SaveBindingsByLabels 对空 labels 会清空全部旧绑定，因此无需前置 DeleteByTarget，
// 也不存在“先删后写失败导致旧绑定丢失”的非原子窗口
func saveTargetLabelBindings(ctx context.Context, labelBindingApp labelapp.LabelBinding, targetType, targetCode, labelsJSON string) error {
	labels, err := parseLabelBindingJSON(labelsJSON)
	if err != nil {
		return err
	}
	return labelBindingApp.SaveBindingsByLabels(ctx, targetType, targetCode, labels)
}

// bindingsToMap 将 LabelBindingVO 列表转为 key→value map
func bindingsToMap(bindings []labelapp.LabelBindingVO) map[string]string {
	m := make(map[string]string, len(bindings))
	for _, b := range bindings {
		m[b.LabelKey] = b.LabelValue
	}
	return m
}
