package application

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/service"
	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// narrowPolicies 覆盖候选收敛必须处理的各种形态：
// 父无关 / 限定 / 通配限定 / 白名单 allow / 别的父对象 / 作用域与动作不覆盖 /
// 主体不覆盖 / 非法效果 / 种类不匹配 / 匹配器覆盖 / 多个分隔符。
func narrowPolicies() []entity.Policy {
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}
	account := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	all := []entity.Subject{{Type: entity.SubjectAll}}
	otherScope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "other-db"}

	return []entity.Policy{
		// 父无关 deny：任何父对象上都要生效
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "secret", Subjects: account, Effect: entity.EffectDeny},
		// 限定 deny：只管 t1
		{Id: 2, Scope: scope, Kind: policyTestKind, Pattern: "t1.secret", Subjects: account, Effect: entity.EffectDeny},
		// 通配限定 deny
		{Id: 3, Scope: scope, Kind: policyTestKind, Pattern: "t_*.phone", Subjects: account, Effect: entity.EffectDeny},
		// 别的父对象上的 deny：对 t1 必须被收敛裁掉
		{Id: 4, Scope: scope, Kind: policyTestKind, Pattern: "t2.secret", Subjects: account, Effect: entity.EffectDeny},
		// 另一个父对象上的通配限定 deny
		{Id: 5, Scope: scope, Kind: policyTestKind, Pattern: "t9.*", Subjects: account, Effect: entity.EffectDeny},
		// 多个分隔符的模式：名字只有一个分隔符时必然不匹配
		{Id: 6, Scope: scope, Kind: policyTestKind, Pattern: "a.b.c", Subjects: account, Effect: entity.EffectDeny},
		// 作用域不覆盖
		{Id: 7, Scope: otherScope, Kind: policyTestKind, Pattern: "secret", Subjects: account, Effect: entity.EffectDeny},
		// 动作不覆盖
		{Id: 8, Scope: scope, Kind: policyTestKind, Pattern: "secret", Subjects: account, Actions: []entity.Action{"write"}, Effect: entity.EffectDeny},
		// 主体不覆盖的 deny（团队 9 不属于当前账号）
		{Id: 9, Scope: scope, Kind: policyTestKind, Pattern: "secret", Subjects: []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}, Effect: entity.EffectDeny},
		// 非法效果
		{Id: 10, Scope: scope, Kind: policyTestKind, Pattern: "secret", Subjects: account, Effect: entity.Effect("bogus")},
		// 种类不匹配
		{Id: 11, Scope: scope, Kind: "other.kind", Pattern: "secret", Subjects: account, Effect: entity.EffectDeny},
		// 匹配器覆盖为 exact：通配限定不再命中
		{Id: 12, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchExact, Pattern: "t1.*", Subjects: account, Effect: entity.EffectDeny},
		// allow：白名单触发者，模式不参与白名单判定但主体参与
		{Id: 13, Scope: scope, Kind: policyTestKind, Pattern: "t1.open", Subjects: all, Effect: entity.EffectAllow},
		// 主体不覆盖的 allow：不切本账号的白名单，应在预筛中被裁抵
		{Id: 14, Scope: scope, Kind: policyTestKind, Pattern: "t1.other", Subjects: []entity.Subject{{Type: entity.SubjectTeam, Id: 9}}, Effect: entity.EffectAllow},
	}
}

// referenceDeniedNames 不做任何候选收敛的参考实现：逐名逐父对象用全量候选裁决。
//
// 收敛是纯性能优化，任何一处裁错都是漏判（把 deny 漏成 defer），因此必须有一份
// 「不收敛」的对照实现来证明结论没变。
func referenceDeniedNames(kind *entity.ObjectKind, subjects []entity.Subject, scope entity.Scope, kindKey string, action entity.Action, parents, names []string, policies []entity.Policy) map[string]struct{} {
	denied := make(map[string]struct{})
	for _, name := range names {
		plain := normalizeName(kind, name)
		if len(parents) > 0 && kind.QualifierSep != "" {
			deniedByKnownParent := false
			for _, parent := range parents {
				obj := entity.Object{Scope: scope, Kind: kindKey, Name: kind.JoinQualifier(normalizeName(kind, parent), plain), Action: action}
				if isDeniedVerdict(service.Decide(kind, subjects, obj, policies)) {
					deniedByKnownParent = true
					break
				}
			}
			if !deniedByKnownParent {
				obj := entity.Object{Scope: scope, Kind: kindKey, Name: plain, Action: action}
				deniedByKnownParent = service.Decide(kind, subjects, obj, policies).Reason == entity.ReasonPolicyDeny
			}
			if deniedByKnownParent {
				denied[plain] = struct{}{}
			}
			continue
		}
		obj := entity.Object{Scope: scope, Kind: kindKey, Name: plain, Action: action}
		if isDeniedVerdict(service.Decide(kind, subjects, obj, policies)) {
			denied[plain] = struct{}{}
		}
	}

	if len(parents) == 0 && kind.QualifierSep != "" {
		for i := range policies {
			policy := &policies[i]
			if policy.Effect != entity.EffectDeny || !policy.ScopeCovers(scope) || !policy.ActionCovers(action) || !policy.SubjectCovers(subjects) {
				continue
			}
			matcher := policyMatcher(kind, policy)
			// 正则与自定义匹配器无法可靠按分隔符拆尾段，尾段兜底不参与（已在逐名判定里按完整模式评估）
			if !matcherAlignsQualifier(matcher) {
				continue
			}
			qualifier, tail := kind.SplitQualifier(policy.Pattern)
			if qualifier == "" {
				continue
			}
			for _, name := range names {
				plain := normalizeName(kind, name)
				if entity.Match(matcher, tail, plain) {
					denied[plain] = struct{}{}
				}
			}
		}
	}
	return denied
}

