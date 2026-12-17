package entity

import (
	"context"
	"strings"
	"testing"

	"mayfly-go/internal/access/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"

	"github.com/stretchr/testify/require"
)

func TestPatternFieldsHelpers(t *testing.T) {
	var nilFields PatternFields
	require.Equal(t, "", nilFields.Get("table"))
	require.Empty(t, nilFields.Clone(), "nil 字段表 Clone 返回空表而不是 panic")
	require.True(t, nilFields.Equal(PatternFields{}), "nil 与空表语义相同")

	original := PatternFields{"table": "t_order", "column": "phone"}
	clone := original.Clone()
	clone["table"] = "t_user"
	require.Equal(t, "t_order", original["table"], "Clone 必须深拷贝，避免同组多行共享底层 map")
	require.True(t, original.Equal(PatternFields{"table": "t_order", "column": "phone"}))
	require.False(t, original.Equal(PatternFields{"table": "t_order"}), "少一个字段即不相等")

	// Key 与字段键顺序无关，且按长度前缀拼接：值里带分隔符不会与另一组键值碰撞
	require.Equal(t, original.Key(), PatternFields{"column": "phone", "table": "t_order"}.Key())
	require.NotEqual(t, original.Key(), PatternFields{"table": "t_order"}.Key())
	require.NotEqual(t,
		PatternFields{"a": "1:2:b"}.Key(),
		PatternFields{"a": "1", "2": "b"}.Key(),
		"不同字段集合的 Key 不得碰撞")
}

// TestDefaultValuePatternCodec 未声明专属 codec 的种类走默认单字段 value 解码：
// 归一化、限定符拆分、编解码往返与旧串转换都按种类声明执行。
func TestDefaultValuePatternCodec(t *testing.T) {
	kind := &ObjectKind{
		Key: "mf.default-codec", QualifierSep: ".", Normalize: strings.ToLower, NormalizeKey: "lower",
	}

	compiled, err := kind.CompilePattern(PatternFields{PatternValueKey: " T_Order.Phone "})
	require.NoError(t, err)
	require.Equal(t, " T_Order.Phone ", compiled.Display, "展示保留字段原文")
	require.Equal(t, "t_order.phone", compiled.Normalized, "判定串按种类口径归一化")
	require.Equal(t, "t_order", compiled.Qualifier)
	require.Equal(t, "phone", compiled.Tail)

	value, err := kind.DecodePattern(PatternFields{PatternValueKey: "order_*"})
	require.NoError(t, err)
	require.Equal(t, PatternFields{PatternValueKey: "order_*"}, kind.EncodePattern(value))
	require.Equal(t, PatternFields{PatternValueKey: "raw"}, kind.LegacyPatternFields("raw"))
	require.Equal(t, PatternFields{}, kind.LegacyPatternFields(""))

	// 未知字段拒绝：字段名拼错（table 写成 value 之外）不能静默忽略成永不命中的规则
	_, err = kind.DecodePattern(PatternFields{"table": "t_order"})
	policyErr := AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternUnknownField), policyErr.MsgId)
	require.Equal(t, "pattern", policyErr.Field)
	require.Contains(t, policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En)), "table")

	// 空表按「模式为空」拒绝；缺 value / 纯空白按缺必填字段拒绝
	for _, fields := range []PatternFields{nil, {}} {
		_, err = kind.DecodePattern(fields)
		policyErr = AsPolicyError(err)
		require.NotNil(t, policyErr, "fields=%v", fields)
		require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternRequired), policyErr.MsgId)
	}
	for _, fields := range []PatternFields{{PatternValueKey: "  "}} {
		_, err = kind.DecodePattern(fields)
		policyErr = AsPolicyError(err)
		require.NotNil(t, policyErr, "fields=%v", fields)
		require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternFieldRequired), policyErr.MsgId)
		require.Contains(t, policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En)), "value")
	}
}

// TestPatternFieldsTextFallback 拿不到种类声明或解码失败时的可读文本兜底：
// 绝不能把 JSON 原文直接吐给界面。
func TestPatternFieldsTextFallback(t *testing.T) {
	require.Equal(t, "", PatternFieldsText(nil))
	require.Equal(t, "foo", PatternFieldsText(PatternFields{"value": "foo"}))
	require.Equal(t, `rm\s+-rf`, PatternFieldsText(PatternFields{"regex": `rm\s+-rf`}))
	// 与资源无关的通用兜底：不硬编码任何具体资源字段名，一律按键字典序拼接
	require.Equal(t, "phone.t_order", PatternFieldsText(PatternFields{"table": "t_order", "column": "phone"}))
	require.Equal(t, "users", PatternFieldsText(PatternFields{"collection": "users"}))
	require.Equal(t, "users.app", PatternFieldsText(PatternFields{"database": "app", "collection": "users"}))
	require.Equal(t, "a.b", PatternFieldsText(PatternFields{"y": "b", "x": "a"}), "未识别键按字典序拼接兜底")
}

