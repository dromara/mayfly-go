package entity

import "strings"

// Effect 策略效果。授权只有「允许 / 拒绝」两态：治理（要不要审批）是 flow 触发策略的语义，
// 不能混进授权——授权判错的后果是越权，治理判错的后果是多一次审批，两者不能共用一套裁决。
type Effect string

const (
	EffectAllow Effect = "allow"
	EffectDeny  Effect = "deny"
)

// Policy 一条对象级授权策略。
//
// 持久化形态见 PolicyRecord（t_resource_policy），配置面为 /api/access-policies；
// 这里的语义与裁决算法与存储/界面解耦：换存储或加缓存不影响判定链。
type Policy struct {
	Id uint64
	// Scope 策略作用域：Ref 是 codePath 时沿子树继承（挂在库上的规则覆盖库下所有表）
	Scope Scope
	// Kind 对象种类，必须与 Object.Kind 一致
	Kind string
	// Matcher 匹配器键，空表示沿用种类声明
	Matcher string
	// Pattern 判定用匹配串（由 PolicyRecord.ToPolicy 按生效匹配器从结构化字段编译而来：
	// 非正则为归一化串，正则为保留原文的表达式）
	Pattern string
	// PatternDisplay 展示用可读文本（结构化模式按种类 codec 生成，如 表.列）；
	// 空时回退 Pattern（手工构造的判定值对象不需要填）
	PatternDisplay string
	// Subjects 生效主体。空集表示不命中任何人（而不是命中所有人）：
	// 「所有人」用显式主体表达，避免漏填主体变成隐式放开。
	Subjects []Subject
	// Actions 生效动作，空集表示该种类下全部动作
	Actions []Action
	Effect  Effect
	// Filter 行级谓词（SQL 片段）。只有声明了 FilterMode（optional / required）的种类才允许携带，
	// 由该种类的数据面接缝消费；引擎不解释其语法，改写安全性由接缝负责，无法改写即拒绝执行。
	Filter string
	// Disabled 策略被管理员停用：完全不参与裁决，与「删掉这条规则」等价，但配置与历史留着。
	//
	// 语义只落在这里一处：任何消费方（名字级匹配、白名单模式切换、数据面集合判定）都不能
	// 自己再判一次状态，否则会出现「这条规则在 A 路径生效、在 B 路径不生效」的分叉。
	// 禁用一条 deny 会让保护静默消失，因此配置面必须把它显式呈现出来（见 Explain 的候选表）。
	Disabled bool
}

// DisplayPattern 诊断/展示使用的模式文本。
func (p Policy) DisplayPattern() string {
	if p.PatternDisplay != "" {
		return p.PatternDisplay
	}
	return p.Pattern
}

// EffectiveMatcher 该策略实际使用的匹配器：策略可覆盖种类默认值。
//
// 匹配器语义只有这一处真源：Decide 的单对象匹配与数据面的集合/名字判定都必须走它，
// 否则同一份策略会出现「单条命中、集合判定不命中」的分叉（曾因此漏判过集合遮盖）。
func (p Policy) EffectiveMatcher(kind *ObjectKind) string {
	if p.Matcher != "" {
		return p.Matcher
	}
	return kind.MatcherOrDefault()
}

// Matches 策略是否命中该对象与主体集。name 必须是已按种类归一化的对象名。
func (p Policy) Matches(kind *ObjectKind, subjects []Subject, obj Object, name string) bool {
	return p.MatchReason(kind, subjects, obj, name) == ""
}

// MatchReason 未命中时返回原因，命中返回空串。
//
// Matches 只是它的布尔投影：裁决与 Explain 必须同源，否则「Explain 说命中、实际没命中」
// 会把排查引向错误方向——诊断工具比没有诊断更危险。
func (p Policy) MatchReason(kind *ObjectKind, subjects []Subject, obj Object, name string) string {
	// 停用的策略一条都不命中：放在所有维度之前，使「禁用」在 Explain 里得到唯一且确定的原因，
	// 不会因为同时还有作用域不覆盖等别的原因而被掩盖成另一种未命中。
	if p.Disabled {
		return "policy is disabled"
	}
	if why := p.matchScopeAndActionReason(obj); why != "" {
		return why
	}
	// Pattern 已是按生效匹配器选好的判定串，不得再按对象名口径归一化：那会改写正则里的
	// 转义（如 \D 变成 \d）、大小写与首尾空白，让判定与试算/保存校验分叉。
	//
	// 模式先于主体判定：模式不命中时无需主体名单就能确定不命中，诊断面按需解析团队/角色
	// 主体时，模式不匹配的策略才不会被误报成「主体不匹配」而不触发无谓的主体解析。
	if !p.PatternMatches(kind, name) {
		return "pattern does not match the object name"
	}
	if !p.subjectCovers(subjects) {
		return "subject does not match"
	}
	return ""
}

