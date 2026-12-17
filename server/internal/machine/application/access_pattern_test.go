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

// TestMachineCommandPatternCodec 命令结构化模式：字段只有 regex，保留正则首尾空白语义
// （正则可精确匹配空格），只拒绝纯空白；坏正则走策略校验时指向 pattern 字段。
func TestMachineCommandPatternCodec(t *testing.T) {
	RegisterAccessKinds()
	kind, ok := accessentity.GetKind(AccessKindMachineCmd)
	require.True(t, ok)

	fields := accessentity.PatternFields{"regex": " ^rm "}
	compiled, err := kind.CompilePattern(fields)
	require.NoError(t, err)
	require.Equal(t, " ^rm ", compiled.Display)
	require.Equal(t, " ^rm ", compiled.Normalized, "正则模式不得做 trim/小写归一（会改变正则语义）")
	require.Equal(t, " ^rm ", compiled.Tail)

	value, err := kind.DecodePattern(fields)
	require.NoError(t, err)
	require.Equal(t, fields, kind.EncodePattern(value))

	require.Equal(t, accessentity.PatternFields{"regex": " rm "}, kind.LegacyPatternFields(" rm "))
	require.Empty(t, kind.LegacyPatternFields(""))

	_, err = kind.CompilePattern(accessentity.PatternFields{"regex": " \t "})
	policyErr := accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternFieldRequired), policyErr.MsgId)
	require.Contains(t, policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En)), "regex")

	_, err = kind.CompilePattern(accessentity.PatternFields{"value": "rm"})
	policyErr = accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternUnknownField), policyErr.MsgId)

	// 保存校验按正则编译：坏正则拒存，错误指向 pattern 字段而不是让规则静默不命中
	err = (&accessentity.PolicyRecord{
		ScopeType:   consts.ResourceTypeMachine,
		ScopeRef:    "default/1|m1/",
		ObjectKind:  AccessKindMachineCmd,
		Pattern:     accessentity.PatternFields{"regex": "([unclosed"},
		SubjectType: string(accessentity.SubjectAll),
		Actions:     []accessentity.Action{accessentity.ActionExec},
		Effect:      accessentity.EffectDeny,
	}).Validate()
	policyErr = accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, "pattern", policyErr.Field)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternInvalidRegex), policyErr.MsgId)
}
