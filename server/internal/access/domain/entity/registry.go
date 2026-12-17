package entity

import (
	"fmt"
	"mayfly-go/internal/pkg/consts"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// ObjectKind 对象种类声明。
//
// 子资源种类由各资源模块注册（db 注册 table/column，k8s 注册 namespace/workload…），
// 授权引擎不认识任何具体种类：新增一种子资源 = 新增一个注册项，引擎与既有调用点零改动。
type ObjectKind struct {
	// Key 注册键，全局唯一，如 "table" / "namespace"
	Key string
	// Parent 可挂载的父资源类型（consts.ResourceType*）
	Parent []int8
	// Actions 该种类支持的动作；空表示接受任意动作（只应在"动作尚未收敛"的过渡期使用）
	Actions []Action
	// DefaultEffect 无策略命中时的默认效果。
	// 必须显式声明：漏声明会让「没配规则」变成隐式放行或隐式拒绝，两种都可能造成事故。
	DefaultEffect DefaultEffect
	// Matcher 名字匹配器键，取 MatchExact / MatchPrefix / MatchGlob / MatchRegex；空表示 MatchExact
	Matcher string
	// Normalize 名字归一化（大小写、引号、schema 前缀），nil 表示不归一
	Normalize func(string) string
	// NormalizeKey 归一化口径的标识（可比较、可自检）。
	//
	// Normalize 是函数，两份声明用了不同口径的归一化函数时无法直接比较，
	// EnsureKind 会静默采用先到的那份——而归一化口径不一致正是「换个大小写就绕过」
	// 这类通道的来源。注册项必须用它声明自己用的是哪套口径（如 "db-ident"），
	// 且与 Normalize 成对出现：只有函数没有标识，声明漂移检不出来；
	// 只有标识没有函数，判定链实际并不归一。
	NormalizeKey string
	// QualifierSep 对象名里「限定符（父对象名）」与「对象名」的分隔符。
	//
	// 空（零值）表示对象名不分层：整体就是对象名。声明后，集合/名字级判定
	// （DeniedNames / HasPatternRules）按它把模式拆成「限定符 + 名」，限定符再去匹配
	// 调用方给出的父对象名清单。分隔符由种类声明而不是内核硬编码：新增一种命名
	// 约定不同的子资源（如 k8s 的 "ns/kind/name"）只改注册项，内核不改。
	QualifierSep string
	// FilterMode 行级谓词能力声明。none（零值）不接受 Filter，required 必须带 Filter，
	// optional 允许带。能力由种类声明而不是由引擎按 kind key 硬编码：新增一种带谓词的
	// 子资源时只改注册项，保存期校验与配置面提示自动跟随。
	FilterMode FilterMode
	// AllowListExempt 该种类不参与「allow 规则把作用域切成默认拒绝」的白名单语义
	//（AllowListExempt 仅影响无策略命中时的默认拒绝切换，不影响匹配与 deny 的裁决）。
	//
	// 行级谓词种类（db.row）的 allow 只表示「命中对象按表注入谓词」，未命中模式的其他
	// 对象不受该规则影响，数据面 RowFilters 也不处理它们；若仍按白名单把未命中对象判成
	// default deny，Explain 的解释会与数据面口径分叉。声明为 true 后该种类的 allow
	// 只按模式放行/注入，不切换作用域的白名单默认拒绝。
	AllowListExempt bool
	// ScopeFallback 策略层未命中（defer）时回落到资源树的哪个动作。
	//
	// 零值表示沿用 ActionAccess（资源可达性）。回落语义属于种类：种类受理的动作若需要
	// 另一种资源树判定（如浏览型），必须显式声明，而不是让内核按动作名猜。
	ScopeFallback Action
	// Volatile 对象高频重建（如 k8s pod）：禁止使用对象级 allow 名单，
	// 只能按父级或标签匹配——名单会在下一次重建时变成过期数据。
	Volatile bool
	// Pattern 对象名模式的结构化形态声明（见 PatternSpec）。零值 = 单字段 value + 通用编解码，
	// 未声明形态的种类仍可用（单值模式）。
	Pattern PatternSpec
}

// PatternField 对象名模式的一项结构化字段声明。
//
// 字段键就是持久化 JSON 的键（table / column / database / collection / regex …），
// 前端按字段列表渲染对应的选择器/级联构造器/表达式输入，不再所有种类共用一个标签输入框。
type PatternField struct {
	// Key 字段键（持久化 JSON 的键，也是种类 codec 解码的键）
	Key string
	// Candidates 该字段的候选源键（空 = 自由输入，如命令正则没有可枚举清单）
	Candidates string
	// Wildcard 该字段允许通配模式（* / ?）：配置页可输入通配值并给出快捷项
	Wildcard bool
}

// PatternSpec 对象名模式的结构化形态声明。
//
// 每个种类按自己的对象命名构成声明字段（如 db.column = 表 + 列、mongo.collection = 库 + 集合），
// 配置页只消费字段声明，不按 kind key 写分支：新增一种对象只改注册项，配置面零改动。
// 存储层与 API 只搬运 PatternFields（JSON），判定/试算由 Codec 解码为种类专属结构体后编译。
//
// 只声明行为，不声明文案：文案由前端按稳定字段键/标识派生 i18n key，与
// MATCHER_LABEL_KEYS / REASON_I18N_KEYS 同一分工。
type PatternSpec struct {
	// Fields 模式的结构化字段（自顶向下，如 表 → 列）；空表示默认单字段 value（自由文本）
	Fields []PatternField
	// QuickAdd 快捷取值：单字段种类的高频值一键追加（危险命令、`*` 这类全表模式）
	QuickAdd []string
	// Samples 试算样例：没有候选来源时，配置页用它们实时演示模式是否命中。
	// 由种类声明而不是前端猜测：只有模块自己知道什么样的对象名是真实形态。
	Samples []string
	// JoinSep 多字段展示时拼成可读对象名的分隔符；空表示沿用 QualifierSep。
	// 必须与 QualifierSep 分开：分隔符同时是「判定侧要不要拆限定符」的开关（mongo 的
	// 「库.集合」是刻意不拆的完整名），而配置页无论拆不拆都需要知道用什么字符拼出用户选的两层名。
	JoinSep string
	// MatcherLocked 该种类只有一种成立的匹配语义（命令 = 正则）：配置页隐藏「匹配方式」
	// 并沿用种类默认。不锁会让用户在一个根本不成立的选项上做选择（glob 下 `rm` 是字面量，
	// 存进去一条永不拦得住命令的「拒绝」规则）。
	MatcherLocked bool
	// Codec 结构化模式的类型化编解码与编译（空则使用默认单字段 value codec）
	Codec PatternCodec
	// CodecKey 编解码口径标识（与 Codec 成对声明，供 EnsureKind 做声明漂移检测）
	CodecKey string
}

// 已登记的候选源键：新增一层可枚举的对象 = 在这里加一个键 + 前端接一个取数实现，
// 种类声明与配置页渲染都不改动。前端遇到未登记的键退化为手输（配置面的降级，
// 不是授权面的放行），因此新增源不会把配置页打挂。
const (
	CandidatesDbTables         = "db.tables"
	CandidatesDbColumns        = "db.columns"
	CandidatesMongoDatabases   = "mongo.databases"
	CandidatesMongoCollections = "mongo.collections"
)

// candidateSources 候选源登记表（自检用）
var candidateSources = map[string]struct{}{
	CandidatesDbTables:         {},
	CandidatesDbColumns:        {},
	CandidatesMongoDatabases:   {},
	CandidatesMongoCollections: {},
}

// CandidateSourceRegistered 候选源键是否已登记（供注册表自检）
func CandidateSourceRegistered(key string) bool {
	_, ok := candidateSources[key]
	return ok
}

// HasCandidates 该种类是否有任一字段声明了候选源（配置页据此决定是否展示资源清单）。
func (s PatternSpec) HasCandidates() bool {
	for _, field := range s.Fields {
		if field.Candidates != "" {
			return true
		}
	}
	return false
}

// SeparatorOrDefault 拼多层字段/候选用的分隔符：未声明 JoinSep 时沿用种类的对象名分隔符。
//
// 两个字段大多数种类是同一个值（db.column 的 "."），但 mongo 集合刻意不声明 QualifierSep
// （判定侧不得把「库.集合」拆开），却仍需要知道拼接字符；合成一个出口值比让前端自己
// 在两个字段间回退便宜，也不会出现两边回退口径不一致。
func (s PatternSpec) SeparatorOrDefault(qualifierSep string) string {
	if s.JoinSep != "" {
		return s.JoinSep
	}
	return qualifierSep
}

// NormalizedName 按声明归一化对象名。
//
// 去首尾空格是引擎无条件行为（名字两侧的空格永远不是名字的一部分），再叠加种类声明
// 的规则（大小写/schema 前缀）。单条裁决与集合判定只能走这里，避免同一名字两种结论。
func (k *ObjectKind) NormalizedName(name string) string {
	name = strings.TrimSpace(name)
	if k == nil || k.Normalize == nil {
		return name
	}
	return k.Normalize(name)
}

// MatcherOrDefault 取匹配器键，未声明时回落精确匹配
func (k *ObjectKind) MatcherOrDefault() string {
	if k == nil || k.Matcher == "" {
		return MatchExact
	}
	return k.Matcher
}

// ScopeFallbackAction 策略层未命中时回落到资源树的动作（未声明时沿用 ActionAccess）。
//
// 内核不按动作名猜回落方式：种类受理什么动作、这些动作未命中策略时该按哪种资源树语义
// 判定，都由种类声明；内核只负责把声明的动作映射到对应的资源树判定。
func (k *ObjectKind) ScopeFallbackAction() Action {
	if k == nil || k.ScopeFallback == "" {
		return ActionAccess
	}
	return k.ScopeFallback
}

// Accepts 该种类是否受理指定动作
func (k *ObjectKind) Accepts(action Action) bool {
	if k == nil || len(k.Actions) == 0 {
		return true
	}
	for _, a := range k.Actions {
		if a == action {
			return true
		}
	}
	return false
}

// 标准匹配器键
const (
	MatchExact  = "exact"
	MatchPrefix = "prefix"
	MatchGlob   = "glob"
)

// FilterMode 对象种类对行级谓词（Filter）的能力声明。
//
// 谓词是 SQL 片段，只有明确声明支持的种类才能携带；否则会出现「配置页填了、判定链
// 从不消费」的静默失效——比不允许配置更危险。
type FilterMode string

const (
	// FilterNone 不接受行级谓词（绝大多数种类）。零值 "" 同样按 none 处理，
	// 以兼容未显式声明能力的既有注册项；配置面下发统一用 "none"。
	FilterNone FilterMode = "none"
	// FilterOptional 可选携带谓词。
	FilterOptional FilterMode = "optional"
	// FilterRequired 必须携带谓词（如 db.row：没有谓词的 allow 规则没有意义）。
	FilterRequired FilterMode = "required"
)

// registrySnapshot 注册表的不可变快照。
//
// 快照一旦发布就不再被修改：写侧每次都整表复制成新快照再原子替换，
// 因此读侧任何时刻拿到的都是一份自洽的完整注册表，不会读到「写了一半」的中间态。
type registrySnapshot struct {
	kinds     map[string]*ObjectKind
	matchers  map[string]func(pattern, name string) bool
	fallbacks map[Action]struct{}
}

// 注册表：写侧（注册）加锁并整表复制，读侧（判定链）无锁读快照。
//
// 为什么不用 RWMutex：GetKind / Match 在每条策略的裁决路径上被反复调用，
// 读写锁会让「读」也付锁成本，而注册只在启动装配与单测期发生（写极少）。
// 无锁快照同时保证读侧不会被一次慢注册阻塞。
var (
	registryMu   sync.Mutex
	registrySnap atomic.Pointer[registrySnapshot]
)

func init() {
	registrySnap.Store(&registrySnapshot{
		kinds: map[string]*ObjectKind{},
		// 标准匹配器：新增一种匹配语义 = 新增一项，引擎与既有权种类零改动
		matchers: map[string]func(pattern, name string) bool{
			MatchExact:  func(pattern, name string) bool { return pattern == name },
			MatchPrefix: func(pattern, name string) bool { return strings.HasPrefix(name, pattern) },
			MatchGlob:   matchGlob,
			MatchRegex:  matchRegex,
		},
		// 标准回落动作：资源树提供的两种判定方式（可达 / 浏览）。
		// 种类声明 ScopeFallback 时按这张表校验，声明了表里没有的动作在注册期就 panic。
		fallbacks: map[Action]struct{}{
			ActionAccess: {},
			ActionBrowse: {},
		},
	})
}

// RegisterScopeFallback 登记一种内核提供的资源树回落判定。
//
// 标准回落动作（ActionAccess / ActionBrowse）已在包 init 里登记；只有资源树真的提供了
// 新的判定方式时才需要登记，登记后必须同步在内核的回落实现表里给出实现。
func RegisterScopeFallback(action Action) {
	if action == "" {
		panic("access: scope fallback action must not be empty")
	}
	registryMu.Lock()
	defer registryMu.Unlock()

	cur := registrySnap.Load()
	if _, ok := cur.fallbacks[action]; ok {
		panic(fmt.Sprintf("access: scope fallback action %q already registered", action))
	}
	fallbacks := make(map[Action]struct{}, len(cur.fallbacks)+1)
	for k := range cur.fallbacks {
		fallbacks[k] = struct{}{}
	}
	fallbacks[action] = struct{}{}
	registrySnap.Store(&registrySnapshot{kinds: cur.kinds, matchers: cur.matchers, fallbacks: fallbacks})
}

// ScopeFallbackRegistered 回落动作是否已登记（供注册表自检）
func ScopeFallbackRegistered(action Action) bool {
	_, ok := registrySnap.Load().fallbacks[action]
	return ok
}

// ScopeFallbackActions 已登记的回落动作（按值升序，供自检与文档下发）。
func ScopeFallbackActions() []Action {
	snap := registrySnap.Load()
	actions := make([]Action, 0, len(snap.fallbacks))
	for action := range snap.fallbacks {
		actions = append(actions, action)
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i] < actions[j] })
	return actions
}

