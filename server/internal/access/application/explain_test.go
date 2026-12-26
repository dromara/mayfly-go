package application

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/contextx"

	"github.com/stretchr/testify/require"
)

// ctxAccountScopeChecker 资源树替身：与真实实现一样从 ctx 里取登录账号，
// 用来钉住「Explain 模拟目标账号时必须连 ctx 一起换」。
type ctxAccountScopeChecker struct {
	seenAccountIds []uint64
	denyAccountId  uint64
	noAccountErr   error
}

func (c *ctxAccountScopeChecker) CanAccess(_ context.Context, accountId uint64, _ ...string) error {
	c.seenAccountIds = append(c.seenAccountIds, accountId)
	if accountId == c.denyAccountId {
		return errors.New("denied by resource scope")
	}
	return nil
}

func (c *ctxAccountScopeChecker) CanAccessByCode(ctx context.Context, _ int8, _ string) error {
	la := contextx.GetLoginAccount(ctx)
	if la == nil {
		c.seenAccountIds = append(c.seenAccountIds, 0)
		return c.noAccountErr
	}
	return c.CanAccess(ctx, la.Id)
}

func (c *ctxAccountScopeChecker) CanAccessBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	return c.CanAccessByCode(ctx, resourceType, resourceCode)
}

// TestExplainSimulatesTargetAccountOnScopeFallback 解释别人的权限时，资源树回退也必须按
// 目标账号判：它读的是 ctx 里的登录账号，只换 sess.accountId 会让「策略层按目标账号、
// 资源树按调用者」自相矛盾。
func TestExplainSimulatesTargetAccountOnScopeFallback(t *testing.T) {
	ensurePolicyTestKind()
	checker := &ctxAccountScopeChecker{denyAccountId: 42}
	app := &accessAppImpl{scopeChecker: checker, policySource: &fakePolicySource{}}

	// 管理员（1）解释账号 42：无策略 → defer → 资源树必须按 42 判并拒绝
	res, err := app.Explain(loginCtx(1), 42, tableObj("order_item"))
	require.NoError(t, err)
	require.Equal(t, entity.ReasonScopeDeny, res.Verdict.Reason)
	require.Error(t, res.Verdict.Cause)
	require.Equal(t, []uint64{42}, checker.seenAccountIds)

	// 解释账号 1 自己：放行
	checker.seenAccountIds = nil
	res, err = app.Explain(loginCtx(1), 1, tableObj("order_item"))
	require.NoError(t, err)
	require.True(t, res.Verdict.Allowed)
	require.Equal(t, []uint64{1}, checker.seenAccountIds)

	// 解释系统任务（accountId=0）：ctx 里的调用者账号必须被抹掉，
	// 否则系统任务的结论会跟着「谁点的解释」变；无策略时以全员主体走策略层后回落资源树
	checker.seenAccountIds = nil
	res, err = app.Explain(loginCtx(1), 0, tableObj("order_item"))
	require.NoError(t, err)
	require.Equal(t, []uint64{0}, checker.seenAccountIds)
	require.Equal(t, []entity.Subject{{Type: entity.SubjectAll}}, res.Subjects, "系统任务以全员主体参与策略裁决")
	require.Empty(t, res.Hits, "无策略时命中链应为空")
}

// TestExplainReturnsHitChainAndSubjects 命中链、主体集与候选数必须一并给出：
// 少了任何一项，运维都无法判断「主体到底算没算上」。
func TestExplainReturnsHitChainAndSubjects(t *testing.T) {
	ensurePolicyTestKind()
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 42}}
	checker := &ctxAccountScopeChecker{}
	app := &accessAppImpl{
		scopeChecker: checker,
		policySource: &fakePolicySource{policies: []entity.Policy{tablePolicy(entity.EffectDeny, subjects)}},
	}

	res, err := app.Explain(loginCtx(1), 42, tableObj("order_item"))
	require.NoError(t, err)
	require.Equal(t, entity.ReasonPolicyDeny, res.Verdict.Reason)
	require.Equal(t, uint64(1), res.Verdict.PolicyId)
	require.Equal(t, subjects, res.Subjects)
	require.Equal(t, 1, res.Candidates)
	require.False(t, res.AllowList)
	require.Len(t, res.Hits, 1)
	require.True(t, res.Hits[0].Matched)
	require.True(t, res.Hits[0].Decisive)
	require.Empty(t, checker.seenAccountIds, "策略层已决时不得再走资源树")
}

