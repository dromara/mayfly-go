package entity

import (
	"fmt"
	"mayfly-go/internal/pkg/consts"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pattern string
		name    string
		want    bool
	}{
		// 精确与单段
		{"users", "users", true},
		{"users", "orders", false},
		// 前缀通配（表名前缀）
		{"order_*", "order_item", true},
		{"order_*", "order_", true},
		{"order_*", "orders", false},
		// 段路径通配（k8s 的 ns/kind/name 形态）
		{"*/deployment/*", "ns-prod/deployment/web", true},
		{"ns-prod/*/*", "ns-prod/deployment/web", true},
		{"ns-prod/*", "ns-prod/deployment/web", true},
		{"ns-test/*", "ns-prod/deployment/web", false},
		// 单字符通配
		{"db_?", "db_1", true},
		{"db_?", "db_10", false},
		// 多个星号需正确回溯
		{"*a*b*c*", "xxaxxbxxcxx", true},
		{"*a*b*c*", "xxaxxcxxbxx", false},
		// 结尾星号与空串
		{"*", "", true},
		{"abc*", "abc", true},
		{"abc?", "abc", false},
	}
	for _, c := range cases {
		require.Equal(t, c.want, matchGlob(c.pattern, c.name), "pattern=%q name=%q", c.pattern, c.name)
	}
}

func TestMatchUsesRegisteredMatcherOnly(t *testing.T) {
	require.True(t, Match(MatchExact, "users", "users"))
	require.False(t, Match(MatchExact, "users", "Users"))
	require.True(t, Match(MatchPrefix, "order_", "order_item"))
	// 未注册的匹配器一律不命中（fail-closed），不得退化成"全部匹配"
	require.False(t, Match("not-registered", "*", "anything"))
	require.False(t, MatcherRegistered("not-registered"))
}

func TestKindProblemsReportsStructuralDefects(t *testing.T) {
	kind := &ObjectKind{
		Key:    "test-problem-kind",
		Parent: []int8{99},
		// 故意漏声明 DefaultEffect 与 Actions
		Matcher: "not-registered",
	}
	problems := KindProblemList(kind)
	require.Contains(t, join(problems), "parent 99 is not a declared resource type")
	require.Contains(t, join(problems), "default effect")
	require.Contains(t, join(problems), "matcher \"not-registered\" is not registered")

	// 声明完整后不应再报
	valid := &ObjectKind{
		Key:           "test-valid-kind",
		Parent:        []int8{consts.ResourceTypeDbInstance},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
	}
	require.Empty(t, KindProblemList(valid))
}

func TestRegisterKindRejectsDuplicatesAndDefects(t *testing.T) {
	kind := &ObjectKind{
		Key:           "test-dup-kind",
		Parent:        []int8{consts.ResourceTypeDbInstance},
		DefaultEffect: DefaultDeny,
	}
	RegisterKind(kind)
	_, ok := GetKind("test-dup-kind")
	require.True(t, ok)

	require.Panics(t, func() { RegisterKind(kind) }, "重复注册必须 panic，否则后注册的声明会覆盖先注册的语义")
	require.Panics(t, func() {
		RegisterKind(&ObjectKind{Key: "test-bad-parent", Parent: []int8{99}, DefaultEffect: DefaultDeny})
	})
	require.Panics(t, func() { RegisterKind(&ObjectKind{Key: "test-no-parent", DefaultEffect: DefaultDeny}) })
	require.Panics(t, func() {
		RegisterKind(&ObjectKind{Key: "test-no-effect", Parent: []int8{consts.ResourceTypeDbInstance}})
	})
}

func TestRegisterMatcherRejectsDuplicates(t *testing.T) {
	require.Panics(t, func() { RegisterMatcher(MatchGlob, matchGlob) })
	require.Panics(t, func() { RegisterMatcher("", matchGlob) })
}