// TestDeniedNamesNarrowingKeepsVerdict 候选收敛不得改变任何结论：
// 收敛后的 DeniedNames 必须与「全量候选逐个裁决」的参考实现完全一致。
func TestDeniedNamesNarrowingKeepsVerdict(t *testing.T) {
	ensurePolicyTestKind()
	kind, ok := entity.GetKind(policyTestKind)
	require.True(t, ok)

	policies := narrowPolicies()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}
	// 与门面解析出的主体集一致：账号 7 + 团队 99（策略里的团队 9 属于别人，不命中；
	// 它的 allow 也不切本账号的白名单）
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}, {Type: entity.SubjectTeam, Id: 99}}

	cases := []struct {
		name    string
		parents []string
		names   []string
	}{
		{"单表多列", []string{"t1"}, []string{"secret", "phone", "open", "other", "unknown"}},
		{"多表", []string{"t1", "t2", "t_ai"}, []string{"secret", "phone", "open"}},
		{"大小写与空白", []string{"T1"}, []string{" SECRET ", "Phone"}},
		{"父对象含分隔符", []string{"t1.x"}, []string{"secret", "phone"}},
		{"名字含分隔符", []string{"t1"}, []string{"a.b", "x.y.z"}},
		{"无父对象（尾段兜底）", nil, []string{"secret", "phone", "c"}},
		{"父对象与名字都含分隔符", []string{"a.b"}, []string{"c.d"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := &accessAppImpl{
				scopeChecker:    &fakeScopeChecker{},
				subjectResolver: &fakeSubjectResolver{teamIds: []uint64{99}},
				policySource:    &fakePolicySource{policies: policies},
			}
			got, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", tc.parents, tc.names)
			require.NoError(t, err)
			require.Equal(t, referenceDeniedNames(kind, subjects, scope, policyTestKind, "read", tc.parents, tc.names, policies), got,
				"收敛改变了结论：parents=%v names=%v", tc.parents, tc.names)
		})
	}
}

// TestNameCandidatesNarrowsOnlyUnmatchablePolicies 收敛必须真的裁掉策略，
// 且只在「必然不匹配」时裁：allow 一律保留、名字含多个分隔符时不收敛。
func TestNameCandidatesNarrowsOnlyUnmatchablePolicies(t *testing.T) {
	ensurePolicyTestKind()
	kind, ok := entity.GetKind(policyTestKind)
	require.True(t, ok)

	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}, {Type: entity.SubjectTeam, Id: 99}}
	base := baseCandidates(narrowPolicies(), subjects, entity.Object{Scope: scope, Kind: policyTestKind, Action: "read"})
	require.NotEmpty(t, base)

	// 公共预筛：作用域/动作/种类/主体不覆盖与非法效果都不该进来（allow 同样按主体裁）
	for _, policy := range base {
		require.True(t, policy.Effect == entity.EffectAllow || policy.Effect == entity.EffectDeny)
		require.Equal(t, policyTestKind, policy.Kind)
		require.True(t, policy.ScopeCovers(scope))
		require.True(t, policy.ActionCovers("read"))
		require.True(t, policy.SubjectCovers(subjects))
	}

	narrowed := nameCandidates(kind, base, "t1.secret")
	require.Less(t, len(narrowed), len(base), "别的父对象上的规则必须被裁掉")

	allowKept := 0
	for _, policy := range narrowed {
		if policy.Effect == entity.EffectAllow {
			allowKept++
		}
	}
	require.Equal(t, 1, allowKept, "只保留主体覆盖的 allow：白名单判定不按模式但按主体")

	// 名字里分隔符出现两次及以上：结构不可预测，不收敛
	require.Equal(t, base, nameCandidates(kind, base, "a.b.c"))
	// 未声明分隔符的种类不收敛
	plainKind := &entity.ObjectKind{Key: "no-sep", Matcher: entity.MatchGlob}
	require.Equal(t, base, nameCandidates(plainKind, base, "t1.secret"))

	// 正则匹配器不按「限定符.尾段」逐字符对齐，不参与收敛：必须保留
	regexPolicy := entity.Policy{
		Id: 20, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchRegex,
		Pattern: `^t2\.secret$`, Subjects: subjects, Effect: entity.EffectDeny,
	}
	narrowedRegex := nameCandidates(kind, append(slices.Clone(base), regexPolicy), "t1.secret")
	require.True(t, slices.ContainsFunc(narrowedRegex, func(p entity.Policy) bool { return p.Id == regexPolicy.Id }),
		"正则模式的判定串是原文表达式，不能按分隔符结构裁掉")
}