// PatternMatches 策略模式是否命中已按种类归一化的对象名。
//
// 声明了 QualifierSep 的种类（如 db.column）里，不带限定符的模式（裸列名 phone）表示
// 「父对象无关」规则：除整体匹配外还要按对象名尾段匹配一次，否则限定名 t_order.phone
// 永远匹配不上它——DeniedNames 的名字级遮盖会拒绝该列，单对象 Decide/Explain 却说允许，
// 形成同一策略两套结论。
func (p Policy) PatternMatches(kind *ObjectKind, name string) bool {
	matcher := p.EffectiveMatcher(kind)
	if Match(matcher, p.Pattern, name) {
		return true
	}
	if kind == nil || kind.QualifierSep == "" {
		return false
	}
	patternQualifier, _ := kind.SplitQualifier(p.Pattern)
	if patternQualifier != "" {
		return false
	}
	nameQualifier, nameTail := kind.SplitQualifier(name)
	if nameQualifier == "" {
		return false
	}
	return Match(matcher, p.Pattern, nameTail)
}

// matchScopeAndActionReason 除停用/模式/主体之外的前置维度未命中原因。
//
// MatchReason 与 RequiredExtendedSubjects 共用这一处判据与顺序：诊断面的按需主体解析
// 一旦与真实匹配链分叉，就会少解析本应解析的团队/角色而给出错误结论。
func (p Policy) matchScopeAndActionReason(obj Object) string {
	if p.Kind != obj.Kind {
		return "kind mismatch"
	}
	if !p.scopeCovers(obj.Scope) {
		return "scope does not cover the object scope"
	}
	if !p.actionCovers(obj.Action) {
		return "action not covered"
	}
	return ""
}

// RequiredExtendedSubjects 该策略是否需要解析团队/角色主体，才能确定它对本次判定的影响。
//
// 判定链本身只能拿到已解析的主体集：诊断面若不预先知道「哪些策略真的依赖扩展主体」，
// 要么把所有候选的团队/角色都解析一遍（无关策略拖垮一次诊断），要么漏解析导致结论漂移。
// 判据与 MatchReason / allowListPolicy 同源：
//   - 停用、非法效果、种类/作用域/动作不覆盖：一定不参与；
//   - deny 只有模式命中才可能影响结论；allow 无论模式如何都会切换白名单模式（白名单不看模式）；
//   - 主体已含全员或当前账号本身时无需扩展主体即可命中。
func (p Policy) RequiredExtendedSubjects(kind *ObjectKind, obj Object, name string, accountId uint64) (needTeams, needRoles bool) {
	if p.Disabled || (p.Effect != EffectAllow && p.Effect != EffectDeny) {
		return false, false
	}
	if p.matchScopeAndActionReason(obj) != "" {
		return false, false
	}
	if p.Effect == EffectDeny && !p.PatternMatches(kind, name) {
		return false, false
	}
	if p.subjectMatchedByAccount(accountId) {
		return false, false
	}
	for _, subject := range p.Subjects {
		switch subject.Type {
		case SubjectTeam:
			needTeams = true
		case SubjectRole:
			needRoles = true
		}
	}
	return needTeams, needRoles
}

// subjectMatchedByAccount 策略主体是否已被全员或当前账号本身覆盖，无需再解析团队/角色名单。
func (p Policy) subjectMatchedByAccount(accountId uint64) bool {
	for _, subject := range p.Subjects {
		switch subject.Type {
		case SubjectAll:
			return true
		case SubjectAccount:
			if subject.Id == accountId {
				return true
			}
		}
	}
	return false
}

// PolicyHit 一条候选策略在本次裁决中的参与情况（诊断面专用）。
//
// 它只在 Explain 里产生，不参与任何判定：判定链拿到的仍是 Verdict。
type PolicyHit struct {
	PolicyId  uint64
	Effect    Effect
	Pattern   string
	Matcher   string
	ScopeType int8
	ScopeRef  string
	// Specificity 作用域具体度；未命中也给出，便于看出「谁本该压过谁」
	Specificity int
	// Matched 是否命中该对象与主体集
	Matched bool
	// Why 未命中（或未被评估）的原因；命中时为空
	Why string
	// Disabled 该策略已被停用：诊断面要把它与「配了但没命中」区分开——
	// 前者是管理员主动关掉的保护（打开就生效），后者是配置写错了。
	Disabled bool
	// Decisive 是否是最终结论的直接依据
	Decisive bool
}

// ScopeCovers 策略作用域是否覆盖该作用域。
//
// 判定链之外的「存在性检查」也用它（数据面要判断「这个库到底有没有策略保护」来决定
// 是否付视图展开/不可解析拒绝的代价），避免同一套覆盖语义在第二处重写。
func (p Policy) ScopeCovers(scope Scope) bool {
	return p.scopeCovers(scope)
}

