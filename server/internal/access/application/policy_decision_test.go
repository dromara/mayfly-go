package application

import (
	"context"
	"errors"
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const policyTestKind = "test.table"

func ensurePolicyTestKind() {
	if _, ok := entity.GetKind(policyTestKind); ok {
		return
	}
	entity.RegisterKind(&entity.ObjectKind{
		Key:           policyTestKind,
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []entity.Action{"read"},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchGlob,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
		// 测试种类同样有「父对象.名」的分层名（t_*.phone / t1.secret），必须声明分隔符，
		// 否则集合/名字级判定会把限定模式当成整体名（与真实 db.column 的声明同构）。
		QualifierSep: ".",
	})
}

type fakePolicySource struct {
	policies  []entity.Policy
	err       error
	calls     int
	kindCalls int
	// preselect 为 true 时模拟真实来源的「按作用域引用预筛」：只返回可能覆盖对象作用域的策略。
	// 默认为 false（返回全量），以保留既有用例的语义。
	preselect bool
}

func (f *fakePolicySource) ListByObject(_ context.Context, obj entity.Object) ([]entity.Policy, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if !f.preselect {
		return f.policies, nil
	}
	covering := make(map[string]struct{})
	for _, ref := range obj.Scope.CoveringRefs() {
		covering[ref] = struct{}{}
	}
	res := make([]entity.Policy, 0, len(f.policies))
	for _, policy := range f.policies {
		if _, ok := covering[policy.Scope.Ref]; ok {
			res = append(res, policy)
		}
	}
	return res, nil
}

// ListByKind 诊断面用的全量候选（不预筛）。
func (f *fakePolicySource) ListByKind(_ context.Context, _ int8, _ string) ([]entity.Policy, error) {
	f.kindCalls++
	return f.policies, f.err
}

type fakeSubjectResolver struct {
	teamIds []uint64
	err     error
	calls   int
}

func (f *fakeSubjectResolver) GetTeamIdsByAccountId(_ context.Context, _ uint64) ([]uint64, error) {
	f.calls++
	return f.teamIds, f.err
}

// tableObj 构造一个库下某张表的对象级判定
func tableObj(name string) entity.Object {
	return entity.Object{
		Scope:  entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"},
		Kind:   policyTestKind,
		Name:   name,
		Action: "read",
	}
}

func tablePolicy(effect entity.Effect, subjects []entity.Subject) entity.Policy {
	return entity.Policy{
		Id:       1,
		Scope:    entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"},
		Kind:     policyTestKind,
		Pattern:  "*",
		Subjects: subjects,
		Effect:   effect,
	}
}

// TestDataPlaneSetChecksApplySubjectAllForSystemTask 无登录账号（系统任务）与 Decide 同口径：
// 数据面集合判定以全员主体（SubjectAll）参与，SubjectAll 策略对系统任务同样生效，
// 账号/团队/角色主体策略不命中。
func TestDataPlaneSetChecksApplySubjectAllForSystemTask(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	allSubjects := []entity.Subject{{Type: entity.SubjectAll}}
	policies := []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob, Pattern: "*", Subjects: allSubjects, Effect: entity.EffectDeny},
		{Id: 2, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob, Pattern: "*", Subjects: allSubjects, Effect: entity.EffectAllow, Filter: "tenant_id = 2"},
		{Id: 3, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob, Pattern: "*", Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}, Effect: entity.EffectDeny},
	}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}
	sysCtx := context.Background()
	obj := entity.Object{Scope: scope, Kind: policyTestKind, Name: "secret", Action: "read"}
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(sysCtx, obj).Reason, "系统任务应命中 SubjectAll 拒绝策略")

	denied, err := app.DeniedNames(sysCtx, scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.Contains(t, denied, "secret", "系统任务的名字集合判定应与 Decide 一致命中 SubjectAll 拒绝策略")
	filters, err := app.RowFilters(sysCtx, scope, policyTestKind, "read", []string{"t1"})
	require.NoError(t, err)
	require.Equal(t, []string{"tenant_id = 2"}, filters["t1"])
	has, err := app.HasPatternRules(sysCtx, scope, policyTestKind, "read", []string{"t1"})
	require.NoError(t, err)
	require.True(t, has)

	// 仅账号主体的拒绝策略不命中系统任务
	onlyAccount := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies[2:3]}}
	require.True(t, onlyAccount.Decide(sysCtx, obj).Allowed)
	denied, err = onlyAccount.DeniedNames(sysCtx, scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.NotContains(t, denied, "secret")
}