// TestExplainSurfacesPolicyLoadFailure 策略读不出来时必须报错，而不是给一个
// 看不出原因的「不可判定」——诊断工具的价值就是报出真实故障。
func TestExplainSurfacesPolicyLoadFailure(t *testing.T) {
	ensurePolicyTestKind()
	app := &accessAppImpl{
		scopeChecker: &ctxAccountScopeChecker{},
		policySource: &fakePolicySource{err: errors.New("db down")},
	}

	_, err := app.Explain(loginCtx(1), 42, tableObj("order_item"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "db down")
}

// TestExplainSkipsSubjectResolutionForIrrelevantPolicies 停用、种类/作用域/动作不覆盖、
// 模式不匹配的 deny 以及主体已被全员/本账号满足的策略都不影响裁决，
// 即使它们带团队/角色主体，也不得因主体解析器不可用而让整个诊断失败。
func TestExplainSkipsSubjectResolutionForIrrelevantPolicies(t *testing.T) {
	ensurePolicyTestKind()
	obj := tableObj("order_item")
	scope := obj.Scope
	teamOnly := []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}
	otherScope := scope
	otherScope.Ref = "other-db"

	policies := []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "*", Subjects: teamOnly, Effect: entity.EffectDeny, Disabled: true},
		{Id: 2, Scope: otherScope, Kind: policyTestKind, Pattern: "*", Subjects: teamOnly, Effect: entity.EffectDeny},
		{Id: 3, Scope: scope, Kind: policyTestKind, Pattern: "*", Subjects: teamOnly, Actions: []entity.Action{"write"}, Effect: entity.EffectDeny},
		{Id: 4, Scope: scope, Kind: "other.kind", Pattern: "*", Subjects: teamOnly, Effect: entity.EffectDeny},
		{Id: 5, Scope: scope, Kind: policyTestKind, Pattern: "other_*", Subjects: teamOnly, Effect: entity.EffectDeny},
		{Id: 6, Scope: scope, Kind: policyTestKind, Pattern: "order_item", Subjects: []entity.Subject{{Type: entity.SubjectAll}, {Type: entity.SubjectTeam, Id: 9}}, Effect: entity.EffectDeny},
		{Id: 7, Scope: scope, Kind: policyTestKind, Pattern: "order_item", Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}, {Type: entity.SubjectTeam, Id: 9}}, Effect: entity.EffectDeny},
		{Id: 8, Scope: scope, Kind: policyTestKind, Pattern: "*", Subjects: []entity.Subject{{Type: entity.SubjectRole, Id: 3}}, Effect: entity.EffectDeny, Disabled: true},
	}
	app := &accessAppImpl{
		scopeChecker:    &fakeScopeChecker{},
		subjectResolver: &fakeSubjectResolver{err: errors.New("team query failed")},
		roleResolver:    nil,
		policySource:    &fakePolicySource{policies: policies},
	}

	res, err := app.Explain(loginCtx(7), 7, obj)
	require.NoError(t, err, "无关/停用策略不得让诊断因主体解析器失败而报错")
	require.Equal(t, entity.ReasonPolicyDeny, res.Verdict.Reason)

	why := make(map[uint64]string, len(res.Hits))
	for _, hit := range res.Hits {
		why[hit.PolicyId] = hit.Why
	}
	require.Equal(t, "policy is disabled", why[1])
	require.Equal(t, "scope does not cover the object scope", why[2])
	require.Equal(t, "action not covered", why[3])
	require.Equal(t, "kind mismatch", why[4])
	require.Equal(t, "pattern does not match the object name", why[5], "模式不匹配的 deny 无需解析主体即应给出准确原因")
}

// TestExplainResolvesSubjectsOnlyWhenTheyCanChangeVerdict 真正可能影响裁决的策略
// （模式命中的 deny / 任意覆盖作用域与动作的 allow）仍按需解析主体；解析器失败时保持 fail-closed。
func TestExplainResolvesSubjectsOnlyWhenTheyCanChangeVerdict(t *testing.T) {
	ensurePolicyTestKind()
	obj := tableObj("order_item")
	scope := obj.Scope
	teamOnly := []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}

	resolver := &fakeSubjectResolver{err: errors.New("team query failed")}
	app := &accessAppImpl{
		scopeChecker:    &fakeScopeChecker{},
		subjectResolver: resolver,
		policySource: &fakePolicySource{policies: []entity.Policy{
			{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "order_item", Subjects: teamOnly, Effect: entity.EffectDeny},
		}},
	}
	_, err := app.Explain(loginCtx(7), 7, obj)
	require.Error(t, err, "模式命中的团队 deny 可能改变结论，主体解析失败必须报错")
	require.Equal(t, 1, resolver.calls)

	// allow 即使模式不匹配也可能把作用域切到白名单模式（AllowList 不看模式），同样需要主体
	resolver = &fakeSubjectResolver{err: errors.New("team query failed")}
	app = &accessAppImpl{
		scopeChecker:    &fakeScopeChecker{},
		subjectResolver: resolver,
		policySource: &fakePolicySource{policies: []entity.Policy{
			{Id: 2, Scope: scope, Kind: policyTestKind, Pattern: "pay_*", Subjects: teamOnly, Effect: entity.EffectAllow},
		}},
	}
	_, err = app.Explain(loginCtx(7), 7, obj)
	require.Error(t, err, "覆盖作用域的团队 allow 会切白名单，必须解析主体")
	require.Equal(t, 1, resolver.calls)
}