// freezeKind 把声明复制成注册表自持的不可变副本。
//
// 注册即冻结：注册方若还握着原指针继续改（Parent/Actions 切片尤其容易），
// 会与判定链的并发读构成数据竞争，且「已注册」与「实际生效」从此不一致。
func freezeKind(kind *ObjectKind) *ObjectKind {
	frozen := *kind
	if kind.Parent != nil {
		frozen.Parent = append([]int8(nil), kind.Parent...)
	}
	if kind.Actions != nil {
		frozen.Actions = append([]Action(nil), kind.Actions...)
	}
	// 形态声明里的列表同样是注册方可继续持有的切片：漏拷会让「注册后偷偷改候选链」
	// 与判定/配置面读到的值不一致，正是本函数要防的那类漂移。
	frozen.Pattern.Fields = append([]PatternField(nil), kind.Pattern.Fields...)
	frozen.Pattern.QuickAdd = append([]string(nil), kind.Pattern.QuickAdd...)
	frozen.Pattern.Samples = append([]string(nil), kind.Pattern.Samples...)
	return &frozen
}

// registerKindLocked 写侧：已存在或结构有缺陷则 panic，否则整表复制后原子替换。
// 调用方必须已持有 registryMu。
func registerKindLocked(kind *ObjectKind) {
	cur := registrySnap.Load()
	if _, ok := cur.kinds[kind.Key]; ok {
		panic(fmt.Sprintf("access: object kind %q already registered", kind.Key))
	}
	if problems := KindProblemList(kind); len(problems) > 0 {
		panic(fmt.Sprintf("access: object kind %q invalid: %s", kind.Key, strings.Join(problems, "; ")))
	}
	kinds := make(map[string]*ObjectKind, len(cur.kinds)+1)
	for key, existing := range cur.kinds {
		kinds[key] = existing
	}
	kinds[kind.Key] = freezeKind(kind)
	registrySnap.Store(&registrySnapshot{kinds: kinds, matchers: cur.matchers, fallbacks: cur.fallbacks})
}

