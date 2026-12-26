package application

import (
	"context"
	"errors"
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/model"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeScopeChecker 记录调用并返回预设结果，用于锁定「门面与既有判定完全等价」
type fakeScopeChecker struct {
	err error

	calledByCode   int
	calledBranch   int
	calledPaths    int
	lastType       int8
	lastCode       string
	lastAccountId  uint64
	lastPathsInput []string
}

func (f *fakeScopeChecker) CanAccess(_ context.Context, accountId uint64, tagPath ...string) error {
	f.calledPaths++
	f.lastAccountId = accountId
	f.lastPathsInput = tagPath
	return f.err
}

func (f *fakeScopeChecker) CanAccessByCode(_ context.Context, resourceType int8, resourceCode string) error {
	f.calledByCode++
	f.lastType = resourceType
	f.lastCode = resourceCode
	return f.err
}

func (f *fakeScopeChecker) CanAccessBranchByCode(_ context.Context, resourceType int8, resourceCode string) error {
	f.calledBranch++
	f.lastType = resourceType
	f.lastCode = resourceCode
	return f.err
}

func loginCtx(accountId uint64) context.Context {
	return contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accountId})
}

func newTestAccess(checker ScopeChecker) *accessAppImpl {
	return &accessAppImpl{scopeChecker: checker}
}

// TestCheckByCodeIsEquivalentToScopeChecker 等价性锁：门面不得改写 scope 侧的结论与错误，
// 否则既有 71 个调用点的错误码与 toast 文案都会变。
func TestCheckByCodeIsEquivalentToScopeChecker(t *testing.T) {
	sentinel := errors.New("您无权操作该资源")
	checker := &fakeScopeChecker{err: sentinel}
	access := newTestAccess(checker)

	// 拒绝时错误必须原样透传
	err := access.CheckByCode(loginCtx(7), 22, "dbCode")
	require.Same(t, sentinel, err)
	require.Equal(t, 1, checker.calledByCode)
	require.Equal(t, int8(22), checker.lastType)
	require.Equal(t, "dbCode", checker.lastCode)

	// 放行时返回 nil，且仍然经过 scope 判定（不得短路）
	checker.err = nil
	require.NoError(t, access.CheckByCode(loginCtx(7), 22, "dbCode"))
	require.Equal(t, 2, checker.calledByCode)
}

// TestCheckBranchByCodeUsesBranchSemantics 浏览型必须走互为前缀的判定，
// 不能复用严格祖先判定（否则只授权到库的账号展不开实例）。
func TestCheckBranchByCodeUsesBranchSemantics(t *testing.T) {
	checker := &fakeScopeChecker{}
	access := newTestAccess(checker)

	require.NoError(t, access.CheckBranchByCode(loginCtx(7), 2, "instCode"))
	require.Equal(t, 1, checker.calledBranch)
	require.Equal(t, 0, checker.calledByCode)
}

// TestCheckByPathsPassesAccountThrough 按路径判定必须使用调用方给出的账号，
// 而不是从 ctx 重新取（部分入口是后台任务，ctx 里没有登录账号）。
func TestCheckByPathsPassesAccountThrough(t *testing.T) {
	checker := &fakeScopeChecker{}
	access := newTestAccess(checker)

	require.NoError(t, access.CheckByPaths(context.Background(), 9, "tag1/", "tag2/"))
	require.Equal(t, 1, checker.calledPaths)
	require.Equal(t, uint64(9), checker.lastAccountId)
	require.Equal(t, []string{"tag1/", "tag2/"}, checker.lastPathsInput)
}

// TestCheckWithoutLoginAccountKeepsSystemTaskSemantics 无登录账号（系统内部任务）时
// 必须交回 scope 判定：既有语义是放行，门面不得把它改成拒绝。
func TestCheckWithoutLoginAccountKeepsSystemTaskSemantics(t *testing.T) {
	checker := &fakeScopeChecker{err: nil}
	access := newTestAccess(checker)

	require.NoError(t, access.CheckByCode(context.Background(), 22, "dbCode"))
	require.Equal(t, 1, checker.calledByCode, "无账号时也必须经过 scope，由其决定系统任务语义")
}

func TestCheckRejectsUnknownAction(t *testing.T) {
	checker := &fakeScopeChecker{}
	access := newTestAccess(checker)

	err := access.Check(loginCtx(7), entity.Object{
		Scope:  entity.Scope{Type: 2, Ref: "code"},
		Action: "exec-not-registered",
	})
	require.Error(t, err)
	require.Equal(t, 0, checker.calledByCode)
	require.Equal(t, 0, checker.calledPaths)
	require.Equal(t, 0, checker.calledBranch)
}