// TestDeniedNamesRegexMatcherKeepsRawPattern 带归一化与分隔符的种类使用正则匹配器时，
// 判定串必须保留原文（否则 `\.` 被归一化改写），逐名判定与参考实现同结论。
func TestDeniedNamesRegexMatcherKeepsRawPattern(t *testing.T) {
	ensurePolicyTestKind()
	kind, ok := entity.GetKind(policyTestKind)
	require.True(t, ok)
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	policies := []entity.Policy{{
		Id: 1, Scope: scope, Kind: policyTestKind, Matcher: entity.MatchRegex,
		Pattern: `^t1\.secret$`, Subjects: subjects, Effect: entity.EffectDeny,
	}}
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: policies},
	}

	got, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.Contains(t, got, "secret", "正则原文中的转义点必须保留才能命中 t1.secret")
	require.Equal(t, referenceDeniedNames(kind, subjects, scope, policyTestKind, "read", []string{"t1"}, []string{"secret"}, policies), got)

	// 无父对象时尾段兜底不消费正则，逐名判定按完整模式执行：不命中
	got, err = app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", nil, []string{"secret"})
	require.NoError(t, err)
	require.NotContains(t, got, "secret")
	require.Equal(t, referenceDeniedNames(kind, subjects, scope, policyTestKind, "read", nil, []string{"secret"}, policies), got)
}

const testTailMatcher = "test-tail-qualifier"

var testTailMatcherOnce sync.Once

// ensureTestTailMatcher 注册一个只看尾段的自定义匹配器：故意违反「分隔符只在对应位置对齐」
// 的假设，用来证明未知匹配器不会被当作 exact/prefix/glob 做结构裁剪。
func ensureTestTailMatcher() {
	testTailMatcherOnce.Do(func() {
		tail := func(s string) string {
			if idx := strings.LastIndex(s, "."); idx >= 0 {
				return s[idx+1:]
			}
			return s
		}
		entity.RegisterMatcher(testTailMatcher, func(pattern, name string) bool {
			return tail(pattern) == tail(name)
		})
	})
}

// TestCustomMatcherNeverNarrowedByQualifier 自定义匹配器语义未知：
// 候选收敛、尾段兜底与产物保护判定都必须保守处理，不能套用标准匹配器的分隔符对齐假设。
func TestCustomMatcherNeverNarrowedByQualifier(t *testing.T) {
	ensurePolicyTestKind()
	ensureTestTailMatcher()
	kind, ok := entity.GetKind(policyTestKind)
	require.True(t, ok)
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "default/tag/2|inst/22|db/"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	policies := []entity.Policy{{
		Id: 1, Scope: scope, Kind: policyTestKind, Matcher: testTailMatcher,
		Pattern: "t2.secret", Subjects: subjects, Effect: entity.EffectDeny,
	}}
	app := &accessAppImpl{
		scopeChecker: &fakeScopeChecker{},
		policySource: &fakePolicySource{policies: policies},
	}

	got, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"secret"})
	require.NoError(t, err)
	require.Contains(t, got, "secret", "自定义匹配器下 t2.secret 可能命中 t1.secret，不得按限定符裁剪掉")
	require.Equal(t, referenceDeniedNames(kind, subjects, scope, policyTestKind, "read", []string{"t1"}, []string{"secret"}, policies), got)

	base := baseCandidates(policies, subjects, entity.Object{Scope: scope, Kind: policyTestKind, Action: "read"})
	candidates := nameCandidates(kind, base, "t1.secret")
	require.Len(t, candidates, 1, "自定义匹配器不参与按限定符的候选收敛")

	has, err := app.HasPatternRules(loginCtx(7), scope, policyTestKind, "read", []string{"t1"})
	require.NoError(t, err)
	require.True(t, has, "自定义匹配器必须保守视为可能命中任一父对象")
}
