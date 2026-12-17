package api

import (
	"encoding/json"
	"mayfly-go/internal/access/application"
	"mayfly-go/internal/access/domain/entity"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRuleVONeverEmitsNullLists 列表出口的数组契约。
//
// 数据面配置视图写入的策略与 v1.12.7 迁移写入的记录都不带 actions / subjectIds（库里是 NULL），
// 一条规则也可能只剩空作用域集合；前端按非空数组消费（row.actions.join、row.scopeRefs.length）：
// 一旦序列化成 null，整张策略表渲染失败。
func TestRuleVONeverEmitsNullLists(t *testing.T) {
	payload, err := json.Marshal(toRuleVO(&entity.PolicyRule{
		ObjectKind:  "db.table",
		Patterns:    []entity.PatternFields{{"table": "t_order"}},
		SubjectType: string(entity.SubjectAll),
	}))
	require.NoError(t, err)
	body := string(payload)
	require.NotContains(t, body, `"actions":null`)
	require.NotContains(t, body, `"subjectIds":null`)
	require.NotContains(t, body, `"scopeRefs":null`)
	require.NotContains(t, body, `"patterns":null`)
	require.Contains(t, body, `"actions":[]`)
	require.Contains(t, body, `"subjectIds":[]`)
	require.Contains(t, body, `"scopeRefs":[]`)

	empty, err := json.Marshal(toRuleVO(&entity.PolicyRule{ObjectKind: "db.table", SubjectType: string(entity.SubjectAll)}))
	require.NoError(t, err)
	require.Contains(t, string(empty), `"patterns":[]`)
}

// TestRuleVOKeepsConfiguredLists 已配置的值不得被归一化改写：多作用域顺序就是用户勾选顺序，
// 前端按它展示「挂载节点」列表。
func TestRuleVOKeepsConfiguredLists(t *testing.T) {
	vo := toRuleVO(&entity.PolicyRule{
		ObjectKind: "db.column",
		Patterns: []entity.PatternFields{
			{"table": "t_order", "column": "phone"},
			{"table": "t_order", "column": "email"},
		},
		ScopeRefs:   []string{"default/2|inst/22|db1/", "default/2|inst/22|db2/"},
		SubjectIds:  []uint64{7},
		Actions:     []entity.Action{entity.ActionAccess},
		SubjectType: string(entity.SubjectRole),
	})
	require.Equal(t, []string{"default/2|inst/22|db1/", "default/2|inst/22|db2/"}, vo.ScopeRefs)
	require.Equal(t, []uint64{7}, vo.SubjectIds)
	require.Equal(t, []entity.Action{entity.ActionAccess}, vo.Actions)
	require.Equal(t, []entity.PatternFields{{"table": "t_order", "column": "phone"}, {"table": "t_order", "column": "email"}}, vo.Patterns)
	require.Equal(t, "phone.t_order, email.t_order", vo.Pattern, "展示串按模式顺序拼接（未注册种类按字段键字典序兜底）")
}

// TestRuleVOsSkipsNilRule 聚合缺行时（组里一条记录都没有）出口不能崩，也不能把 null 元素吐给前端。
func TestRuleVOsSkipsNilRule(t *testing.T) {
	require.Nil(t, toRuleVO(nil))
	payload, err := json.Marshal(map[string]any{"list": toRuleVOs([]*entity.PolicyRule{nil})})
	require.NoError(t, err)
	require.Contains(t, string(payload), `"list":[]`)

	vos := toRuleVOs([]*entity.PolicyRule{nil, {ObjectKind: "db.table", Patterns: []entity.PatternFields{{"table": "t_a"}}}, nil})
	require.Len(t, vos, 1, "nil 规则被跳过而合法规则必须保留")
	require.Equal(t, "t_a", vos[0].Pattern)
	require.Equal(t, []entity.PatternFields{{"table": "t_a"}}, vos[0].Patterns, "结构化模式列表原样回灌供编辑页回填")
}

// TestRuleVOEmitsExplicitStatus 状态出口给显式取值（1/-1）。
//
// 规则视图可能来自迁移中间态的零值行，而前端状态开关按值绑定：拿到 0 会渲染成一个既不是
// 启用也不是禁用的空档，下一刀点下去传回的值也就无从预期。
func TestRuleVOEmitsExplicitStatus(t *testing.T) {
	payload, err := json.Marshal(toRuleVO(&entity.PolicyRule{ObjectKind: "db.table", Patterns: []entity.PatternFields{{"table": "t"}}}))
	require.NoError(t, err)
	require.Contains(t, string(payload), `"status":1`)
	require.Equal(t, entity.PolicyStatusEnabled, toRuleVO(&entity.PolicyRule{ObjectKind: "db.table", Patterns: []entity.PatternFields{{"table": "t"}}}).Status)
	require.Equal(t, entity.PolicyStatusDisabled, toRuleVO(&entity.PolicyRule{
		ObjectKind: "db.table", Patterns: []entity.PatternFields{{"table": "t"}}, Status: entity.PolicyStatusDisabled,
	}).Status)
}

// TestExplainVOEchoesDisabled 诊断出口必须把「这条策略被停用」显式下发：
// 运维只能从 why 文案里推停用态的话，列表就无法把停用的规则与配错了的规则区分开。
func TestExplainVOEchoesDisabled(t *testing.T) {
	vo := toExplainVO(&application.ExplainResult{Hits: []entity.PolicyHit{{
		PolicyId: 7, Effect: entity.EffectDeny, Why: "policy is disabled", Disabled: true,
	}}})
	require.Len(t, vo.Hits, 1)
	require.True(t, vo.Hits[0].Disabled)
	require.False(t, vo.Hits[0].Matched)
	require.Equal(t, "policy is disabled", vo.Hits[0].Why)

	// 未停用的命中行不能凭缺省值就标上停用
	enabled := toExplainVO(&application.ExplainResult{Hits: []entity.PolicyHit{{PolicyId: 8, Matched: true}}})
	require.False(t, enabled.Hits[0].Disabled)
}

// TestKindVONeverEmitsNullLists 种类声明不限定动作/父类型时，出口仍必须是数组：
// 前端按 actions.length 决定动作是否必填、按 parent.includes 过滤可选种类。
func TestKindVONeverEmitsNullLists(t *testing.T) {
	payload, err := json.Marshal(toKindVO(&entity.ObjectKind{Key: "test.any"}))
	require.NoError(t, err)
	body := string(payload)
	require.NotContains(t, body, `"actions":null`)
	require.NotContains(t, body, `"parent":null`)
	require.Contains(t, body, `"actions":[]`)
	require.Contains(t, body, `"parent":[]`)
	// 形态声明的列表字段同理：前端按字段列表渲染控件、按 quickAdd/samples 渲染快捷项与试算样例
	require.NotContains(t, body, `"fields":null`)
	require.NotContains(t, body, `"quickAdd":null`)
	require.NotContains(t, body, `"samples":null`)
}

// TestKindVOCarriesPatternSpec 种类声明的字段形态、快捷项与语法标识必须完整下发：
// fields 为空会让前端把结构化种类渲染成普通单值输入框（配置面与 codec 错位）。
func TestKindVOCarriesPatternSpec(t *testing.T) {
	vo := toKindVO(&entity.ObjectKind{
		Key: "test.pattern", DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob,
		Pattern: entity.PatternSpec{
			Fields:   []entity.PatternField{{Key: "table", Candidates: "db.tables", Wildcard: true}},
			QuickAdd: []string{"*"},
			Samples:  []string{"t_order"},
		},
	})
	require.Equal(t, []PatternFieldVO{{Key: "table", Candidates: "db.tables", Wildcard: true}}, vo.Pattern.Fields)
	require.Equal(t, []string{"*"}, vo.Pattern.QuickAdd)
	require.Equal(t, []string{"t_order"}, vo.Pattern.Samples)
	require.Equal(t, entity.MatchGlob, vo.Pattern.Syntax, "语法标识沿用种类默认匹配器")

	// 未声明字段：按默认单字段 value 下发（与默认 codec 的 JSON 键一致），语法标识沿用种类默认，分隔符沿用限定符
	bare := toKindVO(&entity.ObjectKind{Key: "test.bare", QualifierSep: "/"})
	require.Equal(t, []PatternFieldVO{{Key: entity.PatternValueKey}}, bare.Pattern.Fields)
	require.Equal(t, entity.MatchExact, bare.Pattern.Syntax, "未声明匹配器时沿用种类默认（精确）")
	require.Equal(t, "/", bare.Pattern.Separator)
	require.False(t, bare.Pattern.MatcherLocked)
	require.Equal(t, "/", bare.QualifierSep, "限定符分隔符单独下发：展示「表.列」这类形态时要用")
}

// TestKindVONormalizesZeroFilterMode 零值 FilterMode 按 none 语义下发：
// 前端用 filterMode !== 'none' 决定是否展示谓词输入框，空串会让未声明种类误显示该字段。
func TestKindVONormalizesZeroFilterMode(t *testing.T) {
	require.Equal(t, entity.FilterNone, toKindVO(&entity.ObjectKind{Key: "test.none"}).FilterMode)
	require.Equal(t, entity.FilterRequired, toKindVO(&entity.ObjectKind{Key: "test.req", FilterMode: entity.FilterRequired}).FilterMode)
}

// TestProbeVONeverEmitsNullLists 试算出口的数组契约：前端把 hits 与 names 按下标对齐渲染，
// 任一侧为 null 都会让预览面板整块报错（而不是少显示几列）。
func TestProbeVONeverEmitsNullLists(t *testing.T) {
	payload, err := json.Marshal(toProbeVO(&entity.PatternProbeResult{Matcher: entity.MatchGlob}))
	require.NoError(t, err)
	body := string(payload)
	require.NotContains(t, body, `"names":null`)
	require.NotContains(t, body, `"patterns":null`)

	vo := toProbeVO(&entity.PatternProbeResult{
		Matcher:  entity.MatchRegex,
		Names:    []string{"rm -rf /"},
		Patterns: []entity.PatternProbe{{Pattern: "rm", Fields: entity.PatternFields{"value": "rm"}, Error: "compile failed"}},
	})
	require.Len(t, vo.Patterns, 1)
	require.Equal(t, []bool{}, vo.Patterns[0].Hits)
	require.Equal(t, entity.PatternFields{"value": "rm"}, vo.Patterns[0].PatternFields, "试算回显结构化字段供前端按稳定键对齐")
	require.Equal(t, "compile failed", vo.Patterns[0].Error, "逐条错误必须原样下发，界面才能把红标落在写错的那一项")
}
