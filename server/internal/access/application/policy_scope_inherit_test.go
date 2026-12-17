package application

// 作用域继承：策略挂在父节点（实例节点 / 根路径）上时，必须覆盖其下所有子资源节点
// （库 → 表 → 列）的对象级判定。这条语义横跨三段，任何一段断开都会让父节点规则
// 静默失效：
//  1. CoveringRefs 预筛：对象全部祖先路径（带与不带尾斜杠）进入 SQL scope_ref IN (...)；
//  2. scopeCovers：策略引用按段边界前缀覆盖对象挂载路径（Paths），而不只是编码精确相等；
//  3. 组内多行：一条规则勾选多个节点拆成多行（同组），任一行命中即生效。
//
// 用例全部走真仓储 + 真 PolicySource（含预筛与缓存），不是替身自证：
// 预筛 SQL 的漏行问题只有真仓储能测出来。

import (
	"context"
	"strings"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// inheritApp 装配「真仓储 + 真策略来源」的判定门面，与被测生产链路一致。
func inheritApp(t *testing.T) (*accessAppImpl, *policyAppImpl) {
	t.Helper()
	policyApp := setupRuleApp(t)
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &policySourceImpl{policyRepo: policyApp.policyRepo},
	}
	return app, policyApp
}

// dbTableRule 挂在给定资源节点、作用于库下对象的规则（配置面表单的真实字段组合）。
func dbTableRule(effect entity.Effect, kind, pattern string, scopeRefs ...string) *entity.PolicyRule {
	return &entity.PolicyRule{
		ScopeType:   consts.ResourceTypeDbName,
		ScopeRefs:   scopeRefs,
		ObjectKind:  kind,
		Patterns:    []entity.PatternFields{{entity.PatternValueKey: pattern}},
		Matcher:     entity.MatchGlob,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionAccess},
		Effect:      effect,
	}
}

// dbScope 库对象的真实作用域形态：Ref 是库编码（按库配置的规则精确命中），
// Paths 是库在标签树上的挂载路径（挂在父节点上的规则靠它覆盖到子资源）。
func dbScope(code string, path ...string) entity.Scope {
	return entity.Scope{Type: int8(consts.ResourceTypeDbName), Ref: code, Paths: path}
}

func dbTable(scope entity.Scope, name string) entity.Object {
	return entity.Object{Scope: scope, Kind: "db.table", Name: name, Action: entity.ActionAccess}
}

// TestParentNodePolicyCoversChildDbTables 核心语义：策略挂在实例节点（库的父节点），
// 库下所有表的判定都必须命中；兄弟实例下的库不受影响（不得越界）。
func TestParentNodePolicyCoversChildDbTables(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectDeny, "db.table", "*", "default/2|inst1/")))

	child := dbScope("db1code", "default/2|inst1/22|db1code/")
	verdict := app.Decide(loginCtx(7), dbTable(child, "users"))
	require.False(t, verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason, "挂在实例节点的 deny 必须覆盖到库下的表")

	// 同一库的另一张表同样命中：父节点规则对子节点全体生效，不是只对"第一张表"
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(child, "orders")).Reason)

	// 兄弟实例下的库不在覆盖范围：策略不命中，回落资源树（fakeScopeChecker 放行）
	sibling := dbScope("db2code", "default/2|inst2/22|db2code/")
	require.NoError(t, app.Check(loginCtx(7), dbTable(sibling, "users")), "父节点规则不得越界到兄弟实例")
}

// TestRootPathPolicyCoversAllDescendants 多层级：挂在根路径的规则必须沿路径前缀
// 覆盖任意深度的后代（根 → 实例 → 库），不能只覆盖直接子节点。
func TestRootPathPolicyCoversAllDescendants(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectDeny, "db.table", "secret_*", "default/")))

	deep := dbScope("db1code", "default/2|inst1/22|db1code/")
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(deep, "secret_orders")).Reason,
		"根路径规则必须穿透所有层级覆盖到库下的表")
	// 同库内不命中 pattern 的表不受影响：覆盖是作用域语义，不是"整个库一刀切"
	require.NotEqual(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(deep, "users")).Reason)
}