// TestExplainResolvesRelevantTeamAndRoleSubjects 相关的团队/角色主体必须正常解析并参与
// 命中与白名单结论，诊断结果与普通裁决一致。
func TestExplainResolvesRelevantTeamAndRoleSubjects(t *testing.T) {
	ensurePolicyTestKind()
	obj := tableObj("order_item")
	scope := obj.Scope

	// 团队 allow（模式不匹配）命中主体 → 进入白名单模式 → 默认拒绝
	teamResolver := &fakeSubjectResolver{teamIds: []uint64{9}}
	app := &accessAppImpl{
		scopeChecker:    &fakeScopeChecker{},
		subjectResolver: teamResolver,
		policySource: &fakePolicySource{policies: []entity.Policy{
			{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "pay_*", Subjects: []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}, Effect: entity.EffectAllow},
		}},
	}
	res, err := app.Explain(loginCtx(7), 7, obj)
	require.NoError(t, err)
	require.Equal(t, 1, teamResolver.calls)
	require.True(t, res.AllowList)
	require.Equal(t, entity.ReasonDefaultDeny, res.Verdict.Reason)
	require.Contains(t, res.Subjects, entity.Subject{Type: entity.SubjectTeam, Id: 9})
	require.Equal(t, res.Verdict, app.Decide(loginCtx(7), obj))

	// 角色 deny（模式命中）→ 解析角色并拒绝
	roleResolver := &countingRoleResolver{roleIds: []uint64{3}}
	app = &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		roleResolver: roleResolver,
		policySource: &fakePolicySource{policies: []entity.Policy{
			{Id: 2, Scope: scope, Kind: policyTestKind, Pattern: "order_item", Subjects: []entity.Subject{{Type: entity.SubjectRole, Id: 3}}, Effect: entity.EffectDeny},
		}},
	}
	res, err = app.Explain(loginCtx(7), 7, obj)
	require.NoError(t, err)
	require.Equal(t, 1, roleResolver.calls)
	require.Equal(t, entity.ReasonPolicyDeny, res.Verdict.Reason)
	require.Equal(t, uint64(2), res.Verdict.PolicyId)
	require.Contains(t, res.Subjects, entity.Subject{Type: entity.SubjectRole, Id: 3})
}

// TestExplainAllowListExemptKindMatchesDataPlane AllowListExempt 种类（如 db.row）：
// allow 只对命中模式的对象生效，未命中对象不得被 Explain 解释成白名单 default deny，
// 且解释结论必须与 Decide 一致（数据面 RowFilters 对未命中表不处理）。
func TestExplainAllowListExemptKindMatchesDataPlane(t *testing.T) {
	const exemptKind = "test.allowlist-exempt"
	if _, ok := entity.GetKind(exemptKind); !ok {
		entity.RegisterKind(&entity.ObjectKind{
			Key:             exemptKind,
			Parent:          []int8{consts.ResourceTypeDbName},
			Actions:         []entity.Action{"read"},
			DefaultEffect:   entity.DefaultDefer,
			Matcher:         entity.MatchGlob,
			AllowListExempt: true,
		})
	}
	scope := tableObj("users").Scope
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: []entity.Policy{{
			Id: 1, Scope: scope, Kind: exemptKind, Pattern: "orders",
			Subjects: subjects, Actions: []entity.Action{"read"}, Effect: entity.EffectAllow,
		}}},
	}
	obj := entity.Object{Scope: scope, Kind: exemptKind, Name: "users", Action: "read"}
	res, err := app.Explain(loginCtx(1), 7, obj)
	require.NoError(t, err)
	require.False(t, res.AllowList, "豁免种类不得把作用域切成白名单")
	require.NotEqual(t, entity.ReasonDefaultDeny, res.Verdict.Reason)
	require.Equal(t, res.Verdict, app.Decide(loginCtx(7), obj))

	// 命中模式的对象仍按 allow 放行
	hit, err := app.Explain(loginCtx(1), 7, entity.Object{Scope: scope, Kind: exemptKind, Name: "orders", Action: "read"})
	require.NoError(t, err)
	require.True(t, hit.Verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyAllow, hit.Verdict.Reason)
}