// RegisterMatcher 注册自定义匹配器。
//
// 仅当标准匹配器无法表达时才使用，且必须自带测试：匹配语义是安全边界，
// 一个「多匹配了」的实现等价于放开权限。
func RegisterMatcher(key string, fn func(pattern, name string) bool) {
	if key == "" || fn == nil {
		panic("access: matcher key and func must not be empty")
	}
	registryMu.Lock()
	defer registryMu.Unlock()

	cur := registrySnap.Load()
	if _, ok := cur.matchers[key]; ok {
		panic(fmt.Sprintf("access: matcher %q already registered", key))
	}
	matchers := make(map[string]func(pattern, name string) bool, len(cur.matchers)+1)
	for k, v := range cur.matchers {
		matchers[k] = v
	}
	matchers[key] = fn
	registrySnap.Store(&registrySnapshot{kinds: cur.kinds, matchers: matchers, fallbacks: cur.fallbacks})
}

// Match 按匹配器键匹配名字。未注册的匹配器按不命中处理（fail-closed）。
func Match(matcher, pattern, name string) bool {
	fn, ok := registrySnap.Load().matchers[matcher]
	if !ok {
		return false
	}
	return fn(pattern, name)
}

// MatcherRegistered 匹配器是否已注册（供注册表自检）
func MatcherRegistered(key string) bool {
	_, ok := registrySnap.Load().matchers[key]
	return ok
}

