package service

import (
	"mayfly-go/internal/access/domain/entity"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestExplainAgreesWithDecide 诊断面与判定面必须同源：Explain 的结论必须与 Decide 逐字段一致。
//
// 命中链一旦由第二套逻辑现算，「Explain 说放行、实际拒绝」会把排查引向反方向。
func TestExplainAgreesWithDecide(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	subjects := accountSubject(7)
	obj := tableObject("order_item", "read")

	cases := map[string][]entity.Policy{
		"无策略": nil,
		"具体 allow 压过宽 deny": {
			{Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Kind: "table", Pattern: "order_*", Subjects: subjects, Actions: []entity.Action{"read"}, Effect: entity.EffectAllow},
			{Id: 2, Scope: entity.Scope{Type: 2, Ref: "default/tag/"}, Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
		},
		"同具体度 deny 压过 allow": {
			{Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Kind: "table", Pattern: "order_*", Subjects: subjects, Effect: entity.EffectAllow},
			{Id: 3, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
		},
		"白名单模式未命中": {
			{Id: 4, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Kind: "table", Pattern: "pay_*", Subjects: subjects, Effect: entity.EffectAllow},
		},
		"非法效果不参与竞争": {
			{Id: 5, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Kind: "table", Pattern: "order_item", Subjects: subjects, Effect: "maybe"},
			{Id: 6, Scope: entity.Scope{Type: 2, Ref: "default/tag/"}, Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
		},
	}
	for name, policies := range cases {
		want := Decide(kind, subjects, obj, policies)
		got, hits := Explain(kind, subjects, obj, policies)
		require.Equal(t, want, got, "Explain 必须与 Decide 同结论：%s", name)
		require.Len(t, hits, len(policies), "每条候选策略都要有参与记录：%s", name)
	}
}

// TestExplainTracesWhyEachCandidateMissed 未命中原因必须逐条给出，
// 否则运维只能看到「没命中」，无法区分是作用域、动作、主体还是模式不匹配。
func TestExplainTracesWhyEachCandidateMissed(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	subjects := accountSubject(7)
	obj := tableObject("order_item", "read")
	scope := entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}

	policies := []entity.Policy{
		{Id: 1, Scope: scope, Kind: "table", Pattern: "order_*", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 2, Scope: scope, Kind: "other", Pattern: "order_item", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 3, Scope: entity.Scope{Type: 2, Ref: "other/db/"}, Kind: "table", Pattern: "order_item", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 4, Scope: scope, Kind: "table", Pattern: "order_item", Subjects: subjects, Actions: []entity.Action{"write"}, Effect: entity.EffectDeny},
		{Id: 5, Scope: scope, Kind: "table", Pattern: "order_item", Subjects: accountSubject(99), Effect: entity.EffectDeny},
		{Id: 6, Scope: scope, Kind: "table", Pattern: "pay_*", Subjects: subjects, Effect: entity.EffectDeny},
	}

	verdict, hits := Explain(kind, subjects, obj, policies)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason)
	require.Equal(t, uint64(1), verdict.PolicyId)

	reasons := make(map[uint64]string, len(hits))
	decisive := make(map[uint64]bool, len(hits))
	for _, hit := range hits {
		reasons[hit.PolicyId] = hit.Why
		decisive[hit.PolicyId] = hit.Decisive
	}
	require.Empty(t, reasons[1], "命中的策略不留未命中原因")
	require.True(t, decisive[1], "最终依据必须标出")
	require.Equal(t, "kind mismatch", reasons[2])
	require.Equal(t, "scope does not cover the object scope", reasons[3])
	require.Equal(t, "action not covered", reasons[4])
	require.Equal(t, "subject does not match", reasons[5])
	require.Equal(t, "pattern does not match the object name", reasons[6])
}

// TestExplainMarksSupersededAndAllowList 白名单模式下的拒绝，
// 依据是那条把作用域切成白名单的 allow，而不是「没有策略」。
func TestExplainMarksSupersededAndAllowList(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	subjects := accountSubject(7)
	obj := tableObject("order_item", "read")
	scope := entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}

	// 白名单：allow 只覆盖 pay_*，order_item 因此被默认拒绝
	verdict, hits := Explain(kind, subjects, obj, []entity.Policy{
		{Id: 7, Scope: scope, Kind: "table", Pattern: "pay_*", Subjects: subjects, Effect: entity.EffectAllow},
	})
	require.Equal(t, entity.ReasonDefaultDeny, verdict.Reason)
	require.True(t, AllowListScope(kind, []entity.Policy{
		{Id: 7, Scope: scope, Kind: "table", Pattern: "pay_*", Subjects: subjects, Effect: entity.EffectAllow},
	}, subjects, obj))
	require.Len(t, hits, 1)
	require.False(t, hits[0].Matched, "模式未命中，不能算命中")
	require.True(t, hits[0].Decisive, "正是这条 allow 把作用域切成了白名单")

	// 更具体的规则压过低具体度：低具体度那条命中但不是依据
	verdict, hits = Explain(kind, subjects, obj, []entity.Policy{
		{Id: 8, Scope: scope, Kind: "table", Pattern: "order_*", Subjects: subjects, Effect: entity.EffectAllow},
		{Id: 9, Scope: entity.Scope{Type: 2, Ref: "default/tag/"}, Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
	})
	require.True(t, verdict.Allowed)
	byId := make(map[uint64]entity.PolicyHit, len(hits))
	for _, hit := range hits {
		byId[hit.PolicyId] = hit
	}
	require.True(t, byId[8].Matched)
	require.True(t, byId[8].Decisive)
	require.True(t, byId[9].Matched, "低具体度的策略确实命中了对象")
	require.False(t, byId[9].Decisive, "但它被更具体的规则压过")
}

// TestExplainRecordsUnevaluatedCandidates 输入不完整导致裁决提前终止时，
// 候选策略必须如实标为「未被评估」，否则诊断面会显示成「全部未命中」。
func TestExplainRecordsUnevaluatedCandidates(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	obj := tableObject("order_item", "read")
	policies := []entity.Policy{
		{Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Kind: "table", Pattern: "*", Subjects: accountSubject(7), Effect: entity.EffectDeny},
	}

	verdict, hits := Explain(kind, nil, obj, policies)
	require.Equal(t, entity.ReasonIndeterminate, verdict.Reason)
	require.Len(t, hits, 1)
	require.False(t, hits[0].Matched)
	require.Contains(t, hits[0].Why, "not evaluated")
}