// TestParentIndependentPatternMatchesQualifiedObject 父无关模式（如裸列名 phone）
// 必须对限定对象名（t_order.phone）生效，且单对象 Decide 与 DeniedNames 结论一致。
func TestParentIndependentPatternMatchesQualifiedObject(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	policies := []entity.Policy{{
		Id: 1, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob,
		Pattern: "secret", Subjects: subjects, Effect: entity.EffectDeny,
	}}
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: policies},
	}
	obj := entity.Object{Scope: scope, Kind: policyTestKind, Name: "t1.secret", Action: "read"}
	verdict := app.Decide(loginCtx(7), obj)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason, "unqualified deny must match qualified object tail")

	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.Contains(t, denied, "secret")

	// 有明确限定符的规则不得跨表命中
	qualified := entity.Policy{
		Id: 2, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob,
		Pattern: "t2.secret", Subjects: subjects, Effect: entity.EffectDeny,
	}
	app.policySource = &fakePolicySource{policies: []entity.Policy{qualified}}
	require.NotEqual(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), obj).Reason, "qualified rule must not match another table")
}

func TestPolicyDenyBlocksBeforeScope(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	app := &accessAppImpl{
		scopeChecker: checker,
		policySource: &fakePolicySource{policies: []entity.Policy{
			tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}),
		}},
	}

	err := app.Check(loginCtx(7), tableObj("users"))
	require.Error(t, err)
	require.Equal(t, 0, checker.calledByCode, "策略已给出拒绝时必须短路，不再回落到资源树")
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), tableObj("users")).Reason)
}

func TestPolicyAllowShortCircuitsScope(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	app := &accessAppImpl{
		scopeChecker: checker,
		policySource: &fakePolicySource{policies: []entity.Policy{
			tablePolicy(entity.EffectAllow, []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}),
		}},
	}

	require.NoError(t, app.Check(loginCtx(7), tableObj("users")))
	require.Equal(t, 0, checker.calledByCode, "策略已放行时不得再回落到资源树，否则同一判定存在两个真源")
}

func TestPolicySourceErrorFailsClosed(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	app := &accessAppImpl{
		scopeChecker: checker,
		policySource: &fakePolicySource{err: errors.New("db down")},
	}

	verdict := app.Decide(loginCtx(7), tableObj("users"))
	require.False(t, verdict.Allowed, "读不到策略必须拒绝：把读库失败当无策略等于一次抖动全面放开")
	require.Equal(t, entity.ReasonIndeterminate, verdict.Reason)
	require.Equal(t, 0, checker.calledByCode)
}

// TestTeamSubjectComesFromResolver 团队主体必须参与命中：
// 资源树用团队授权，对象级策略若只认账号，就会重演「主体割裂」。
func TestTeamSubjectComesFromResolver(t *testing.T) {
	ensurePolicyTestKind()
	resolver := &fakeSubjectResolver{teamIds: []uint64{9}}
	checker := &fakeScopeChecker{}
	app := &accessAppImpl{
		scopeChecker:    checker,
		subjectResolver: resolver,
		policySource: &fakePolicySource{policies: []entity.Policy{
			tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}),
		}},
	}

	require.Error(t, app.Check(loginCtx(7), tableObj("users")))
	require.Equal(t, 1, resolver.calls)

	// 团队不匹配时策略不命中，回落到资源树
	resolver.teamIds = []uint64{99}
	require.NoError(t, app.Check(loginCtx(7), tableObj("users")))
	require.Equal(t, 1, checker.calledByCode)
}

// TestTeamNotResolvedForResourceBody 资源本体判定（Kind 为空）不得解析团队：
// 它是绝大多数调用，不该为一条用不到的团队名单多付一次查询。
func TestTeamNotResolvedForResourceBody(t *testing.T) {
	checker := &fakeScopeChecker{}
	resolver := &fakeSubjectResolver{teamIds: []uint64{9}}
	source := &fakePolicySource{}
	app := &accessAppImpl{scopeChecker: checker, subjectResolver: resolver, policySource: source}

	require.NoError(t, app.CheckByCode(loginCtx(7), consts.ResourceTypeDbInstance, "instCode"))
	require.Equal(t, 0, resolver.calls)
	require.Equal(t, 0, source.calls, "资源本体不参与对象级策略")
	require.Equal(t, 1, checker.calledByCode)
}