// TestSplitQualifierFollowsKindDeclaration 分隔符只能由种类声明：
// 未声明就不得拆（内核不内置任何资源的命名约定），声明后按最后一次出现的位置拆「限定符 + 名」，
// 拼接与拆分互逆。
func TestSplitQualifierFollowsKindDeclaration(t *testing.T) {
	flat := &ObjectKind{Key: "test-flat-kind"}
	qualifier, name := flat.SplitQualifier("ns/deployment/web")
	require.Empty(t, qualifier, "未声明分隔符时不得拆")
	require.Equal(t, "ns/deployment/web", name)
	require.Equal(t, "web", flat.JoinQualifier("ns-prod/deployment", "web"), "未声明分隔符不得拼出层级名")

	qualified := &ObjectKind{Key: "test-qualified-kind", QualifierSep: "."}
	qualifier, name = qualified.SplitQualifier("public.t_order.phone")
	require.Equal(t, "public.t_order", qualifier)
	require.Equal(t, "phone", name)
	require.Equal(t, "public.t_order.phone", qualified.JoinQualifier(qualifier, name))

	qualifier, name = qualified.SplitQualifier("phone")
	require.Empty(t, qualifier, "无限定符的模式整体是名")
	require.Equal(t, "phone", name)
	require.Equal(t, "phone", qualified.JoinQualifier("", "phone"))

	slash := &ObjectKind{Key: "test-slash-kind", QualifierSep: "/"}
	qualifier, name = slash.SplitQualifier("ns-prod/deployment/web")
	require.Equal(t, "ns-prod/deployment", qualifier)
	require.Equal(t, "web", name)

	var nilKind *ObjectKind
	qualifier, name = nilKind.SplitQualifier("a.b")
	require.Empty(t, qualifier)
	require.Equal(t, "a.b", name)
	require.Equal(t, "b", nilKind.JoinQualifier("a", "b"))
}

// TestKindProblemsRejectsWildcardQualifierSep 分隔符里不得有通配符：
// 拆分位置不确定会让「限定符 + 名」的语义不可预测。
func TestKindProblemsRejectsWildcardQualifierSep(t *testing.T) {
	kind := &ObjectKind{
		Key:           "test-wildcard-sep",
		Parent:        []int8{consts.ResourceTypeDbName},
		DefaultEffect: DefaultDeny,
		QualifierSep:  "*",
	}
	require.Contains(t, join(KindProblemList(kind)), "must not contain wildcards")
}

// TestEnsureKindIsIdempotentButRejectsDrift 重复装配（单测、多次 InitIoc）必须幂等，
// 但两份声明不一致时必须 panic：「已注册就跳过」会把不一致的声明静默合并成先到的那份，
// 同一个 kind 在不同模块/版本里语义不同却无人知晓。
func TestEnsureKindIsIdempotentButRejectsDrift(t *testing.T) {
	base := func() *ObjectKind {
		return &ObjectKind{
			Key:           "test-ensure-kind",
			Parent:        []int8{consts.ResourceTypeDbName},
			Actions:       []Action{"read", "write"},
			DefaultEffect: DefaultDefer,
			Matcher:       MatchGlob,
			Normalize:     func(name string) string { return name },
			NormalizeKey:  "identity",
			QualifierSep:  ".",
		}
	}
	EnsureKind(base())
	require.NotPanics(t, func() { EnsureKind(base()) }, "完全一致的重复声明必须幂等")

	reordered := base()
	reordered.Actions = []Action{"write", "read"}
	require.NotPanics(t, func() { EnsureKind(reordered) }, "集合顺序不同属于同一份声明")

	drifts := map[string]func(*ObjectKind){
		"default effect":    func(k *ObjectKind) { k.DefaultEffect = DefaultDeny },
		"matcher":           func(k *ObjectKind) { k.Matcher = MatchPrefix },
		"normalize key":     func(k *ObjectKind) { k.NormalizeKey = "lower" },
		"scope fallback":    func(k *ObjectKind) { k.ScopeFallback = ActionBrowse },
		"filter mode":       func(k *ObjectKind) { k.FilterMode = FilterRequired },
		"allow-list exempt": func(k *ObjectKind) { k.AllowListExempt = true },
		"qualifier sep":     func(k *ObjectKind) { k.QualifierSep = "/" },
		"volatile":          func(k *ObjectKind) { k.Volatile = true },
		"parent":            func(k *ObjectKind) { k.Parent = []int8{consts.ResourceTypeDbInstance} },
		"actions":           func(k *ObjectKind) { k.Actions = []Action{"read"} },
	}
	for name, mutate := range drifts {
		drifted := base()
		mutate(drifted)
		require.Panics(t, func() { EnsureKind(drifted) }, "声明漂移（%s）必须 panic", name)
	}
}

