package application

import (
	"context"
	"errors"
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"testing"

	"github.com/stretchr/testify/require"
)

// batchObj 库下的表对象：Ref 是库编码，Paths 是库自身的标签路径。
// 数据面就是这么构造的——它只拿得到库编码与库的挂载路径，拿不到「库下这张表」的独立路径。
const policyTestPath = "default/tag/2|inst/22|db/"

func batchObj(name string, paths ...string) entity.Object {
	return entity.Object{
		Scope:  entity.Scope{Type: consts.ResourceTypeDbName, Ref: "dbCode", Paths: paths},
		Kind:   policyTestKind,
		Name:   name,
		Action: "read",
	}
}

func allAllowed(verdicts []entity.Verdict) bool {
	for _, verdict := range verdicts {
		if !verdict.Allowed {
			return false
		}
	}
	return true
}

// TestDecideAllReusesPolicyLookupPerScope 一批对象共享作用域时只查一次策略：
// 一条语句 20 张表、一个库上千张表，逐个查库会把往返次数放大一个量级。
func TestDecideAllReusesPolicyLookupPerScope(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	source := &fakePolicySource{policies: []entity.Policy{
		tablePolicy(entity.EffectDeny, []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}),
	}}
	app := &accessAppImpl{scopeChecker: checker, policySource: source}

	verdicts := app.DecideAll(loginCtx(7), []entity.Object{
		batchObj("t1", policyTestPath), batchObj("t2", policyTestPath), batchObj("t3", policyTestPath),
	})
	require.False(t, allAllowed(verdicts))
	require.Equal(t, 1, source.calls, "同一（作用域+种类）的批量判定只允许查一次策略")
	require.Equal(t, 0, checker.calledByCode, "策略已拒绝时不得再回落资源树")
}

// TestDecideAllFallbackMemoizedOnce 没有策略命中时，整批对象共用同一次资源树回退结论。
func TestDecideAllFallbackMemoizedOnce(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	source := &fakePolicySource{}
	app := &accessAppImpl{scopeChecker: checker, policySource: source}

	verdicts := app.DecideAll(loginCtx(7), []entity.Object{
		batchObj("t1", policyTestPath), batchObj("t2", policyTestPath), batchObj("t3", policyTestPath),
	})
	require.True(t, allAllowed(verdicts))
	require.Equal(t, 1, source.calls)
	require.Equal(t, 1, checker.calledPaths, "同作用域的批量回退只允许判一次，否则上千张表就是上千次标签树判定")
}

// TestDecideAllKeepsPerObjectVerdict 批量判定不得改变单个对象的裁决：
// 批量返回逐对象的结论（列表过滤按它裁剪），拒绝原因仍指向命中策略/资源树。
func TestDecideAllKeepsPerObjectVerdict(t *testing.T) {
	ensurePolicyTestKind()
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{err: errors.New("资源树拒绝")},
		policySource: &fakePolicySource{policies: []entity.Policy{
			{
				Id:       9,
				Scope:    entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/"},
				Kind:     policyTestKind,
				Pattern:  "finance_*",
				Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
				Effect:   entity.EffectDeny,
			},
		}},
	}

	verdicts := app.DecideAll(loginCtx(7), []entity.Object{
		batchObj("users", policyTestPath),
		batchObj("finance_ledger", policyTestPath),
	})
	require.Len(t, verdicts, 2)
	require.False(t, verdicts[0].Allowed)
	require.Equal(t, entity.ReasonScopeDeny, verdicts[0].Reason, "未命中策略的对象继续走资源树回退")
	require.False(t, verdicts[1].Allowed)
	require.Equal(t, entity.ReasonPolicyDeny, verdicts[1].Reason)
	require.Equal(t, uint64(9), verdicts[1].PolicyId)
}

// TestPolicyScopeCoversObjectPath 策略挂在父路径（标签/实例）上时必须覆盖子资源：
// 子资源只带库编码，路径在 Paths 里，只看 Ref 会让这类策略对表/列永远不生效。
func TestPolicyScopeCoversObjectPath(t *testing.T) {
	ensurePolicyTestKind()
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: []entity.Policy{
			{
				Id:       3,
				Scope:    entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/"},
				Kind:     policyTestKind,
				Pattern:  "secret_*",
				Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
				Effect:   entity.EffectDeny,
			},
		}},
	}

	verdict := app.Decide(loginCtx(7), batchObj("secret_orders", policyTestPath))
	require.False(t, verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason)

	// 路径不在策略子树内的库不受影响
	verdict = app.Decide(loginCtx(7), batchObj("secret_orders", "other/2|inst2/22|dbCode/"))
	require.True(t, verdict.Allowed)
}

// TestDecideAllFailsClosedOnPolicyError 策略来源不可用时整批拒绝，不能当成「没有策略」。
func TestDecideAllFailsClosedOnPolicyError(t *testing.T) {
	ensurePolicyTestKind()
	checker := &fakeScopeChecker{}
	source := &fakePolicySource{err: errors.New("db down")}
	app := &accessAppImpl{scopeChecker: checker, policySource: source}

	verdicts := app.DecideAll(loginCtx(7), []entity.Object{batchObj("t1", policyTestPath), batchObj("t2", policyTestPath)})
	require.False(t, allAllowed(verdicts))
	require.Error(t, VerdictError(context.Background(), verdicts[0]))
	require.Equal(t, 1, source.calls)
	require.Equal(t, 0, checker.calledPaths, "策略不可判定时不得回落资源树把它当放行")
}

// TestHasObjectPoliciesScopesToDb 存在性检查必须按作用域过滤：
// 库里配了表策略、另一个库不能因此被当成「受保护」（会让不可解析语句/视图被误拦或误放）。
func TestHasObjectPoliciesScopesToDb(t *testing.T) {
	ensurePolicyTestKind()
	source := &fakePolicySource{policies: []entity.Policy{{
		Id:       5,
		Scope:    entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"},
		Kind:     policyTestKind,
		Pattern:  "*",
		Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
		Effect:   entity.EffectDeny,
	}}}

	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: source}
	covered, err := app.HasObjectPolicies(context.Background(), entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, policyTestKind)
	require.NoError(t, err)
	require.True(t, covered)

	covered, err = app.HasObjectPolicies(context.Background(), entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db2"}, policyTestKind)
	require.NoError(t, err)
	require.False(t, covered, "策略编码前缀不得让另一个库被当成受保护")

	// 路径型作用域：对象带挂载路径时按子树覆盖
	source.policies = []entity.Policy{{
		Id:       6,
		Scope:    entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/"},
		Kind:     policyTestKind,
		Pattern:  "*",
		Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
		Effect:   entity.EffectDeny,
	}}
	covered, err = app.HasObjectPolicies(context.Background(), entity.Scope{
		Type: consts.ResourceTypeDbName, Ref: "db1", Paths: []string{policyTestPath},
	}, policyTestKind)
	require.NoError(t, err)
	require.True(t, covered)

	// 策略来源不可用：存在性判不出来必须报错（调用方按失败处理，不得当「没保护」）
	source.err = errors.New("db down")
	_, err = app.HasObjectPolicies(context.Background(), entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, policyTestKind)
	require.Error(t, err)

	// 未注入来源（纯资源树形态）视为没有对象级策略
	app = &accessAppImpl{scopeChecker: &fakeScopeChecker{}}
	covered, err = app.HasObjectPolicies(context.Background(), entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, policyTestKind)
	require.NoError(t, err)
	require.False(t, covered)
}