// TestSystemTaskDecisionAndExplainUseAllSubject 无登录账号（系统任务 / 定时任务 / 执行任务）
// 以全员主体参与策略裁决：SubjectAll 的 deny 在无人值守路径同样生效（否则迁移来的机器命令
// 黑名单会被静默跳过），账号/团队/角色主体规则不命中；Explain 与 Decide 结论完全一致。
func TestSystemTaskDecisionAndExplainUseAllSubject(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	obj := tableObj("users")

	// SubjectAll deny：无账号 Decide 必须拒绝（策略层短路，不再回落资源树）
	denyUsers := tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectAll}})
	denyUsers.Pattern = "users"
	app := &accessAppImpl{
		scopeChecker: checker,
		policySource: &fakePolicySource{policies: []entity.Policy{denyUsers}},
	}
	verdict := app.Decide(context.Background(), obj)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason)
	require.False(t, verdict.Allowed)
	require.Equal(t, 0, checker.calledByCode, "策略已拒绝时不得回落资源树")
	// 批量判定走同一主体构造：无账号同样命中 SubjectAll deny
	verdicts := app.DecideAll(context.Background(), []entity.Object{obj, tableObj("orders")})
	require.Len(t, verdicts, 2)
	require.Equal(t, verdict, verdicts[0])
	require.Equal(t, entity.ReasonScopeAllow, verdicts[1].Reason, "无关对象的策略不命中时应回落资源树")

	res, err := app.Explain(loginCtx(1), 0, obj)
	require.NoError(t, err)
	require.Equal(t, verdict, res.Verdict, "Explain 与 Decide 必须同源")
	require.Equal(t, []entity.Subject{{Type: entity.SubjectAll}}, res.Subjects)
	require.Len(t, res.Hits, 1)
	require.True(t, res.Hits[0].Matched)
	require.True(t, res.Hits[0].Decisive)

	// 账号/团队主体规则对无账号系统任务不命中，回落资源树（放行）
	accountPolicy := tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectAccount, Id: 7}, {Type: entity.SubjectTeam, Id: 9}})
	app = &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: []entity.Policy{accountPolicy}},
	}
	verdict = app.Decide(context.Background(), obj)
	require.True(t, verdict.Allowed, "账号/团队规则不命中无账号系统任务，应由资源树放行")
	require.Equal(t, entity.ReasonScopeAllow, verdict.Reason)

	res, err = app.Explain(loginCtx(1), 0, obj)
	require.NoError(t, err)
	require.Equal(t, verdict, res.Verdict)
	require.Equal(t, []entity.Subject{{Type: entity.SubjectAll}}, res.Subjects)
	require.Len(t, res.Hits, 1)
	require.False(t, res.Hits[0].Matched)
	require.Equal(t, "subject does not match", res.Hits[0].Why)

	// 读不到策略必须 fail-closed，不得把读库失败当成「系统任务无策略」放行
	app = &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{err: errors.New("db down")},
	}
	verdict = app.Decide(context.Background(), obj)
	require.Equal(t, entity.ReasonIndeterminate, verdict.Reason)
	require.False(t, verdict.Allowed)

	// 机器命令后台任务同形：无登录账号 + SubjectAll deny + exec 动作必须命中
	const commandKind = "test.system-command"
	entity.EnsureKind(&entity.ObjectKind{
		Key:           commandKind,
		Parent:        []int8{consts.ResourceTypeMachine},
		Actions:       []entity.Action{entity.ActionExec},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchRegex,
	})
	commandScope := entity.Scope{Type: consts.ResourceTypeMachine, Ref: "m1-code"}
	commandApp := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: []entity.Policy{{
			Id:       1,
			Scope:    commandScope,
			Kind:     commandKind,
			Matcher:  entity.MatchRegex,
			Pattern:  `^rm\s`,
			Subjects: []entity.Subject{{Type: entity.SubjectAll}},
			Actions:  []entity.Action{entity.ActionExec},
			Effect:   entity.EffectDeny,
		}}},
	}
	commandVerdict := commandApp.Decide(context.Background(), entity.Object{
		Scope: commandScope, Kind: commandKind, Name: "rm -rf /", Action: entity.ActionExec,
	})
	require.Equal(t, entity.ReasonPolicyDeny, commandVerdict.Reason)
}

type countingRoleResolver struct {
	roleIds []uint64
	err     error
	calls   int
}

func (r *countingRoleResolver) GetAccountRoleIds(context.Context, uint64) ([]uint64, error) {
	r.calls++
	return r.roleIds, r.err
}