// matchGlob 支持 * （任意长度）与 ? （单字符），* 可跨 "/" 段，
// 因此 "*/deployment/*" 能命中 "ns-prod/deployment/web"。
func matchGlob(pattern, name string) bool {
	p, n := 0, 0
	star, mark := -1, 0
	for n < len(name) {
		switch {
		case p < len(pattern) && (pattern[p] == name[n] || pattern[p] == '?'):
			p++
			n++
		case p < len(pattern) && pattern[p] == '*':
			star = p
			mark = n
			p++
		case star >= 0:
			// 回溯：让上一个 * 多吃一个字符
			p = star + 1
			mark++
			n = mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

// SplitQualifier 按种类声明的分隔符把模式拆成「限定符 + 名」。
//
// 未声明分隔符时整体作为名（限定符为空）：未声明就不能猜，内核不内置任何资源的命名约定。
func (k *ObjectKind) SplitQualifier(pattern string) (qualifier, name string) {
	if k == nil || k.QualifierSep == "" {
		return "", pattern
	}
	if idx := strings.LastIndex(pattern, k.QualifierSep); idx >= 0 {
		return pattern[:idx], pattern[idx+len(k.QualifierSep):]
	}
	return "", pattern
}

// JoinQualifier 按种类声明的分隔符拼「限定符 + 名」，与 SplitQualifier 互逆。
//
// 未声明分隔符或限定符为空时只返回名：没有限定符语义的对象种类不得被拼出
// 一个内核臆造的层级名（判定侧会把它当成另一个对象）。
func (k *ObjectKind) JoinQualifier(qualifier, name string) string {
	if k == nil || k.QualifierSep == "" || qualifier == "" {
		return name
	}
	return qualifier + k.QualifierSep + name
}

// RegisterKind 注册对象种类。重复注册或结构缺陷直接 panic：
// 注册发生在包级 init，错在启动时暴露比错在运行时静默放行/拒绝便宜得多。
func RegisterKind(kind *ObjectKind) {
	if kind == nil || kind.Key == "" {
		panic("access: object kind key must not be empty")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registerKindLocked(kind)
}

// EnsureKind 幂等注册：已注册时校验声明一致，不一致直接 panic。
//
// 资源模块的注册函数会被多次调用（单测、多次装配），需要一个幂等入口；
// 但「已注册就跳过」会把两份不一致的声明静默合并成先到的那份——
// 同一个 kind 在不同模块/版本里语义不同却无人知晓。宁可启动期 panic。
func EnsureKind(kind *ObjectKind) {
	if kind == nil || kind.Key == "" {
		panic("access: object kind key must not be empty")
	}
	registryMu.Lock()
	defer registryMu.Unlock()

	existing, ok := registrySnap.Load().kinds[kind.Key]
	if !ok {
		registerKindLocked(kind)
		return
	}
	if problems := kindDeclarationDiff(existing, kind); len(problems) > 0 {
		panic(fmt.Sprintf("access: object kind %q already registered with a different declaration: %s", kind.Key, strings.Join(problems, "; ")))
	}
}

// kindDeclarationDiff 两份种类声明的差异。
//
// Normalize 是函数，无法直接比较，由 NormalizeKey 声明的口径标识代为比较：
// 没有标识的函数声明在自检里就会被判为结构缺陷（见 KindProblemList）。
func kindDeclarationDiff(a, b *ObjectKind) []string {
	problems := make([]string, 0)
	if a.DefaultEffect != b.DefaultEffect {
		problems = append(problems, fmt.Sprintf("default effect %q != %q", a.DefaultEffect, b.DefaultEffect))
	}
	if a.NormalizeKey != b.NormalizeKey {
		problems = append(problems, fmt.Sprintf("normalize key %q != %q", a.NormalizeKey, b.NormalizeKey))
	}
	if a.MatcherOrDefault() != b.MatcherOrDefault() {
		problems = append(problems, fmt.Sprintf("matcher %q != %q", a.MatcherOrDefault(), b.MatcherOrDefault()))
	}
	if a.ScopeFallbackAction() != b.ScopeFallbackAction() {
		problems = append(problems, fmt.Sprintf("scope fallback %q != %q", a.ScopeFallbackAction(), b.ScopeFallbackAction()))
	}
	if a.FilterMode != b.FilterMode {
		problems = append(problems, fmt.Sprintf("filter mode %q != %q", a.FilterMode, b.FilterMode))
	}
	if a.AllowListExempt != b.AllowListExempt {
		problems = append(problems, "allow-list exempt flag differs")
	}
	if a.QualifierSep != b.QualifierSep {
		problems = append(problems, fmt.Sprintf("qualifier separator %q != %q", a.QualifierSep, b.QualifierSep))
	}
	if a.Volatile != b.Volatile {
		problems = append(problems, "volatile flag differs")
	}
	problems = append(problems, patternSpecDiff(a.Pattern, b.Pattern)...)
	if !sameInt8Set(a.Parent, b.Parent) {
		problems = append(problems, "parent resource types differ")
	}
	if !sameActionSet(a.Actions, b.Actions) {
		problems = append(problems, "actions differ")
	}
	return problems
}

// patternSpecDiff 两份输入形态声明的差异。
//
// 这些字段直接决定配置页把用户输入变成什么（单值还是多值、能不能从资源勾选），
// 不比较就会让 EnsureKind 静默采用先到的那份，而两个模块对同一种类的预期已经不同。
// 候选链与样例都按顺序比较：链的顺序就是层级顺序（表 → 列 与 列 → 表 不是一回事）。
func patternSpecDiff(a, b PatternSpec) []string {
	problems := make([]string, 0)
	if a.MatcherLocked != b.MatcherLocked {
		problems = append(problems, "matcher locked flag differs")
	}
	if a.JoinSep != b.JoinSep {
		problems = append(problems, fmt.Sprintf("join separator %q != %q", a.JoinSep, b.JoinSep))
	}
	if a.CodecKey != b.CodecKey {
		problems = append(problems, fmt.Sprintf("pattern codec key %q != %q", a.CodecKey, b.CodecKey))
	}
	if !slices.Equal(a.Fields, b.Fields) {
		problems = append(problems, "pattern fields differ")
	}
	if !slices.Equal(a.QuickAdd, b.QuickAdd) {
		problems = append(problems, "quick-add labels differ")
	}
	if !slices.Equal(a.Samples, b.Samples) {
		problems = append(problems, "probe samples differ")
	}
	return problems
}

func sameInt8Set(a, b []int8) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[int8]int, len(a))
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		if seen[v] == 0 {
			return false
		}
		seen[v]--
	}
	return true
}

func sameActionSet(a, b []Action) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[Action]int, len(a))
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		if seen[v] == 0 {
			return false
		}
		seen[v]--
	}
	return true
}

