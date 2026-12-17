package application

import (
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// preselectPolicies 覆盖三种作用域形态（编码 / 祖先路径 / 精确路径）与跨资源类型，
// 用来验证「按作用域预筛」不改变任何结论。
func preselectPolicies() []entity.Policy {
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	return []entity.Policy{
		{Id: 1, Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, Kind: policyTestKind, Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 2, Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/"}, Kind: policyTestKind, Pattern: "secret_*", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 3, Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}, Kind: policyTestKind, Pattern: "users", Subjects: subjects, Effect: entity.EffectAllow},
		{Id: 4, Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db12"}, Kind: policyTestKind, Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 5, Scope: entity.Scope{Type: consts.ResourceTypeDbInstance, Ref: "inst1"}, Kind: policyTestKind, Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny},
	}
}

func preselectObjects() []entity.Object {
	return []entity.Object{
		tableObj("users"),
		tableObj("secret_orders"),
		batchObj("t1", policyTestPath),
		{Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, Kind: policyTestKind, Name: "t1", Action: "read"},
		{Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db12"}, Kind: policyTestKind, Name: "t1", Action: "read"},
		{Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db2"}, Kind: policyTestKind, Name: "t1", Action: "read"},
		{Scope: entity.Scope{Type: consts.ResourceTypeDbName, Ref: "dbCode", Paths: []string{"other/2|inst2/22|dbCode/"}}, Kind: policyTestKind, Name: "t1", Action: "read"},
	}
}

// TestPreselectedCandidatesKeepVerdict 预筛只缩小候选集，不得改变任何结论：
// 候选集必须是 scopeCovers 的超集，漏一条就是漏判（把 deny 漏成 defer）。
func TestPreselectedCandidatesKeepVerdict(t *testing.T) {
	ensurePolicyTestKind()
	policies := preselectPolicies()

	full := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}
	preselected := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies, preselect: true}}

	for _, obj := range preselectObjects() {
		require.Equal(t, full.Decide(loginCtx(7), obj), preselected.Decide(loginCtx(7), obj),
			"预筛改变了结论：scope=%+v name=%s", obj.Scope, obj.Name)
	}
}

// TestDecideAllDoesNotShareCandidatesAcrossScopes 批量判定的候选集复用必须按作用域：
// 候选集已预筛，共用别的作用域的结果等于把别的作用域的策略当成本作用域的候选。
func TestDecideAllDoesNotShareCandidatesAcrossScopes(t *testing.T) {
	ensurePolicyTestKind()
	source := &fakePolicySource{
		policies:  []entity.Policy{tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectAccount, Id: 7}})},
		preselect: true,
	}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: source}

	otherDb := entity.Object{
		Scope:  entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db2", Paths: []string{"other/2|inst2/22|db2/"}},
		Kind:   policyTestKind,
		Name:   "t1",
		Action: "read",
	}
	verdicts := app.DecideAll(loginCtx(7), []entity.Object{batchObj("t1", policyTestPath), otherDb})

	require.Len(t, verdicts, 2)
	require.Equal(t, 2, source.calls, "两个作用域必须各取一次候选集")
	require.False(t, verdicts[0].Allowed, "策略作用域覆盖第一个库，必须拒绝")
	require.True(t, verdicts[1].Allowed, "另一个库不受该策略保护：共用候选集会把它误拒")
}

// TestExplainSeesPoliciesFilteredOutByPreselection 诊断面必须拿到全量候选：
// 预筛滤掉的那条正是「作用域不覆盖」，而它是「配了为什么不生效」最常见的答案。
func TestExplainSeesPoliciesFilteredOutByPreselection(t *testing.T) {
	ensurePolicyTestKind()
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	covering := tablePolicy(entity.EffectDeny, subjects)
	other := covering
	other.Id = 2
	other.Scope = entity.Scope{Type: consts.ResourceTypeDbName, Ref: "other-db"}

	source := &fakePolicySource{policies: []entity.Policy{covering, other}, preselect: true}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: source}

	res, err := app.Explain(loginCtx(7), 7, tableObj("users"))
	require.NoError(t, err)
	require.Equal(t, 1, source.kindCalls, "诊断面走全量候选入口")
	require.Equal(t, 2, res.Candidates, "诊断面必须列出全部候选，含作用域不覆盖的那条")
	require.Equal(t, entity.ReasonPolicyDeny, res.Verdict.Reason)
	require.Equal(t, app.Decide(loginCtx(7), tableObj("users")), res.Verdict, "诊断面与判定面结论必须一致")

	why := make(map[uint64]string, len(res.Hits))
	for _, hit := range res.Hits {
		why[hit.PolicyId] = hit.Why
	}
	require.Equal(t, "scope does not cover the object scope", why[2], "被预筛滤掉的策略必须给出未命中原因")
}