// TestKindProblemsRequiresNormalizeKey 归一化函数与口径标识必须成对声明：
// 只有函数没有标识时，两份口径不同的声明检不出漂移；只有标识没有函数时，判定链实际不归一。
func TestKindProblemsRequiresNormalizeKey(t *testing.T) {
	withoutKey := &ObjectKind{
		Key:           "test-normalize-without-key",
		Parent:        []int8{consts.ResourceTypeDbName},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
		Normalize:     func(name string) string { return name },
	}
	require.Contains(t, join(KindProblemList(withoutKey)), "must be declared together")
	require.Panics(t, func() { RegisterKind(withoutKey) })

	withoutFunc := &ObjectKind{
		Key:           "test-normalize-without-func",
		Parent:        []int8{consts.ResourceTypeDbName},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
		NormalizeKey:  "lower",
	}
	require.Contains(t, join(KindProblemList(withoutFunc)), "must be declared together")
	require.Panics(t, func() { RegisterKind(withoutFunc) })
}

func join(items []string) string {
	out := ""
	for _, item := range items {
		out += item + "\n"
	}
	return out
}

// TestRegistryIsSafeForConcurrentReads 判定链并发读的同时写侧注册。
//
// 注册表原先是裸 map：读侧（GetKind / Match / Kinds）在每条策略的裁决路径上被反复调用，
// 与任何一次注册并发就是 data race。本用例在 -race 下钉住「快照读 + 加锁写」。
func TestRegistryIsSafeForConcurrentReads(t *testing.T) {
	kind := func(key string) *ObjectKind {
		return &ObjectKind{
			Key:           key,
			Parent:        []int8{consts.ResourceTypeDbName},
			DefaultEffect: DefaultDefer,
			Matcher:       MatchGlob,
		}
	}

	var wg sync.WaitGroup
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				_ = Match(MatchGlob, "order_*", "order_item")
				_, _ = GetKind("test-concurrent-kind-0")
				_ = MatcherRegistered(MatchExact)
				_ = Kinds()
			}
		}()
	}

	for i := 0; i < 20; i++ {
		EnsureKind(kind(fmt.Sprintf("test-concurrent-kind-%d", i)))
	}
	close(done)
	wg.Wait()

	require.NotEmpty(t, Kinds())
}

// TestRegisterKindFreezesDeclaration 注册即冻结：注册后改原指针不得影响已注册声明，
// 否则注册方可以在启动后悄悄改掉授权语义，而判定链读到的是被改后的值。
func TestRegisterKindFreezesDeclaration(t *testing.T) {
	declared := &ObjectKind{
		Key:           "test-frozen-kind",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []Action{"read"},
		DefaultEffect: DefaultDefer,
		Pattern: PatternSpec{
			Fields:   []PatternField{{Key: "table", Candidates: CandidatesDbTables, Wildcard: true}},
			QuickAdd: []string{"t_*"},
		},
	}
	RegisterKind(declared)

	declared.Parent = []int8{consts.ResourceTypeDbInstance}
	declared.Actions = []Action{"read", "write"}
	declared.DefaultEffect = DefaultDeny
	// 形态声明里的切片同样必须被冻结：候选链被注册方事后改掉，配置页就会在启动后展示
	// 与注册时不同的输入形态（而种类声明本应是不可变的安全/配置契约）
	declared.Pattern.Fields[0].Key = "tampered"
	declared.Pattern.QuickAdd[0] = "tampered"

	stored, ok := GetKind("test-frozen-kind")
	require.True(t, ok)
	require.Equal(t, []int8{consts.ResourceTypeDbName}, stored.Parent)
	require.Equal(t, []Action{"read"}, stored.Actions)
	require.Equal(t, DefaultDefer, stored.DefaultEffect)
	require.Equal(t, []PatternField{{Key: "table", Candidates: CandidatesDbTables, Wildcard: true}}, stored.Pattern.Fields)
	require.Equal(t, []string{"t_*"}, stored.Pattern.QuickAdd)
}