func TestCheckRejectsUnregisteredKind(t *testing.T) {
	checker := &fakeScopeChecker{}
	access := newTestAccess(checker)

	err := access.Check(loginCtx(7), entity.Object{
		Scope:  entity.Scope{Type: 22, Ref: "dbCode"},
		Kind:   "not-registered-kind",
		Action: entity.ActionAccess,
	})
	require.Error(t, err)
	require.Equal(t, 0, checker.calledByCode)
}

// TestDecideExposesScopeDenyCause 结构化判定必须能解释「被资源树拒绝」并带上原始错误，
// 供排障与双跑对照使用。
func TestDecideExposesScopeDenyCause(t *testing.T) {
	sentinel := errors.New("denied")
	access := newTestAccess(&fakeScopeChecker{err: sentinel})

	verdict := access.Decide(loginCtx(7), entity.Object{
		Scope:  entity.Scope{Type: 22, Ref: "dbCode"},
		Action: entity.ActionAccess,
	})
	require.False(t, verdict.Allowed)
	require.Equal(t, entity.ReasonScopeDeny, verdict.Reason)
	require.Same(t, sentinel, verdict.Cause)

	allowVerdict := newTestAccess(&fakeScopeChecker{}).Decide(loginCtx(7), entity.Object{
		Scope:  entity.Scope{Type: 22, Ref: "dbCode"},
		Action: entity.ActionAccess,
	})
	require.True(t, allowVerdict.Allowed)
	require.Equal(t, entity.ReasonScopeAllow, allowVerdict.Reason)
}

// TestMissingScopeCheckerFailsClosed 装配缺失时必须拒绝而不是 panic 或放行。
func TestMissingScopeCheckerFailsClosed(t *testing.T) {
	access := newTestAccess(nil)
	require.Error(t, access.CheckByCode(loginCtx(7), 22, "dbCode"))
}

// TestScopeFallbackIsDeclaredByKind 策略层未命中时回落到资源树的哪种判定由种类声明：
// 声明浏览型就必须走互为前缀判定；声明了内核没有的回落动作必须在注册期暴露，
// 而不是让该种类的每次判定都停在 Indeterminate、直到有人被拒才查得出来。
func TestScopeFallbackIsDeclaredByKind(t *testing.T) {
	entity.RegisterKind(&entity.ObjectKind{
		Key:           "test.browse-fallback",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []entity.Action{"read"},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchGlob,
		ScopeFallback: entity.ActionBrowse,
	})
	require.Panics(t, func() {
		entity.RegisterKind(&entity.ObjectKind{
			Key:           "test.unknown-fallback",
			Parent:        []int8{consts.ResourceTypeDbName},
			Actions:       []entity.Action{"read"},
			DefaultEffect: entity.DefaultDefer,
			Matcher:       entity.MatchGlob,
			ScopeFallback: entity.Action("port-forward"),
		})
	}, "内核没有的回落动作必须在注册期 panic")

	checker := &fakeScopeChecker{}
	access := newTestAccess(checker)
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "dbCode"}

	require.NoError(t, access.Check(loginCtx(7), entity.Object{Scope: scope, Kind: "test.browse-fallback", Name: "t1", Action: "read"}))
	require.Equal(t, 1, checker.calledBranch, "种类声明浏览型回落时必须走浏览型判定")
	require.Equal(t, 0, checker.calledByCode)

	// 资源本体（Kind 为空）没有种类契约：动作必须在内核表里注册，否则只能是调用方写错。
	require.Error(t, access.Check(loginCtx(7), entity.Object{Scope: scope, Action: "port-forward"}))
	require.Equal(t, 1, checker.calledBranch)
	require.Equal(t, 0, checker.calledByCode)
}

// TestScopeFallbackTableMatchesRegistry 回落实现表与登记表的键必须一一对应：
// 少一项 = 种类能声明却无人实现（该种类判定恒 Indeterminate），
// 多一项 = 实现了一个没人能声明的回落（死代码）。
func TestScopeFallbackTableMatchesRegistry(t *testing.T) {
	registered := make(map[entity.Action]struct{})
	for _, action := range entity.ScopeFallbackActions() {
		registered[action] = struct{}{}
		_, ok := scopeFallbacks[action]
		require.True(t, ok, "回落动作 %q 已登记但内核没有实现：声明它的种类会恒不可判定", action)
	}
	for action := range scopeFallbacks {
		_, ok := registered[action]
		require.True(t, ok, "回落实现 %q 未登记：没有种类能声明它", action)
	}
}