// scopeCovers 策略作用域是否覆盖对象作用域。
//
// 作用域引用有两种形态，语义不同：
//   - 路径（含 "/"，如 "default/2|inst/22|db/"）：按前缀覆盖子树；
//   - 编码（不含 "/"，如库 code）：精确相等——编码是随机短串，用前缀会把
//     "db1" 错误覆盖到 "db12"，这是权限放大。
//
// 空引用不覆盖任何对象：写入侧（表单必填、Validate、迁移）都不允许产生空作用域，
// 判定侧因此也不保留「只声明类型 = 覆盖该类型下全部资源」这条语义——
// 一条空作用域的 deny 会拒绝该类型下的全部资源，配置笔误的爆炸半径是整个资源类型。
//
// 对象既有编码（Ref）又有挂载路径（Paths）时两边都看：子资源（库下的表）只拿得到库编码，
// 策略则可能挂在父节点或标签路径上，只看 Ref 会让「实例级/标签级策略」对子资源全部不生效。
func (p Policy) scopeCovers(obj Scope) bool {
	obj = obj.Normalized()
	if p.Scope.Type == 0 || p.Scope.Type != obj.Type {
		return false
	}
	ref := NormalizeScopeRef(p.Scope.Ref)
	if ref == "" {
		return false
	}
	if !strings.Contains(ref, CodePathSeparator) {
		return ref == obj.Ref
	}
	if pathCovers(ref, obj.Ref) {
		return true
	}
	for _, path := range obj.Paths {
		if pathCovers(ref, path) {
			return true
		}
	}
	return false
}

// pathCovers 路径型作用域是否覆盖目标路径。
//
// 必须按段边界比较：`.../db` 不能覆盖 `.../db2/`（少了斜杠的前缀是权限放大）。
// 作用域以 `/` 结尾是常态（codePath 协议），没有结尾时补一段再比较。
func pathCovers(prefix, path string) bool {
	if prefix == "" || path == "" {
		return false
	}
	if path == prefix {
		return true
	}
	if strings.HasSuffix(prefix, CodePathSeparator) {
		return strings.HasPrefix(path, prefix)
	}
	return strings.HasPrefix(path, prefix+CodePathSeparator)
}

// CoveringRefs 可能覆盖本作用域的策略作用域引用集合（候选集预筛用）。
//
// 预筛必须是不完全的超集：只要 scopeCovers 判为覆盖的引用，这里都必须出现。漏一个就是
// 漏判（安全缺陷）；多几个只是多取几行——裁决时仍逐条按 scopeCovers 复核，结论不变。
//
// 与 scopeCovers 的两种覆盖形态一一对应：
//   - 编码型（不含 "/"）：必须与对象 Ref 精确相等；
//   - 路径型（含 "/"）：必须按段边界成为对象 Ref 或任一挂载路径的前缀，
//     因此对每个目标路径枚举「到段边界为止」的前缀（带与不带结尾斜杠两种形态）。
//
// 空引用不覆盖任何对象（见 scopeCovers），因此不出现在本集合里；
// 对象自身没有任何引用时本集合为空，对应候选集也为空。
func (s Scope) CoveringRefs() []string {
	s = s.Normalized()
	refs := make([]string, 0, 8)
	seen := make(map[string]struct{}, 8)
	add := func(ref string) {
		if ref == "" {
			return
		}
		if _, ok := seen[ref]; ok {
			return
		}
		seen[ref] = struct{}{}
		refs = append(refs, ref)
	}

	targets := make([]string, 0, len(s.Paths)+1)
	targets = append(targets, s.Ref)
	targets = append(targets, s.Paths...)
	for _, target := range targets {
		// 精确相等（编码型 / 路径型自身）
		add(target)
		// 段边界前缀：策略引用只可能在这两个位置覆盖目标
		for i := 0; i < len(target); i++ {
			if target[i] != CodePathSeparator[0] {
				continue
			}
			prefix := target[:i+1]
			add(prefix)
			add(strings.TrimSuffix(prefix, CodePathSeparator))
		}
	}
	return refs
}

func (p Policy) actionCovers(action Action) bool {
	if len(p.Actions) == 0 {
		return true
	}
	for _, a := range p.Actions {
		if a == action {
			return true
		}
	}
	return false
}

// ActionCovers 该策略是否受理指定动作（供白名单模式等需要看全部候选策略的判定复用）
func (p Policy) ActionCovers(action Action) bool {
	return p.actionCovers(action)
}

// SubjectCovers 该策略主体是否命中给定主体集（供列名集合判定等需要绕开名字匹配的入口复用）
func (p Policy) SubjectCovers(subjects []Subject) bool {
	return p.subjectCovers(subjects)
}

func (p Policy) subjectCovers(subjects []Subject) bool {
	for _, want := range p.Subjects {
		// 全员主体不靠枚举：只要对象有主体集（已登录 / 已解析）就命中
		if want.Type == SubjectAll {
			return len(subjects) > 0
		}
		for _, got := range subjects {
			if want == got {
				return true
			}
		}
	}
	return false
}