// stubPatternCodec 仅用于声明自检测试的 codec 替身（行为委托默认单值 codec）。
type stubPatternCodec struct{ valuePatternCodec }

// TestPatternSpecSelfCheck 输入形态声明的结构自检。
//
// 这类错在界面上只表现为「控件长得不对」：候选源键拼错时前端不认识该键就退化为手输，
// 「从资源选择」整块静默消失而无人报错。必须在注册期就panic。
func TestPatternSpecSelfCheck(t *testing.T) {
	seq := 0
	base := func(pattern PatternSpec) *ObjectKind {
		seq++
		return &ObjectKind{
			Key:           fmt.Sprintf("test-pattern-spec-%d", seq),
			Parent:        []int8{consts.ResourceTypeDbName},
			DefaultEffect: DefaultDefer,
			Matcher:       MatchGlob,
			Pattern:       pattern,
		}
	}
	problems := func(kind *ObjectKind) string { return strings.Join(KindProblemList(kind), "; ") }

	// 合法：单层候选（表）、无候选（命令手输）、零值形态（默认 value 单字段）
	require.Empty(t, KindProblemList(base(PatternSpec{Fields: []PatternField{{Key: "table", Candidates: CandidatesDbTables, Wildcard: true}}})))
	require.Empty(t, KindProblemList(base(PatternSpec{Fields: []PatternField{{Key: "regex"}}, MatcherLocked: true, Samples: []string{"rm -rf /"}})))
	require.Empty(t, KindProblemList(base(PatternSpec{})), "零值形态合法：走默认 value 单字段 codec")

	// 字段声明本身的结构缺陷
	require.Contains(t, problems(base(PatternSpec{Fields: []PatternField{{Key: ""}}})), "pattern field key is empty")
	require.Contains(t, problems(base(PatternSpec{Fields: []PatternField{{Key: " table"}}})), "must not contain surrounding spaces")
	require.Contains(t, problems(base(PatternSpec{Fields: []PatternField{{Key: "table"}, {Key: "table"}}})), "is duplicated")
	require.Contains(t, problems(base(PatternSpec{Fields: []PatternField{{Key: "table", Candidates: "db.view"}}})), "is not registered")

	// 多层字段却无任何分隔符：拼不出「表.列」
	multi := base(PatternSpec{Fields: []PatternField{
		{Key: "table", Candidates: CandidatesDbTables},
		{Key: "column", Candidates: CandidatesDbColumns},
	}})
	require.Contains(t, problems(multi), "separator")
	multiSep := base(PatternSpec{
		Fields:  []PatternField{{Key: "table", Candidates: CandidatesDbTables}, {Key: "column", Candidates: CandidatesDbColumns}},
		JoinSep: ".",
	})
	require.Empty(t, KindProblemList(multiSep))

	// 锁定匹配器却不声明匹配器：锁的是没人声明过的零值语义
	locked := base(PatternSpec{Fields: []PatternField{{Key: "regex"}}, MatcherLocked: true})
	locked.Matcher = ""
	require.Contains(t, problems(locked), "matcher locked requires")

	// codec 与口径标识必须成对声明，且声明 codec 必须有字段声明（否则配置面拿不到渲染 schema）
	require.Contains(t, problems(base(PatternSpec{Fields: []PatternField{{Key: "table"}}, Codec: stubPatternCodec{}})), "codec and codec key must be declared together")
	require.Contains(t, problems(base(PatternSpec{Fields: []PatternField{{Key: "table"}}, CodecKey: "stub"})), "codec and codec key must be declared together")
	require.Contains(t, problems(base(PatternSpec{Codec: stubPatternCodec{}, CodecKey: "stub"})), "codec requires declared fields")
}

