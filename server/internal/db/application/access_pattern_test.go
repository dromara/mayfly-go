package application

import (
	"context"
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"

	"github.com/stretchr/testify/require"
)

// TestDbTablePatternCodec 表级结构化模式：字段只有 table，编译串必须与数据面
// NormalizeTableName 同口径（去 schema/引号、小写），否则「配了表规则不生效」。
func TestDbTablePatternCodec(t *testing.T) {
	RegisterAccessKinds()
	kind, ok := accessentity.GetKind("db.table")
	require.True(t, ok)

	compiled, err := kind.CompilePattern(accessentity.PatternFields{"table": " `PUBLIC`.`T_ORDER` "})
	require.NoError(t, err)
	require.Equal(t, "`PUBLIC`.`T_ORDER`", compiled.Display, "展示只去首尾空白，保留用户输入形态")
	require.Equal(t, "t_order", compiled.Normalized, "判定串与数据面共用 NormalizeTableName")
	require.Equal(t, "t_order", compiled.Tail)

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"table": "T_*"})
	require.NoError(t, err)
	require.Equal(t, "t_*", compiled.Normalized, "通配值同样归一化，glob 才能命中真实小写表名")

	value, err := kind.DecodePattern(accessentity.PatternFields{"table": " t_order "})
	require.NoError(t, err)
	require.Equal(t, accessentity.PatternFields{"table": "t_order"}, kind.EncodePattern(value))

	require.Equal(t, accessentity.PatternFields{"table": "t_order"}, kind.LegacyPatternFields(" t_order "))
	require.Empty(t, kind.LegacyPatternFields("  "))

	// 字段名拼错 / 缺必填字段都拒绝
	_, err = kind.CompilePattern(accessentity.PatternFields{"column": "phone"})
	policyErr := accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternUnknownField), policyErr.MsgId)

	_, err = kind.CompilePattern(accessentity.PatternFields{"table": "  "})
	policyErr = accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternFieldRequired), policyErr.MsgId)
	require.Contains(t, policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En)), "table")
}

// TestDbColumnPatternCodec 列级结构化模式：表字段可空（全局列规则），列字段必填；
// 编译时按表/列各自口径归一化并保留「限定符 + 尾段」拆分供集合判定使用。
func TestDbColumnPatternCodec(t *testing.T) {
	RegisterAccessKinds()
	kind, ok := accessentity.GetKind("db.column")
	require.True(t, ok)

	compiled, err := kind.CompilePattern(accessentity.PatternFields{"table": "`PUBLIC`.`T_ORDER`", "column": "`PHONE`"})
	require.NoError(t, err)
	require.Equal(t, "`PUBLIC`.`T_ORDER`.`PHONE`", compiled.Display)
	require.Equal(t, "t_order.phone", compiled.Normalized)
	require.Equal(t, "t_order", compiled.Qualifier)
	require.Equal(t, "phone", compiled.Tail)

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"column": "Phone"})
	require.NoError(t, err)
	require.Equal(t, "Phone", compiled.Display)
	require.Equal(t, "phone", compiled.Normalized)
	require.Empty(t, compiled.Qualifier, "无表归属的全局列规则没有限定符")
	require.Equal(t, "phone", compiled.Tail)

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"table": "T_*", "column": "phone_*"})
	require.NoError(t, err)
	require.Equal(t, "t_*.phone_*", compiled.Normalized)

	value, err := kind.DecodePattern(accessentity.PatternFields{"table": "t_order", "column": "phone"})
	require.NoError(t, err)
	require.Equal(t, accessentity.PatternFields{"table": "t_order", "column": "phone"}, kind.EncodePattern(value))
	value, err = kind.DecodePattern(accessentity.PatternFields{"column": "phone"})
	require.NoError(t, err)
	require.Equal(t, accessentity.PatternFields{"column": "phone"}, kind.EncodePattern(value), "空表字段不回写")

	require.Equal(t, accessentity.PatternFields{"table": "t_order", "column": "phone"}, kind.LegacyPatternFields("t_order.phone"))
	require.Equal(t, accessentity.PatternFields{"column": "phone"}, kind.LegacyPatternFields("phone"))
	require.Equal(t, accessentity.PatternFields{"table": "schema.t_order", "column": "phone"}, kind.LegacyPatternFields("schema.t_order.phone"))
	require.Empty(t, kind.LegacyPatternFields("  "))

	_, err = kind.CompilePattern(accessentity.PatternFields{"table": "t_order"})
	policyErr := accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternFieldRequired), policyErr.MsgId)
	require.Contains(t, policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En)), "column")

	_, err = kind.CompilePattern(accessentity.PatternFields{"table": "t_order", "column": "phone", "schema": "public"})
	policyErr = accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternUnknownField), policyErr.MsgId)
}

// TestDbTableRegexMatcherKeepsRawPattern 数据面种类带表名归一化（去 schema/引号/小写），
// 选择 regex 匹配器时判定串必须保留用户原文，不能被 NormalizeTableName 截断或改写；
// 保存校验、试算与判定必须同源。
func TestDbTableRegexMatcherKeepsRawPattern(t *testing.T) {
	RegisterAccessKinds()
	kind, ok := accessentity.GetKind("db.table")
	require.True(t, ok)

	record := &accessentity.PolicyRecord{
		ScopeType:   consts.ResourceTypeDbName,
		ScopeRef:    "db1",
		ObjectKind:  "db.table",
		Pattern:     accessentity.PatternFields{"table": `^t_.*`},
		Matcher:     accessentity.MatchRegex,
		SubjectType: string(accessentity.SubjectAll),
		Actions:     []accessentity.Action{accessentity.ActionAccess},
		Effect:      accessentity.EffectDeny,
	}
	require.NoError(t, record.Validate(), "正则模式不能被当标识符归一化后校验")
	policy := record.ToPolicy()
	require.Equal(t, `^t_.*`, policy.Pattern, "正则判定串必须保留用户原文")

	subjects := []accessentity.Subject{{Type: accessentity.SubjectAll}}
	obj := accessentity.Object{
		Scope:  accessentity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"},
		Kind:   "db.table",
		Name:   "t_order",
		Action: accessentity.ActionAccess,
	}
	require.True(t, policy.Matches(kind, subjects, obj, kind.NormalizedName("t_order")), "^t_.* 应命中 t_order")
	obj.Name = "sys_user"
	require.False(t, policy.Matches(kind, subjects, obj, kind.NormalizedName("sys_user")))

	res := accessentity.ProbePatterns(kind, record.Matcher, []accessentity.PatternFields{record.Pattern}, []string{"t_order", "sys_user"})
	require.Len(t, res.Patterns, 1)
	require.Empty(t, res.Patterns[0].Error, "带点号的正则不能被表名归一化截断成错误语义")
	require.Equal(t, []bool{true, false}, res.Patterns[0].Hits)
}
