package application

import (
	"context"
	"strings"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// TestMatchProbeUsesRegisteredKind 试算必须走注册表里的种类声明（含归一化口径），
// 而不是按调用方传来的字符串现算：否则界面说的命中数与判定链不是同一件事。
func TestMatchProbeUsesRegisteredKind(t *testing.T) {
	key := "mf.probeapp.table"
	entity.EnsureKind(&entity.ObjectKind{
		Key: key, Parent: []int8{consts.ResourceTypeDbName}, Actions: []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob,
		Normalize: strings.ToLower, NormalizeKey: "lower",
	})
	app := &policyAppImpl{}

	res, err := app.MatchProbe(context.Background(), key, "", []entity.PatternFields{{entity.PatternValueKey: "T_US*"}}, []string{"t_user", "sys_config"})
	require.NoError(t, err)
	require.Equal(t, entity.MatchGlob, res.Matcher)
	require.Equal(t, 1, res.Patterns[0].Count, "大写模式按种类归一后仍命中（与判定链同一口径）")
	require.Equal(t, []bool{true, false}, res.Patterns[0].Hits)

	// 显式匹配器优先于种类默认，与 Policy.EffectiveMatcher 同口径
	explicit, err := app.MatchProbe(context.Background(), key, entity.MatchExact, []entity.PatternFields{{entity.PatternValueKey: "t_us*"}}, []string{"t_user"})
	require.NoError(t, err)
	require.Equal(t, entity.MatchExact, explicit.Matcher)
	require.Zero(t, explicit.Patterns[0].Count, "精确匹配器下 * 是字面量：不得按 glob 给出假命中")
}

// TestMatchProbeRejectsUnknownKind 种类未注册必须报错而不是返回「全不命中」：
// 后者在界面上会被读成「这条模式确实拦不住任何东西」，而真实原因是种类键写错。
func TestMatchProbeRejectsUnknownKind(t *testing.T) {
	app := &policyAppImpl{}
	// 先把自己要用的种类注册好（用本用例专属键：同包其它用例已把 mf.probeapp.table 按不同声明注册过，
	// 复用会直接 panic），否则「匹配器未登记」这条分支会被「种类未注册」抢先报出（用例假绿）
	entity.EnsureKind(&entity.ObjectKind{
		Key: "mf.probeapp.reject", Parent: []int8{consts.ResourceTypeDbName},
		DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob,
	})

	_, err := app.MatchProbe(context.Background(), "mf.probeapp.nope", "", []entity.PatternFields{{entity.PatternValueKey: "x"}}, []string{"x"})
	require.Error(t, err)

	_, err = app.MatchProbe(context.Background(), "mf.probeapp.reject", "nope", []entity.PatternFields{{entity.PatternValueKey: "x"}}, []string{"x"})
	require.Error(t, err, "未登记的匹配器不能静默按不命中处理")
}

// TestMatchProbeBoundsInput 试算是同步的 模式数 × 对象名数 匹配，超限必须报错而非静默截断：
// 截断会让「命中 N 张表」变成一个偏小的假数字。
func TestMatchProbeBoundsInput(t *testing.T) {
	key := "mf.probeapp.bound"
	entity.EnsureKind(&entity.ObjectKind{
		Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob,
	})
	app := &policyAppImpl{}

	oversized := make([]string, maxProbeNames+1)
	for i := range oversized {
		oversized[i] = "t"
	}
	_, err := app.MatchProbe(context.Background(), key, "", []entity.PatternFields{{entity.PatternValueKey: "t*"}}, oversized)
	require.Error(t, err)

	_, err = app.MatchProbe(context.Background(), key, "", make([]entity.PatternFields, maxProbePatterns+1), []string{"t"})
	require.Error(t, err)

	// 边界内正常返回（含空对象名清单：只想知道模式能否编译）
	res, err := app.MatchProbe(context.Background(), key, "", []entity.PatternFields{{entity.PatternValueKey: "t*"}}, nil)
	require.NoError(t, err)
	require.Empty(t, res.Names)
}
