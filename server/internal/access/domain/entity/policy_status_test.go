package entity

// 启用/禁用状态的语义：一条判据，两处消费（判定链与配置面）。
//
// 状态的取值与「什么算启用」必须收在本文件，否则会出现「配置页显示启用、判定链按停用处理」
// 这类两边各自成立却互相矛盾的缺陷。

import (
	"testing"

	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// TestDisabledPolicyNeverMatches 停用的策略一条都不命中，且原因唯一：
// 守卫排在所有维度之前，诊断面才不会出现「同一条停用规则一会儿报停用、一会儿报作用域不覆盖」。
func TestDisabledPolicyNeverMatches(t *testing.T) {
	obj := Object{Scope: Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, Kind: "db.table", Name: "t_order"}
	policy := Policy{
		Scope: obj.Scope, Kind: "db.column", Pattern: "t_order",
		Subjects: []Subject{{Type: SubjectAll}}, Effect: EffectDeny, Disabled: true,
	}
	// 种类都对不上（比停用更靠后的维度会先报错的写法），仍只报停用
	require.Equal(t, "policy is disabled", policy.MatchReason(nil, nil, obj, "t_order"))

	policy.Kind = obj.Kind
	policy.Scope = Scope{Type: consts.ResourceTypeDbName, Ref: "other"}
	require.Equal(t, "policy is disabled", policy.MatchReason(nil, nil, obj, "t_order"), "停用必须压过作用域不覆盖")

	// 对照：没停用时会走到后面的维度，说明上面那条不是恒返回
	policy.Disabled = false
	require.NotEqual(t, "policy is disabled", policy.MatchReason(nil, nil, obj, "t_order"))
}

// TestRecordEnabledTreatsZeroAsEnabled 只有显式禁用才算停用：零值与脏值都按启用处理。
//
// 零值必须按启用——本列之前的存量行、数据面直接构造的记录都是 0，把 0 读成停用会在升级瞬间
// 关掉所有已配的 deny 保护；脏值（手工改库写成 2）同样不能变成一个谁都没配过的停用态。
func TestRecordEnabledTreatsZeroAsEnabled(t *testing.T) {
	for status, enabled := range map[int8]bool{
		PolicyStatusEnabled:  true,
		PolicyStatusDisabled: false,
		0:                    true,
		2:                    true,
		-2:                   true,
	} {
		record := &PolicyRecord{Status: status}
		require.Equal(t, enabled, record.Enabled(), "状态 %d 的启用判定与预期不符", status)
		require.Equal(t, !enabled, record.ToPolicy().Disabled, "ToPolicy 必须把停用态带到裁决用的策略上")
	}
}

// TestNormalizePolicyStatus 写入侧只认「显式禁用」，其余（含未指定与脏值）一律落成启用，
// 保证库里不留 0：状态列的展示与「只看启用」的筛选都按显式取值匹配。
func TestNormalizePolicyStatus(t *testing.T) {
	require.Equal(t, PolicyStatusEnabled, NormalizePolicyStatus(0))
	require.Equal(t, PolicyStatusEnabled, NormalizePolicyStatus(PolicyStatusEnabled))
	require.Equal(t, PolicyStatusEnabled, NormalizePolicyStatus(7))
	require.Equal(t, PolicyStatusDisabled, NormalizePolicyStatus(PolicyStatusDisabled))
}

// TestRuleStatusSurvivesRecordRoundTrip 规则视图的状态来自代表行，展开成行时整组同一个值：
// 一条规则挂多个节点，状态是「这条规则」的属性，不是某个节点行的属性。
func TestRuleStatusSurvivesRecordRoundTrip(t *testing.T) {
	head := &PolicyRecord{ScopeGroup: "g1", ScopeHead: 1, Status: PolicyStatusDisabled, ScopeRef: "db1"}
	tail := &PolicyRecord{ScopeGroup: "g1", ScopeHead: 0, Status: PolicyStatusDisabled, ScopeRef: "db2"}
	rule := NewPolicyRule([]*PolicyRecord{head, tail})
	require.NotNil(t, rule)
	require.Equal(t, PolicyStatusDisabled, rule.Status)
	require.False(t, rule.ToRecord("db3", PatternFields{PatternValueKey: "rm"}).Enabled())
	require.Equal(t, PolicyStatusDisabled, rule.ToRecord("db3", PatternFields{PatternValueKey: "rm"}).Status, "新展开的作用域行沿用规则状态")
}