// TestEffectivePatternKeepsRegexVerbatim 正则匹配器使用保留原文的判定串，其余匹配器使用归一化串：
// 标识符归一化会改写正则转义（\D→\d）、大小写与首尾空白，保存校验/试算/判定必须同源选串。
func TestEffectivePatternKeepsRegexVerbatim(t *testing.T) {
	compiled := CompiledPattern{Display: ` ^\D+$ `, Normalized: `^\d+$`}
	require.Equal(t, ` ^\D+$ `, EffectivePattern(MatchRegex, compiled))
	for _, matcher := range []string{MatchExact, MatchPrefix, MatchGlob, ""} {
		require.Equal(t, `^\d+$`, EffectivePattern(matcher, compiled), matcher)
	}
}

// pairDisplayCodec 测试用自定义结构化 codec：验证引擎按种类声明分派解码/编译/展示，
// 而不是把字段格式写死在引擎里。
type pairDisplayCodec struct{}

func (pairDisplayCodec) Decode(fields PatternFields) (PatternValue, error) {
	cleaned, err := DecodePatternFields(fields, "a", "b")
	if err != nil {
		return nil, err
	}
	if cleaned["a"] == "" {
		return nil, PatternFieldRequiredError("a")
	}
	return map[string]string{"a": cleaned["a"], "b": cleaned["b"]}, nil
}

func (pairDisplayCodec) Encode(value PatternValue) PatternFields {
	pair, _ := value.(map[string]string)
	return PatternFields{"a": pair["a"], "b": pair["b"]}
}

func (pairDisplayCodec) Compile(_ *ObjectKind, value PatternValue) CompiledPattern {
	pair, _ := value.(map[string]string)
	return CompiledPattern{
		Display:    pair["a"] + "/" + pair["b"],
		Normalized: strings.ToLower(pair["a"] + "|" + pair["b"]),
		Qualifier:  pair["a"],
		Tail:       pair["b"],
	}
}

func (pairDisplayCodec) Legacy(raw string) PatternFields {
	return PatternFields{"a": raw}
}

func TestDisplayPatternDispatchesByKindCodec(t *testing.T) {
	const key = "test.pattern-display-kind"
	EnsureKind(&ObjectKind{
		Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
		Pattern: PatternSpec{
			Fields:   []PatternField{{Key: "a"}, {Key: "b"}},
			JoinSep:  "/",
			Codec:    pairDisplayCodec{},
			CodecKey: "test.pair",
		},
	})
	kind, ok := GetKind(key)
	require.True(t, ok)

	fields := PatternFields{"a": "Outer", "b": "Inner"}
	compiled, err := kind.CompilePattern(fields)
	require.NoError(t, err)
	require.Equal(t, "Outer/Inner", compiled.Display)
	require.Equal(t, "outer|inner", compiled.Normalized)
	require.Equal(t, "Outer", compiled.Qualifier)
	require.Equal(t, "Inner", compiled.Tail)

	require.Equal(t, "Outer/Inner", kind.DisplayPattern(fields))
	require.Equal(t, "Outer/Inner", DisplayPattern(key, fields))

	// 解码失败回退字段值拼接（仍给可读文本，而不是空白或报错中断列表渲染）
	require.Equal(t, "x", kind.DisplayPattern(PatternFields{PatternValueKey: "x"}))

	// 未注册种类走通用拼接兜底（字段键字典序）
	require.Equal(t, "phone.t_order", DisplayPattern("mf.unregistered-display-kind", PatternFields{"table": "t_order", "column": "phone"}))
	require.Equal(t, PatternFields{"value": "raw"}, LegacyPatternFields("mf.unregistered-display-kind", "raw"))
	require.Equal(t, PatternFields{"a": "raw"}, LegacyPatternFields(key, "raw"))
}

// TestDisplayPatternFallbackFollowsSpecOrder 解码失败时按种类声明字段顺序与分隔符拼展示串，
// 而不是退回字段键字典序（依赖字段链顺序的多层对象名不能错位）。
func TestDisplayPatternFallbackFollowsSpecOrder(t *testing.T) {
	const key = "test.pattern-display-fallback"
	EnsureKind(&ObjectKind{
		Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
		Pattern: PatternSpec{Fields: []PatternField{{Key: "table"}, {Key: "column"}}, JoinSep: "/"},
	})
	// 未声明 codec 的种类走默认 value 字段解码，多字段表解码失败 → 按声明字段顺序兜底拼接
	require.Equal(t, "t_order/phone", DisplayPattern(key, PatternFields{"table": "t_order", "column": "phone"}))
}
