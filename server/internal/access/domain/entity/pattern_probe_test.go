package entity

import (
	"strings"
	"testing"

	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// probeKind 一个带归一化的 glob 种类（表）与一个正则种类（命令），覆盖两条试算路径。
func probeKind(t *testing.T, key, matcher string, normalize bool, sep string) *ObjectKind {
	t.Helper()
	kind := &ObjectKind{
		Key:           key,
		Parent:        []int8{consts.ResourceTypeDbName},
		DefaultEffect: DefaultDefer,
		Matcher:       matcher,
		QualifierSep:  sep,
	}
	if normalize {
		kind.Normalize = strings.ToLower
		kind.NormalizeKey = "lower"
	}
	EnsureKind(kind)
	stored, ok := GetKind(key)
	require.True(t, ok)
	return stored
}

// TestProbePatternsFollowsKindDefaultMatcher 未显式声明匹配器时沿用种类默认，且与判定链同一口径。
//
// 这条断言是探针的存在意义：配置页显示的命中数一旦与 Policy.MatchReason 用的匹配器不同，
// 就会给出「界面说会拦、实际不拦」的假承诺。
func TestProbePatternsFollowsKindDefaultMatcher(t *testing.T) {
	kind := probeKind(t, "mf.probe.table", MatchGlob, true, "")

	res := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: "t_*"}}, []string{"T_USER", "sys_config"})
	require.Equal(t, MatchGlob, res.Matcher, "未声明匹配器时沿用种类默认")
	require.Len(t, res.Patterns, 1)
	require.Empty(t, res.Patterns[0].Error)
	require.Equal(t, []bool{true, false}, res.Patterns[0].Hits)
	require.Equal(t, 1, res.Patterns[0].Count)
	require.Equal(t, []string{"T_USER", "sys_config"}, res.Names, "对象名原样回显供前端按下标对齐")

	// 与判定链同构：把这条模式当成策略，逐名字的命中布尔必须与策略判定完全一致。
	// 这是试算端点的存在意义：一旦分叉，配置页就会给出「界面说会拦、实际不拦」的假承诺。
	probeWithPolicy(t, kind, res)
}

// probeWithPolicy 同一条模式分别走试算与策略判定，断言逐对象名结论一致。
func probeWithPolicy(t *testing.T, kind *ObjectKind, res *PatternProbeResult) {
	t.Helper()
	require.Len(t, res.Patterns, 1, "本助手只用于单模式试算")
	policy := Policy{
		Scope:    Scope{Type: consts.ResourceTypeDbName, Ref: "db1"},
		Kind:     kind.Key,
		Pattern:  res.Patterns[0].Pattern,
		Subjects: []Subject{{Type: SubjectAll}},
		Effect:   EffectDeny,
	}
	subjects := []Subject{{Type: SubjectAccount, Id: 7}}
	for i, name := range res.Names {
		matched := policy.Matches(kind, subjects, Object{
			Scope: Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, Kind: kind.Key, Action: ActionAccess, Name: name,
		}, kind.NormalizedName(name))
		require.Equalf(t, matched, res.Patterns[0].Hits[i], "试算与判定的名字级结论必须逐个一致（%s）", name)
	}
}

// TestProbePatternsNormalizesPatternToo 非正则模式下模式侧在 codec 编译阶段按种类口径归一化：
// 只归一对象名不归一模式，会让大写模式在试算里报「不命中」而实际命中。
func TestProbePatternsNormalizesPatternToo(t *testing.T) {
	kind := probeKind(t, "mf.probe.lower", MatchExact, true, "")

	lower := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: "t_user"}}, []string{"T_USER"})
	require.Equal(t, 1, lower.Patterns[0].Count, "归一化后精确匹配应命中")

	upper := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: "T_USER"}}, []string{"T_USER"})
	require.Equal(t, 1, upper.Patterns[0].Count, "大写模式同样命中（种类声明忽略大小写）")

	// 不归一的种类：大小写不同就是不命中，试算不能替它抹平
	strict := probeKind(t, "mf.probe.strict", MatchExact, false, "")
	require.Zero(t, ProbePatterns(strict, "", []PatternFields{{PatternValueKey: "T_USER"}}, []string{"t_user"}).Patterns[0].Count)
}

// TestProbePatternsRegexKeepsRawPatternOnNormalizingKind 带归一化的种类使用正则匹配器时，
// 判定串必须保留正则原文：把大小写归一化套到正则上会把 \D 改写成 \d，试算与判定一起变成错误语义。
func TestProbePatternsRegexKeepsRawPatternOnNormalizingKind(t *testing.T) {
	kind := probeKind(t, "mf.probe.regex-normalize", MatchRegex, true, "")
	res := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: `^\D+$`}}, []string{"abc", "123"})
	require.Len(t, res.Patterns, 1)
	require.Empty(t, res.Patterns[0].Error)
	require.Equal(t, `^\D+$`, res.Patterns[0].Pattern)
	require.Equal(t, []bool{true, false}, res.Patterns[0].Hits, "abc 命中数字不命中；\\D 被归一成 \\d 时结论相反")
	probeWithPolicy(t, kind, res)
}