// TestGroupedScopesAnyRowHits 一条规则勾选多个节点时存储层拆成多行（同组），
// 判定侧任一行覆盖对象就必须生效：勾了父节点与无关库，父节点行要单独管用。
func TestGroupedScopesAnyRowHits(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectDeny, "db.table", "*",
		"default/2|inst1/", "default/2|inst9/22|other/")))

	records := dumpGroup(t, policyApp)
	require.Len(t, records, 2, "两个勾选节点应展开成两行")
	require.Equal(t, records[0].ScopeGroup, records[1].ScopeGroup, "同一次勾选必须共享分组")

	// 对象只被两行中的父节点行覆盖，仍必须命中
	child := dbScope("db1code", "default/2|inst1/22|db1code/")
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(child, "users")).Reason,
		"组内任一行覆盖对象即生效")
}

// TestExactCodeScopeDoesNotLeakToSiblings 编码型作用域是精确相等：给 db1 配的规则
// 不得因为编码前缀相同就漏到 db12（那是一条"换个库就放大权限"的通道）。
func TestExactCodeScopeDoesNotLeakToSiblings(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectDeny, "db.table", "*", "db1")))

	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(dbScope("db1"), "users")).Reason)
	require.NotEqual(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(dbScope("db12"), "users")).Reason,
		"编码型不得按前缀放大")
}

// TestChildScopeOverridesParentScope 更具体者优先：库级规则压过实例级规则，
// 且库级 allow 只放行自己 pattern 命中的对象，父节点 deny 对其它对象继续生效。
func TestChildScopeOverridesParentScope(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectDeny, "db.table", "*", "default/2|inst1/")))
	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectAllow, "db.table", "users", "default/2|inst1/22|db1code/")))

	child := dbScope("db1code", "default/2|inst1/22|db1code/")
	verdict := app.Decide(loginCtx(7), dbTable(child, "users"))
	require.True(t, verdict.Allowed, "库级 allow 的具体度高于实例级 deny")
	require.Equal(t, entity.ReasonPolicyAllow, verdict.Reason)

	// 库内其它表仍被实例级 deny 覆盖（allow 不是整库白名单开关，是具体对象的放行）
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), dbTable(child, "orders")).Reason)
}

// TestCoveringRefsEnumeratesAllAncestors 预筛完整性：对象路径的每个段边界前缀
// （带与不带尾斜杠）都必须出现在 CoveringRefs 里，缺一个就是一条父节点规则被漏成 defer。
func TestCoveringRefsEnumeratesAllAncestors(t *testing.T) {
	scope := dbScope("db1code", "default/2|inst1/22|db1code/")
	refs := scope.CoveringRefs()
	set := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		set[ref] = struct{}{}
	}
	for _, want := range []string{
		"db1code",
		"default/", "default",
		"default/2|inst1/", "default/2|inst1",
		"default/2|inst1/22|db1code/", "default/2|inst1/22|db1code",
	} {
		require.Contains(t, set, want, "预筛缺少祖先引用 %q，父节点规则会被漏判", want)
	}
}

// 其余模块的子资源形态（作用域类型不同）也必须继承：引擎不按模块特例处理覆盖关系，
// 但每个模块的 Scope 构造形态不同（mongo 是实例编码+实例路径，machine 是机器编码+凭证路径），
// 所以逐形态锁住。mongo/es 环境不可连、无法端到端验，至少引擎层对这种形态不能断链。
func scopeRule(scopeType int8, kind, pattern string, effect entity.Effect, scopeRefs ...string) *entity.PolicyRule {
	return &entity.PolicyRule{
		ScopeType:   scopeType,
		ScopeRefs:   scopeRefs,
		ObjectKind:  kind,
		Patterns:    []entity.PatternFields{{entity.PatternValueKey: pattern}},
		Matcher:     entity.MatchGlob,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionAccess},
		Effect:      effect,
	}
}

// TestParentNodeCoversMongoCollectionScope mongo 集合策略的作用域形态是「实例编码 +
// 实例标签路径」（见 mongo/application.collectionScope）：挂在目录节点的规则必须
// 覆盖到该实例下的集合，且不泄漏到兄弟实例。
func TestParentNodeCoversMongoCollectionScope(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()
	const kind = "mf.mongo.collection"
	entity.EnsureKind(&entity.ObjectKind{
		Key: kind, Parent: []int8{consts.ResourceTypeMongo}, Actions: []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob, Normalize: strings.ToLower, NormalizeKey: "lower", QualifierSep: ".",
	})

	require.NoError(t, policyApp.SaveRule(ctx, scopeRule(consts.ResourceTypeMongo, kind, "app.*", entity.EffectDeny, "default/")))

	collection := entity.Object{
		Scope: entity.Scope{Type: consts.ResourceTypeMongo, Ref: "mongoCode", Paths: []string{"default/4|mongoCode/"}},
		Kind:  kind, Name: "app.users", Action: entity.ActionAccess,
	}
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), collection).Reason, "目录节点的集合规则必须覆盖到该实例下的集合")

	// 同实例但模式不命中的集合不受影响（只归因于模式）
	otherPattern := collection
	otherPattern.Name = "report.users"
	require.NotEqual(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), otherPattern).Reason, "app.* 不得命中 report.users")

	// 目录规则就是「盖到全部实例」：兄弟实例同样命中（这是父节点语义，不是泄漏）
	sibling := collection
	sibling.Scope = entity.Scope{Type: consts.ResourceTypeMongo, Ref: "otherCode", Paths: []string{"default/4|otherCode/"}}
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), sibling).Reason, "目录规则应覆盖其下全部实例")
}

