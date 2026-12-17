package application

import (
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"testing"

	"github.com/stretchr/testify/require"
)

// allowListScope 白名单作用域：只显式放行 t1.open，其余名字一律被拒。
func allowListScope() (entity.Scope, []entity.Policy) {
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	return scope, []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "t1.open", Subjects: subjects, Effect: entity.EffectAllow},
	}
}

// TestDeniedNamesWithoutNameListFailsClosedOnAllowList 白名单作用域里被拒的是
// 「除 allow 列表外的全部名字」——没有名字清单就没有可枚举的边界。
//
// 返回空集会被调用方读成「没有受保护对象」而放行（AI 结构快照、产物级出口都按空集放行），
// 因此必须报不可枚举。同一策略同一作用域下，有清单与无清单的结论不得相反。
func TestDeniedNamesWithoutNameListFailsClosedOnAllowList(t *testing.T) {
	ensurePolicyTestKind()
	scope, policies := allowListScope()
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}

	// 有名字清单：白名单外的名字被拒（既有语义）
	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"phone"})
	require.NoError(t, err)
	require.Contains(t, denied, "phone", "白名单外的名字必须被拒")

	// 无名字清单：不可枚举，必须报错而不是返回空集
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, nil)
	require.ErrorIs(t, err, ErrNamesNotEnumerable)
	require.Nil(t, denied)

	// 父对象清单为空同理：没有清单就无法枚举
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", nil, nil)
	require.ErrorIs(t, err, ErrNamesNotEnumerable)
	require.Nil(t, denied)
}

// TestDeniedNamesWithoutNameListStillEnumeratesDeny 非白名单作用域下，无名字清单的出口
// 仅当全部生效 deny 规则都能还原成精确名字时返回集合——fail-closed 只针对不可枚举，不误伤既有行为。
func TestDeniedNamesWithoutNameListStillEnumeratesDeny(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	exact := []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "t1.phone", Subjects: subjects, Effect: entity.EffectDeny},
		// 别的父对象的精确模式：指定了父对象清单时不得带进来
		{Id: 3, Scope: scope, Kind: policyTestKind, Pattern: "t2.secret", Subjects: subjects, Effect: entity.EffectDeny},
	}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: exact}}

	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]struct{}{"phone": {}}, denied)

	// 不限定父对象时两个精确模式的尾段都要枚举出来
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]struct{}{"phone": {}, "secret": {}}, denied)
}

// TestDeniedNamesWithoutNameListFailsClosedOnNonEnumerableDeny 存在无法枚举的 deny 规则时
// 不能返回不完整集合（调用方会读成「其余名字未被拒」而放行），必须报 ErrNamesNotEnumerable。
func TestDeniedNamesWithoutNameListFailsClosedOnNonEnumerableDeny(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	base := entity.Policy{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "t1.phone", Subjects: subjects, Effect: entity.EffectDeny}

	cases := []struct {
		name    string
		pattern string
		matcher string
	}{
		{"通配尾段", "t1.*", ""},
		{"单字符通配尾段", "t1.phon?", ""},
		{"前缀匹配器", "t1.pho", entity.MatchPrefix},
		{"正则匹配器", `^t1\.phone$`, entity.MatchRegex},
		{"自定义匹配器", "t2.secret", testTailMatcher},
	}
	ensureTestTailMatcher()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wild := base
			wild.Id = 2
			wild.Pattern = tc.pattern
			wild.Matcher = tc.matcher
			app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: []entity.Policy{base, wild}}}

			denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, nil)
			require.ErrorIs(t, err, ErrNamesNotEnumerable)
			require.Nil(t, denied, "不可枚举时不得返回不完整集合")
		})
	}
}

// TestDeniedNamesWithoutNameListScopesQualifier 指定父对象时限定符不命中的规则对这些父对象
// 不生效，可安全跳过；命中父对象但尾段通配的规则仍必须报不可枚举。
func TestDeniedNamesWithoutNameListScopesQualifier(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	policies := []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "t1.phone", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 2, Scope: scope, Kind: policyTestKind, Pattern: "t9.*", Subjects: subjects, Effect: entity.EffectDeny},
		{Id: 3, Scope: scope, Kind: policyTestKind, Pattern: "t1*.secret", Subjects: subjects, Effect: entity.EffectDeny},
	}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}

	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]struct{}{"phone": {}, "secret": {}}, denied,
		"t9.* 不命中请求父对象，应跳过；t1*.secret 命中 t1 且尾段精确，可枚举")

	// 父对象命中通配尾段规则：无法完整枚举
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t9"}, nil)
	require.ErrorIs(t, err, ErrNamesNotEnumerable)
	require.Nil(t, denied)
}

// TestDeniedNamesAllowListIsSubjectScoped 白名单模式按主体切换：
// 主体不覆盖当前账号的 allow 是别人的白名单，不能把本账号的作用域切成默认拒绝
// （否则跨主体的权限干扰会误伤无关账号）；此时按无策略语义处理，不枚举、不报不可枚举。
func TestDeniedNamesAllowListIsSubjectScoped(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	policies := []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "t1.open",
			Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 999}}, Effect: entity.EffectAllow},
	}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}

	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"phone"})
	require.NoError(t, err)
	require.NotContains(t, denied, "phone", "主体不覆盖的 allow 不得把本账号的作用域切成默认拒绝")

	// 无名字清单时也不能把它当成「不可枚举的白名单」拒绝
	denied, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, nil)
	require.NoError(t, err)
	require.Empty(t, denied)
}