// GetKind 取对象种类声明。返回的是注册时冻结的副本，调用方不得修改。
func GetKind(key string) (*ObjectKind, bool) {
	kind, ok := registrySnap.Load().kinds[key]
	return kind, ok
}

// Kinds 已注册的对象种类（按 key 升序，供自检与文档下发）。返回的声明同样不得修改。
func Kinds() []*ObjectKind {
	snap := registrySnap.Load()
	keys := make([]string, 0, len(snap.kinds))
	for key := range snap.kinds {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	kinds := make([]*ObjectKind, 0, len(keys))
	for _, key := range keys {
		kinds = append(kinds, snap.kinds[key])
	}
	return kinds
}

// KindProblems 全部已注册种类的结构自检结果。
//
// 与 flow 的注册表自检同构：漏登记父资源类型、匹配器名写错、默认效果缺失这几种错，
// 运行时只表现为「策略配了不生效」或「静默放行」，必须在启动期就报出来。
func KindProblems() []string {
	problems := make([]string, 0)
	for _, kind := range Kinds() {
		for _, p := range KindProblemList(kind) {
			problems = append(problems, fmt.Sprintf("%s: %s", kind.Key, p))
		}
	}
	return problems
}

// KindProblemList 单个种类的结构自检
func KindProblemList(kind *ObjectKind) []string {
	problems := make([]string, 0)
	if kind.Key == "" {
		problems = append(problems, "key is empty")
	}
	if len(kind.Parent) == 0 {
		problems = append(problems, "parent resource types not declared")
	}
	for _, parent := range kind.Parent {
		if !consts.IsResourceType(parent) {
			problems = append(problems, fmt.Sprintf("parent %d is not a declared resource type", parent))
		}
	}
	switch kind.DefaultEffect {
	case DefaultDefer, DefaultAllow, DefaultDeny:
	default:
		problems = append(problems, fmt.Sprintf("default effect %q is not one of defer/allow/deny", kind.DefaultEffect))
	}
	if matcher := kind.MatcherOrDefault(); !MatcherRegistered(matcher) {
		problems = append(problems, fmt.Sprintf("matcher %q is not registered", matcher))
	}
	// 回落动作必须是内核真的提供的那种资源树判定：声明了表里没有的动作时，
	// 该种类的每次判定都会停在 Indeterminate——表现为「策略配了也不生效、全站拒绝」，
	// 而注册期不报错就会把配置错误拖到有人被拒时才暴露。
	if fallback := kind.ScopeFallbackAction(); !ScopeFallbackRegistered(fallback) {
		problems = append(problems, fmt.Sprintf("scope fallback action %q is not registered", fallback))
	}
	switch kind.FilterMode {
	case "", FilterNone, FilterOptional, FilterRequired:
	default:
		problems = append(problems, fmt.Sprintf("filter mode %q is not one of none/optional/required", kind.FilterMode))
	}
	// 归一化函数与口径标识必须成对声明：只有函数没有标识，两份声明口径不同也检不出来；
	// 只有标识没有函数，判定链实际不归一（等于给出一条「换个大写就绕过」的通道）。
	if (kind.Normalize == nil) != (kind.NormalizeKey == "") {
		problems = append(problems, "normalize func and normalize key must be declared together")
	}
	// 分隔符里不能有通配符：拆分位置不确定会让「限定符 + 名」的语义不可预测
	if strings.ContainsAny(kind.QualifierSep, "*?") {
		problems = append(problems, fmt.Sprintf("qualifier separator %q must not contain wildcards", kind.QualifierSep))
	}
	problems = append(problems, patternSpecProblems(kind)...)
	return problems
}

// patternSpecProblems 输入形态声明的自检。
//
// 错声明在界面上只表现为「控件长得不对」，不会有人报错，所以必须在注册期就报出来：
// 候选源键拼错 = 「从资源选择」整块悄悄消失（前端不认识该键就退化为手输），
// MatcherLocked 没配套 Matcher = 锁定的是一个没人声明过的零值语义。
func patternSpecProblems(kind *ObjectKind) []string {
	spec := kind.Pattern
	problems := make([]string, 0)
	seenKeys := make(map[string]struct{}, len(spec.Fields))
	for _, field := range spec.Fields {
		if field.Key == "" {
			problems = append(problems, "pattern field key is empty")
			continue
		}
		if strings.TrimSpace(field.Key) != field.Key {
			problems = append(problems, fmt.Sprintf("pattern field key %q must not contain surrounding spaces", field.Key))
		}
		if _, dup := seenKeys[field.Key]; dup {
			problems = append(problems, fmt.Sprintf("pattern field key %q is duplicated", field.Key))
		}
		seenKeys[field.Key] = struct{}{}
		if field.Candidates != "" && !CandidateSourceRegistered(field.Candidates) {
			problems = append(problems, fmt.Sprintf("candidate source %q is not registered", field.Candidates))
		}
	}
	// 字段链要能真的拼出分层对象名：多字段却没任何分隔符（JoinSep 与 QualifierSep 皆空），
	// 生成的两段名会被拼成无分隔的串或被当成一个整体（表级限定规则静默失效）。
	if len(spec.Fields) > 1 && spec.JoinSep == "" && kind.QualifierSep == "" {
		problems = append(problems, "multi-level candidates require a join or qualifier separator")
	}
	if spec.MatcherLocked && kind.Matcher == "" {
		problems = append(problems, "matcher locked requires an explicit matcher")
	}
	// codec 与口径标识成对声明：只有实现没有标识，两份声明用了不同结构也检不出来；
	// 只有标识没有实现，判定链实际走默认单字段解码（字段值全丢）。
	if (spec.Codec == nil) != (spec.CodecKey == "") {
		problems = append(problems, "pattern codec and codec key must be declared together")
	}
	// 声明了专属 codec 却没有字段声明：前端拿不到渲染 schema，配置面与该 codec 必然错位
	if spec.Codec != nil && len(spec.Fields) == 0 {
		problems = append(problems, "pattern codec requires declared fields")
	}
	return problems
}