// TestMongoInstanceNodeDoesNotLeakToSibling 规则只挂某个 mongo 实例节点时，
// 只影响该实例下的集合，不得外溢到同目录下的其它实例。
func TestMongoInstanceNodeDoesNotLeakToSibling(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()
	const kind = "mf.mongo.collection"
	entity.EnsureKind(&entity.ObjectKind{
		Key: kind, Parent: []int8{consts.ResourceTypeMongo}, Actions: []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob, Normalize: strings.ToLower, NormalizeKey: "lower", QualifierSep: ".",
	})

	require.NoError(t, policyApp.SaveRule(ctx, scopeRule(consts.ResourceTypeMongo, kind, "app.*", entity.EffectDeny, "default/4|mongoCode/")))

	own := entity.Object{
		Scope: entity.Scope{Type: consts.ResourceTypeMongo, Ref: "mongoCode", Paths: []string{"default/4|mongoCode/"}},
		Kind:  kind, Name: "app.users", Action: entity.ActionAccess,
	}
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), own).Reason, "实例节点的规则必须覆盖该实例下的集合")

	sibling := own
	sibling.Scope = entity.Scope{Type: consts.ResourceTypeMongo, Ref: "otherCode", Paths: []string{"default/4|otherCode/"}}
	require.NotEqual(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), sibling).Reason, "实例级规则不得泄到兄弟实例")
}

// TestParentNodeCoversMachineCredentialScope machine 命令策略的作用域形态是「机器编码 +
// 所用凭证的挂载路径」（见 machine/application 的 machineCmdScope）：挂目录节点的规则
// 要覆盖到该机器下所有凭证，不反向覆盖其它机器（与真机探针 mf_policy_scope_cover 同口径）。
func TestParentNodeCoversMachineCredentialScope(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()
	const kind = "mf.machine.command"
	entity.EnsureKind(&entity.ObjectKind{
		Key: kind, Parent: []int8{consts.ResourceTypeMachine}, Actions: []entity.Action{entity.ActionExec},
		DefaultEffect: entity.DefaultDefer, Matcher: entity.MatchGlob, Normalize: strings.ToLower, NormalizeKey: "lower",
	})

	require.NoError(t, policyApp.SaveRule(ctx, &entity.PolicyRule{
		ScopeType: consts.ResourceTypeMachine, ScopeRefs: []string{"default/"}, ObjectKind: kind, Patterns: []entity.PatternFields{{entity.PatternValueKey: "rm*"}},
		Matcher: entity.MatchGlob, SubjectType: string(entity.SubjectAll), Actions: []entity.Action{entity.ActionExec}, Effect: entity.EffectDeny,
	}))

	aliyunCert := entity.Object{
		Scope: entity.Scope{Type: consts.ResourceTypeMachine, Ref: "instCode", Paths: []string{"default/1|instCode/5|certCode/"}},
		Kind:  kind, Name: "rm -rf /data", Action: entity.ActionExec,
	}
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), aliyunCert).Reason, "目录节点的命令规则必须覆盖到机器下的凭证对象")

	// 机器节点路径本身作为对象作用域时同样命中（父节点规则管到机器粒度）
	machineSelf := aliyunCert
	machineSelf.Scope = entity.Scope{Type: consts.ResourceTypeMachine, Ref: "instCode", Paths: []string{"default/1|instCode/"}}
	require.Equal(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), machineSelf).Reason)

	// 不匹配模式的命令放行（只看作用域覆盖，不看效果默认）
	safe := aliyunCert
	safe.Name = "ls -l"
	require.NotEqual(t, entity.ReasonPolicyDeny, app.Decide(loginCtx(7), safe).Reason)
}