// TestSubjectResolverErrorFailsClosed 候选策略里出现团队主体、又拿不到团队名单时，
// 不得把策略当成不命中：判不出来就可能漏掉一条 deny，一律拒绝。
func TestSubjectResolverErrorFailsClosed(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	app := &accessAppImpl{
		scopeChecker:    checker,
		subjectResolver: &fakeSubjectResolver{err: errors.New("team query failed")},
		policySource: &fakePolicySource{policies: []entity.Policy{
			tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}),
		}},
	}

	require.Error(t, app.Check(loginCtx(7), tableObj("users")))
	require.Equal(t, 0, checker.calledByCode, "拿不到团队名单就可能漏掉 deny，不能当没有")
}

// TestSubjectResolverSkippedWithoutTeamPolicy 策略主体只有账号时不得查团队：
// 数据面每条语句都过一次判定，为一条不存在的团队规则多付一次查询不划算。
func TestSubjectResolverSkippedWithoutTeamPolicy(t *testing.T) {
	ensurePolicyTestKind()
	resolver := &fakeSubjectResolver{err: errors.New("team query failed")}
	app := &accessAppImpl{
		scopeChecker:    &fakeScopeChecker{},
		subjectResolver: resolver,
		policySource: &fakePolicySource{policies: []entity.Policy{
			tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}),
		}},
	}

	// 团队查询会报错，但它不会被调用：账号主体策略已经足够给出拒绝
	require.Error(t, app.Check(loginCtx(7), tableObj("users")))
	require.Equal(t, 0, resolver.calls)
}

type fakeRoleResolver struct{ roleIds []uint64 }

func (f *fakeRoleResolver) GetAccountRoleIds(context.Context, uint64) ([]uint64, error) {
	return f.roleIds, nil
}

// TestHasPatternRulesMatchesQualifier 产物出口只需要回答「这些表上有没有受保护的列」：
// 通配模式枚举不出列名，但限定符能否命中表必须判准（含表无关模式与 allow-list 作用域）。
func TestHasPatternRulesMatchesQualifier(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}
	policy := entity.Policy{
		Id: 1, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob,
		Pattern:  "t_*.phone",
		Subjects: []entity.Subject{{Type: entity.SubjectAll}},
		Effect:   entity.EffectDeny,
	}
	source := &fakePolicySource{policies: []entity.Policy{policy}}
	app := &accessAppImpl{policySource: source, roleResolver: &fakeRoleResolver{}}

	ok, err := app.HasPatternRules(loginCtx(7), scope, policyTestKind, "read", []string{"T_AI_SKILL"})
	require.NoError(t, err)
	require.True(t, ok, "限定符 t_* 必须命中大小写不同的表名")

	ok, err = app.HasPatternRules(loginCtx(7), scope, policyTestKind, "read", []string{"users"})
	require.NoError(t, err)
	require.False(t, ok)

	// 表无关模式：任何表都可能有受保护列
	source.policies = []entity.Policy{{Id: 2, Scope: scope, Kind: policyTestKind, Pattern: "phone", Subjects: policy.Subjects, Effect: entity.EffectDeny}}
	ok, err = app.HasPatternRules(loginCtx(7), scope, policyTestKind, "read", []string{"whatever"})
	require.NoError(t, err)
	require.True(t, ok)

	// 白名单作用域：未显式允许的列都被拒，必然存在受保护列
	source.policies = []entity.Policy{{Id: 3, Scope: scope, Kind: policyTestKind, Pattern: "t_a.phone", Subjects: policy.Subjects, Effect: entity.EffectAllow}}
	ok, err = app.HasPatternRules(loginCtx(7), scope, policyTestKind, "read", []string{"t_b"})
	require.NoError(t, err)
	require.True(t, ok)

	// 作用域不覆盖：别的库的规则不算
	otherScope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "other-db"}
	ok, err = app.HasPatternRules(loginCtx(7), otherScope, policyTestKind, "read", []string{"t_b"})
	require.NoError(t, err)
	require.False(t, ok)
}