// TestProbePatternsReportsInvalidRegexPerPattern 非法正则逐条回报而不是整体失败：
// 一批模式里写坏一条时，其余模式的命中数仍然有效，界面才能把红标落在写错的那一项。
func TestProbePatternsReportsInvalidRegexPerPattern(t *testing.T) {
	kind := probeKind(t, "mf.probe.cmd", MatchRegex, false, "")

	res := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: "rm"}, {PatternValueKey: "[a-z"}, {PatternValueKey: "^dd"}}, []string{"rm -rf /data", "sudo rm x", "dd if=/dev/zero"})
	require.Len(t, res.Patterns, 3)

	require.Equal(t, "rm", res.Patterns[0].Pattern)
	require.Equal(t, []bool{true, true, false}, res.Patterns[0].Hits, "未锚定的正则是部分匹配：含 rm 子串即命中")
	require.Equal(t, 2, res.Patterns[0].Count)
	probeWithPolicy(t, kind, &PatternProbeResult{Names: res.Names, Patterns: res.Patterns[:1]})

	require.NotEmpty(t, res.Patterns[1].Error, "无法编译的正则必须报出来，而不是当成不命中")
	require.Zero(t, res.Patterns[1].Count)
	require.Equal(t, []bool{false, false, false}, res.Patterns[1].Hits, "报错模式的命中位仍与 Names 等长且全为不命中")

	require.Equal(t, []bool{false, false, true}, res.Patterns[2].Hits)
}

// TestProbePatternsUnknownMatcherFailsClosed 显式声明了未登记的匹配器：不得把所有对象名算成命中
// （那等于给出一条万能放行规则），也不得静默按种类默认算。
// 返回结构必须与请求等长：Names 原样回显、每条模式逐条报错，界面才能把红标落在对应项。
func TestProbePatternsUnknownMatcherFailsClosed(t *testing.T) {
	kind := probeKind(t, "mf.probe.glob2", MatchGlob, false, "")

	res := ProbePatterns(kind, "nope", []PatternFields{{PatternValueKey: "*"}, {PatternValueKey: "t_*"}}, []string{"a", "b"})
	require.Equal(t, []string{"a", "b"}, res.Names, "匹配器不可用时对象名仍须原样回显")
	require.Len(t, res.Patterns, 2, "每条请求模式各占一项，顺序与请求一致")
	for i, fields := range []PatternFields{{PatternValueKey: "*"}, {PatternValueKey: "t_*"}} {
		require.Equal(t, fields[PatternValueKey], res.Patterns[i].Pattern)
		require.Equal(t, fields, res.Patterns[i].Fields)
		require.NotEmpty(t, res.Patterns[i].Error)
		require.Zero(t, res.Patterns[i].Count)
		require.Equal(t, []bool{false, false}, res.Patterns[i].Hits, "匹配器不可用时命中位仍与 Names 等长且全为不命中")
	}
}

// TestProbePatternsQualifiedNameUsesTailMatching 带限定符的种类（如 db.column）：
// 不带限定符的模式是父对象无关规则，与 Policy.PatternMatches 同口径按尾段命中限定名。
func TestProbePatternsQualifiedNameUsesTailMatching(t *testing.T) {
	kind := probeKind(t, "mf.probe.column", MatchGlob, true, ".")

	res := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: "phone"}}, []string{"T_ORDER.PHONE", "t_order.email"})
	require.Len(t, res.Patterns, 1)
	require.Empty(t, res.Patterns[0].Error)
	require.Equal(t, []bool{true, false}, res.Patterns[0].Hits)
	require.Equal(t, 1, res.Patterns[0].Count)
	probeWithPolicy(t, kind, res)
}

// TestProbePatternsEmptyNames 空对象名清单是合法输入（只想知道正则能否编译）：
// 返回零命中而不是报错，界面据此只展示语法结论。
func TestProbePatternsEmptyNames(t *testing.T) {
	kind := probeKind(t, "mf.probe.empty", MatchRegex, false, "")

	res := ProbePatterns(kind, "", []PatternFields{{PatternValueKey: "^rm"}}, nil)
	require.Empty(t, res.Names)
	require.Equal(t, []bool{}, []bool(res.Patterns[0].Hits))
	require.Zero(t, res.Patterns[0].Count)
	require.Empty(t, res.Patterns[0].Error)
}