// TestEnsureKindDetectsPatternSpecDrift 两份形态声明不一致时 EnsureKind 必须 panic：
// 静默采用先到的那份，会让两个模块对同一种类的配置面预期不同却毫无线索。
func TestEnsureKindDetectsPatternSpecDrift(t *testing.T) {
	key := "test-pattern-drift"
	EnsureKind(&ObjectKind{
		Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
		Pattern: PatternSpec{Fields: []PatternField{{Key: "table", Candidates: CandidatesDbTables}}},
	})

	sameDecl := &ObjectKind{
		Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
		Pattern: PatternSpec{Fields: []PatternField{{Key: "table", Candidates: CandidatesDbTables}}},
	}
	require.NotPanics(t, func() { EnsureKind(sameDecl) })

	// 字段声明的候选源换了
	require.Panics(t, func() {
		EnsureKind(&ObjectKind{
			Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
			Pattern: PatternSpec{Fields: []PatternField{{Key: "table", Candidates: CandidatesDbColumns}}},
		})
	}, "候选链不同必须报错")

	// 字段键换了（持久化 JSON 形状不同）
	require.Panics(t, func() {
		EnsureKind(&ObjectKind{
			Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
			Pattern: PatternSpec{Fields: []PatternField{{Key: "name", Candidates: CandidatesDbTables}}},
		})
	}, "字段声明不同必须报错")

	// 锁定位换了：它决定配置页能不能改匹配器，属于授权面而不是皮肤
	require.Panics(t, func() {
		EnsureKind(&ObjectKind{
			Key: key, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
			Pattern: PatternSpec{Fields: []PatternField{{Key: "table", Candidates: CandidatesDbTables}}, MatcherLocked: true},
		})
	}, "匹配器锁定位不同必须报错")

	// codec 口径不同同样属于声明漂移
	codecKey := "test-pattern-drift-codec"
	EnsureKind(&ObjectKind{
		Key: codecKey, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
		Pattern: PatternSpec{Fields: []PatternField{{Key: "value"}}, Codec: stubPatternCodec{}, CodecKey: "stub-a"},
	})
	require.Panics(t, func() {
		EnsureKind(&ObjectKind{
			Key: codecKey, Parent: []int8{consts.ResourceTypeDbName}, DefaultEffect: DefaultDefer, Matcher: MatchGlob,
			Pattern: PatternSpec{Fields: []PatternField{{Key: "value"}}, Codec: stubPatternCodec{}, CodecKey: "stub-b"},
		})
	}, "codec 口径不同必须报错")
}

// TestCandidateSourceKeysAreStable 候选源键的下发值必须与前端取数实现约定一致。
//
// 前端按这些字面值路由取数实现（db.tables → 表清单接口），改一个字面就是无声断链：
// 后端仍下发、前端不再认识，「从资源选择」退化到手输而所有静态检查全绿。
func TestCandidateSourceKeysAreStable(t *testing.T) {
	require.Equal(t, "db.tables", CandidatesDbTables)
	require.Equal(t, "db.columns", CandidatesDbColumns)
	require.Equal(t, "mongo.databases", CandidatesMongoDatabases)
	require.Equal(t, "mongo.collections", CandidatesMongoCollections)
	// 默认单字段 codec 的 JSON 键同样是前后端契约字面值
	require.Equal(t, "value", PatternValueKey)
}