// TestDeniedNamesWithKnownTablesHonorsQualifiedAllow 表归属已知时必须按具体表判：
// 白名单作用域下，未限定名的探测会落到 default-deny，不能因此把某张表上已 allow 的列误判为拒绝。
func TestDeniedNamesWithKnownTablesHonorsQualifiedAllow(t *testing.T) {
	ensurePolicyTestKind()
	scope := tableObj("t1").Scope
	allow := entity.Policy{
		Id: 1, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchGlob,
		Pattern:  "t1.secret",
		Subjects: []entity.Subject{{Type: entity.SubjectAll}},
		Actions:  []entity.Action{"read"},
		Effect:   entity.EffectAllow,
	}
	app := &accessAppImpl{policySource: &fakePolicySource{policies: []entity.Policy{allow}}}

	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.Empty(t, denied, "t1.secret 已被 allow，不能因表无关探测的 default-deny 被误遮")

	// 表清单包含另一张没有 allow 的表：无法确定列来自哪张表，必须拒绝/遮盖
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1", "t2"}, []string{"secret"})
	require.NoError(t, err)
	require.Contains(t, denied, "secret")

	// 表无关的显式 deny 仍要生效
	globalDeny := allow
	globalDeny.Id = 2
	globalDeny.Pattern = "secret"
	globalDeny.Effect = entity.EffectDeny
	app = &accessAppImpl{policySource: &fakePolicySource{policies: []entity.Policy{globalDeny}}}
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.Contains(t, denied, "secret")
}

// TestRowFiltersHonorsPolicyMatcher 行级谓词匹配必须与 Decide 使用同一个匹配器：
// 策略可覆盖种类默认的 glob（如显式 exact），集合判定若仍按 glob 会多命中。
func TestRowFiltersHonorsPolicyMatcher(t *testing.T) {
	ensurePolicyTestKind()
	scope := tableObj("t_user").Scope
	policy := tablePolicy(entity.EffectAllow, []entity.Subject{{Type: entity.SubjectAll}})
	policy.Pattern = "t_*"
	policy.Matcher = entity.MatchExact
	policy.Filter = "tenant_id = 7"
	source := &fakePolicySource{policies: []entity.Policy{policy}}
	app := &accessAppImpl{policySource: source}

	filters, err := app.RowFilters(loginCtx(7), scope, policyTestKind, "read", []string{"t_user"})
	require.NoError(t, err)
	require.Empty(t, filters, "exact 匹配器下 t_* 不应命中 t_user")

	source.policies[0].Matcher = ""
	filters, err = app.RowFilters(loginCtx(7), scope, policyTestKind, "read", []string{"t_user"})
	require.NoError(t, err)
	require.Len(t, filters, 1, "未覆盖时沿用种类的 glob")
}

// TestRowFiltersCollectsOnlyMatchingAllowPolicies 行级谓词只收集 allow + 非空 Filter 的策略
func TestRowFiltersCollectsOnlyMatchingAllowPolicies(t *testing.T) {
	ensurePolicyTestKind()
	scope := tableObj("t_user").Scope
	allow := tablePolicy(entity.EffectAllow, []entity.Subject{{Type: entity.SubjectAll}})
	allow.Pattern = "t_user"
	allow.Filter = "tenant_id = 7"
	otherTable := tablePolicy(entity.EffectAllow, []entity.Subject{{Type: entity.SubjectAll}})
	otherTable.Id = 2
	otherTable.Pattern = "t_order"
	otherTable.Filter = "1 = 0"
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: []entity.Policy{allow, otherTable}},
	}
	filters, err := app.RowFilters(loginCtx(7), scope, policyTestKind, "read", []string{"T_USER"})
	require.NoError(t, err)
	require.Equal(t, []string{"tenant_id = 7"}, filters["T_USER"])
	require.NotContains(t, filters, "t_order")
}

// 同一规则配置多个模式时同一张表可能被多条模式行同时命中；谓词相同的只保留一份，
// 避免查询被注入重复的 AND 条件。
func TestRowFiltersDeduplicatesIdenticalFilters(t *testing.T) {
	ensurePolicyTestKind()
	scope := tableObj("t_user").Scope
	first := tablePolicy(entity.EffectAllow, []entity.Subject{{Type: entity.SubjectAll}})
	first.Pattern = "t_*"
	first.Filter = "tenant_id = 7"
	second := first
	second.Id = 2
	second.Pattern = "t_user"
	other := tablePolicy(entity.EffectAllow, []entity.Subject{{Type: entity.SubjectAll}})
	other.Id = 3
	other.Pattern = "t_user"
	other.Filter = "deleted = 0"
	app := &accessAppImpl{policySource: &fakePolicySource{policies: []entity.Policy{first, second, other}}}

	filters, err := app.RowFilters(loginCtx(7), scope, policyTestKind, "read", []string{"T_USER"})
	require.NoError(t, err)
	require.Equal(t, []string{"tenant_id = 7", "deleted = 0"}, filters["T_USER"])
}
