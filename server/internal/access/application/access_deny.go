package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/service"
)

// 数据面集合/名字级判定：对象级策略对「名字集合」「父对象谓词」「是否存在受保护对象」的判定。
// 与单对象 Decide 共用同一套主体解析与候选预筛，系统任务（无登录账号）同样以全员主体参与。

// DeniedNames 对象级策略对「名字集合」的拒绝判定（结果集遮盖与列级拒绝专用）。
//
// 名字分层语义由种类声明：parents 是父对象名清单（db 侧即表名），names 是对象名；
// 种类声明了 QualifierSep 时才把模式拆成「父对象 + 名」分别判定，未声明则模式整体就是对象名。
//   - names 非空：逐个名字判定；父对象清单非空时按「父对象.名」判定，同时判一次「名」以兼容父无关策略；
//   - names 为空：完整枚举可枚举的精确 deny 尾段名（无名字清单的出口用）；
//     白名单作用域或存在不可枚举模式（通配尾段、regex/prefix/自定义匹配器）时
//     返回 ErrNamesNotEnumerable（不返回不完整集合，调用方必须拒绝）。
//
// 无登录账号（系统任务）与 Decide 同口径：以全员主体（SubjectAll）参与判定，
// 团队/账号/角色主体规则不命中。
func (app *accessAppImpl) DeniedNames(ctx context.Context, scope entity.Scope, kindKey string, action entity.Action, parents, names []string) (map[string]struct{}, error) {
	denied := make(map[string]struct{})
	if app.policySource == nil {
		return denied, nil
	}
	kind, ok := entity.GetKind(kindKey)
	if !ok {
		return nil, errors.New("object kind " + kindKey + " is not registered")
	}
	policies, err := app.loadPolicies(ctx, entity.Object{Scope: scope, Kind: kindKey})
	if err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return denied, nil
	}
	sess := app.newSession(currentAccountId(ctx))
	subjects, err := app.subjectsForDecide(ctx, sess, policies)
	if err != nil {
		return nil, err
	}
	normalizedParents := make([]string, len(parents))
	for i, parent := range parents {
		normalizedParents[i] = normalizeName(kind, parent)
	}
	if len(names) == 0 {
		return enumerateDeniedNames(kind, scope, kindKey, action, subjects, policies, normalizedParents)
	}
	denyNamesByName(kind, scope, kindKey, action, subjects, policies, normalizedParents, names, denied)
	return denied, nil
}

// enumerateDeniedNames 没有名字清单的出口：要么完整枚举全部被拒名字，要么报不可枚举。
// 只返回可枚举子集会被调用方读成「其余名字没有被拒」——那是静默 fail-open。
func enumerateDeniedNames(kind *entity.ObjectKind, scope entity.Scope, kindKey string, action entity.Action, subjects []entity.Subject, policies []entity.Policy, normalizedParents []string) (map[string]struct{}, error) {
	denied := make(map[string]struct{})
	obj := entity.Object{Scope: scope, Kind: kindKey, Action: action}
	base := baseCandidates(policies, subjects, obj)
	// 白名单作用域里被拒的是「除 allow 列表外的全部名字」，没有名字清单就没有可枚举的边界
	if service.AllowListScope(kind, base, subjects, obj) {
		return nil, fmt.Errorf("%w: kind %s", ErrNamesNotEnumerable, kindKey)
	}
	for i := range base {
		policy := &base[i]
		// 作用域/动作/主体/种类已由 baseCandidates 滤过，这里只需再认效果
		if policy.Effect != entity.EffectDeny {
			continue
		}
		matcher := policyMatcher(kind, policy)
		qualifier, pattern := kind.SplitQualifier(policy.Pattern)
		if len(normalizedParents) > 0 && qualifier != "" {
			if !matcherAlignsQualifier(matcher) {
				// 正则/自定义匹配器不保证按分隔符拆限定符：无法证明与本次父对象无关
				return nil, fmt.Errorf("%w: kind %s", ErrNamesNotEnumerable, kindKey)
			}
			// 指定了父对象就必须只算这些父对象上的规则：把别的父对象的受保护名带进来会让
			// 无关父对象的整对象导出/元数据被误拦
			matched := false
			for _, parent := range normalizedParents {
				if entity.Match(matcher, qualifier, parent) {
					matched = true
					break
				}
			}
			if !matched {
				// 限定符不命中任何请求父对象：这条规则对这些父对象不生效，可安全跳过
				continue
			}
		} else if !matcherAlignsQualifier(matcher) {
			return nil, fmt.Errorf("%w: kind %s", ErrNamesNotEnumerable, kindKey)
		}
		if !enumerableDenyTail(matcher, pattern) {
			// 通配尾段/前缀/正则等枚举不出确定名字：不返回不完整集合
			return nil, fmt.Errorf("%w: kind %s", ErrNamesNotEnumerable, kindKey)
		}
		denied[pattern] = struct{}{}
	}
	return denied, nil
}

// denyNamesByName 逐个判定给定名字是否被拒，结果写入 denied。
// 公共预筛 + 按判定名字收敛：收敛只裁掉在 Decide 里必然不参与结论的候选，
// 因此裁决与全量候选完全一致（见 nameCandidates）。
func denyNamesByName(kind *entity.ObjectKind, scope entity.Scope, kindKey string, action entity.Action, subjects []entity.Subject, policies []entity.Policy, normalizedParents, names []string, denied map[string]struct{}) {
	base := baseCandidates(policies, subjects, entity.Object{Scope: scope, Kind: kindKey, Action: action})
	// 收敛结果按判定名字缓存：父对象维度的子集与具体名字无关，names 有几百个时不能重算。
	narrowed := make(map[string][]entity.Policy, len(normalizedParents)+1)
	candidatesFor := func(objName string) []entity.Policy {
		if set, ok := narrowed[objName]; ok {
			return set
		}
		set := nameCandidates(kind, base, kind.NormalizedName(objName))
		narrowed[objName] = set
		return set
	}

	plainNames := make([]string, len(names))
	for i, name := range names {
		plainNames[i] = normalizeName(kind, name)
	}
	processed := make(map[string]struct{}, len(plainNames))
	for _, plain := range plainNames {
		if _, ok := processed[plain]; ok {
			continue
		}
		processed[plain] = struct{}{}
		if len(normalizedParents) > 0 && kind.QualifierSep != "" {
			// 父对象归属已知时必须按具体父对象判：白名单作用域里「父无关探测」会因为没有命中
			// 未限定模式而落到 default-deny，但该名可能已被某个父对象的 allow 显式放行。
			// 先判 qualified 名，再补一次父无关的显式 deny（全局拒绝规则仍要生效）。
			deniedByKnownParent := false
			for _, parent := range normalizedParents {
				obj := entity.Object{Scope: scope, Kind: kindKey, Name: kind.JoinQualifier(parent, plain), Action: action}
				if isDeniedVerdict(service.Decide(kind, subjects, obj, candidatesFor(obj.Name))) {
					deniedByKnownParent = true
					break
				}
			}
			if !deniedByKnownParent {
				obj := entity.Object{Scope: scope, Kind: kindKey, Name: plain, Action: action}
				verdict := service.Decide(kind, subjects, obj, candidatesFor(obj.Name))
				deniedByKnownParent = verdict.Reason == entity.ReasonPolicyDeny
			}
			if deniedByKnownParent {
				denied[plain] = struct{}{}
			}
			continue
		}
		obj := entity.Object{Scope: scope, Kind: kindKey, Name: plain, Action: action}
		if isDeniedVerdict(service.Decide(kind, subjects, obj, candidatesFor(obj.Name))) {
			denied[plain] = struct{}{}
		}
	}
	// 父对象归属未知时，带限定符的精确/模式策略按尾段参与判定：
	// 结果集里只有名字，拿不到它来自哪个父对象——宁过遮不漏。
	// 未声明分隔符的种类没有「尾段」语义：模式整体就是对象名，已在上面的逐名判定里处理。
	if len(normalizedParents) == 0 && kind.QualifierSep != "" {
		denyQualifiedTailNames(kind, base, plainNames, denied)
	}
}

// denyQualifiedTailNames 父对象未知时按尾段参与判定：带限定符的 deny 模式命中尾段即拒绝。
func denyQualifiedTailNames(kind *entity.ObjectKind, base []entity.Policy, plainNames []string, denied map[string]struct{}) {
	for i := range base {
		policy := &base[i]
		if policy.Effect != entity.EffectDeny {
			continue
		}
		matcher := policyMatcher(kind, policy)
		// 正则与自定义匹配器无法可靠按分隔符拆尾段，尾段兜底不参与
		//（已在逐名判定里按完整模式评估）
		if !matcherAlignsQualifier(matcher) {
			continue
		}
		qualifier, tail := kind.SplitQualifier(policy.Pattern)
		if qualifier == "" {
			continue
		}
		for _, plain := range plainNames {
			if entity.Match(matcher, tail, plain) {
				denied[plain] = struct{}{}
			}
		}
	}
}

// RowFilters 这些父对象上命中的行级谓词（db.row 策略）。
// 只收集 allow + 非空 Filter 的策略；返回 父对象名 → 谓词列表（调用方按 AND 合并）。
// 引擎不解析谓词语法：改写安全性由查询改写接缝负责，无法改写时调用方必须拒绝执行。
// 返回 map 的 key 是调用方传入的父对象名原值（不归一化），调用方按原值取用。
func (app *accessAppImpl) RowFilters(ctx context.Context, scope entity.Scope, kindKey string, action entity.Action, parents []string) (map[string][]string, error) {
	if app.policySource == nil || len(parents) == 0 {
		return nil, nil
	}
	kind, ok := entity.GetKind(kindKey)
	if !ok {
		return nil, errors.New("object kind " + kindKey + " is not registered")
	}
	policies, err := app.loadPolicies(ctx, entity.Object{Scope: scope, Kind: kindKey})
	if err != nil || len(policies) == 0 {
		return nil, err
	}
	sess := app.newSession(currentAccountId(ctx))
	subjects, err := app.subjectsForDecide(ctx, sess, policies)
	if err != nil {
		return nil, err
	}
	base := baseCandidates(policies, subjects, entity.Object{Scope: scope, Kind: kindKey, Action: action})
	type parentTarget struct {
		raw        string
		normalized string
	}
	targets := make([]parentTarget, len(parents))
	for i, parent := range parents {
		targets[i] = parentTarget{raw: parent, normalized: normalizeName(kind, parent)}
	}
	filters := make(map[string][]string)
	// 同一规则配置多个模式（存储为同组多行）时，同一父对象可能被多条模式行同时命中；
	// 谓词内容相同的只保留一份，避免查询被注入重复的 AND 条件。
	seenFilters := make(map[string]map[string]struct{})
	for i := range base {
		policy := &base[i]
		// 行级谓词只接受启用中的 allow：deny+谓词语义不确定（写入侧已在 Validate 拒绝）
		filterKey := strings.TrimSpace(policy.Filter)
		if policy.Effect != entity.EffectAllow || filterKey == "" {
			continue
		}
		policyMatcherKey := policyMatcher(kind, policy)
		for _, target := range targets {
			if !entity.Match(policyMatcherKey, policy.Pattern, target.normalized) {
				continue
			}
			if seenFilters[target.raw] == nil {
				seenFilters[target.raw] = make(map[string]struct{}, 1)
			}
			if _, dup := seenFilters[target.raw][filterKey]; dup {
				continue
			}
			seenFilters[target.raw][filterKey] = struct{}{}
			// key 用调用方传入的原值：调用方按自己手里的名字取用，不依赖归一化口径
			filters[target.raw] = append(filters[target.raw], policy.Filter)
		}
	}
	return filters, nil
}

// HasPatternRules 这些父对象上是否存在「可能命中」的规则（不需要名字清单）。
// 产物级出口（整表导出/复制）用它回答「该父对象是否有受保护对象」：
// 通配模式枚举不出具体名字，但可以判断限定符是否命中这些父对象（含父无关模式与 allow-list 作用域）。
func (app *accessAppImpl) HasPatternRules(ctx context.Context, scope entity.Scope, kindKey string, action entity.Action, parents []string) (bool, error) {
	if app.policySource == nil || len(parents) == 0 {
		return false, nil
	}
	kind, ok := entity.GetKind(kindKey)
	if !ok {
		return false, errors.New("object kind " + kindKey + " is not registered")
	}
	policies, err := app.loadPolicies(ctx, entity.Object{Scope: scope, Kind: kindKey})
	if err != nil {
		return false, err
	}
	if len(policies) == 0 {
		return false, nil
	}
	sess := app.newSession(currentAccountId(ctx))
	subjects, err := app.subjectsForDecide(ctx, sess, policies)
	if err != nil {
		return false, err
	}
	base := baseCandidates(policies, subjects, entity.Object{Scope: scope, Kind: kindKey, Action: action})
	normalizedParents := make([]string, 0, len(parents))
	for _, parent := range parents {
		normalizedParents = append(normalizedParents, normalizeName(kind, parent))
	}
	for i := range base {
		policy := &base[i]
		// 白名单作用域：未显式允许的对象都被拒，必然存在受保护对象。
		// 主体维度已由 baseCandidates 按主体隔离过滤（别人的 allow 不计入本人的保护面）。
		if policy.Effect == entity.EffectAllow {
			return true, nil
		}
		if policy.Effect != entity.EffectDeny {
			continue
		}
		policyMatcherKey := policyMatcher(kind, policy)
		// 正则与自定义匹配器无法可靠按分隔符拆限定符：保守按「可能命中这些父对象」处理，
		// 让产物级出口保持拒绝而不是误放行。
		if !matcherAlignsQualifier(policyMatcherKey) {
			return true, nil
		}
		qualifier, _ := kind.SplitQualifier(policy.Pattern)
		// 父对象无关的规则对任何父对象都成立
		if qualifier == "" {
			return true, nil
		}
		for _, parent := range normalizedParents {
			if entity.Match(policyMatcherKey, qualifier, parent) {
				return true, nil
			}
		}
	}
	return false, nil
}

// baseCandidates 与具体对象名无关的公共预筛：只保留在 Decide 里「可能影响结论」的候选。
//
// 裁掉的三类在裁决主循环与白名单判定里都必然不参与结论，因此与全量候选的裁决完全一致：
//   - 非法效果：主循环直接跳过，白名单判定只认 allow；
//   - 种类 / 作用域 / 动作不覆盖：匹配循环判为未命中，白名单判定同样要求三者覆盖；
//   - 主体不覆盖：匹配循环判为未命中，白名单判定同样要求主体覆盖（模式切换按主体隔离，
//     别人的 allow 不得把本账号的作用域切成默认拒绝）。
func baseCandidates(policies []entity.Policy, subjects []entity.Subject, obj entity.Object) []entity.Policy {
	res := make([]entity.Policy, 0, len(policies))
	for i := range policies {
		policy := &policies[i]
		// 停用策略在判定链、白名单与集合判定里都不参与（与 MatchReason 的第一道守卫同义）
		if policy.Disabled {
			continue
		}
		if policy.Effect != entity.EffectAllow && policy.Effect != entity.EffectDeny {
			continue
		}
		if policy.Kind != obj.Kind || !policy.ScopeCovers(obj.Scope) || !policy.ActionCovers(obj.Action) {
			continue
		}
		if !policy.SubjectCovers(subjects) {
			continue
		}
		res = append(res, *policy)
	}
	return res
}

// nameCandidates 在公共预筛之上按「判定实际使用的名字」收敛候选集。
//
// 判定链对 列数 × 父对象数 × 策略数 逐个跑完整裁决，宽表 + 多表 JOIN + 上千策略时是百万级
// 匹配。收敛只裁掉「模式必然匹配不上这个名字」的 deny 策略，裁决结论不变：
//
// 模式里的分隔符是字面量，只能对齐名字里的分隔符字符（exact / prefix / glob 三种匹配器
// 都是逐字符对齐）。当名字里分隔符至多出现一次时：
//   - 名字无分隔符：带分隔符的模式无处对齐，必然不匹配；
//   - 名字恰有一个分隔符：模式的分隔符只能对齐它，于是模式的限定符必须恰好匹配名字的
//     限定符部分，否则整体必然不匹配。
//
// 名字里分隔符出现两次及以上（父对象名或对象名自身含分隔符）时结构不可预测，一律不收敛；
// 正则与自定义匹配器不保证逐字符对齐结构，也不参与收敛。
// allow 策略不论模式一律保留：白名单判定不看模式，裁掉会丢掉 default-deny。
func nameCandidates(kind *entity.ObjectKind, base []entity.Policy, name string) []entity.Policy {
	sep := kind.QualifierSep
	if sep == "" || strings.Count(name, sep) > 1 {
		return base
	}
	qualifier := ""
	if idx := strings.Index(name, sep); idx >= 0 {
		qualifier = name[:idx]
	}
	res := make([]entity.Policy, 0, len(base))
	for i := range base {
		policy := &base[i]
		if policy.Effect == entity.EffectAllow {
			res = append(res, *policy)
			continue
		}
		matcher := policyMatcher(kind, policy)
		// 正则/自定义匹配器不是「限定符.尾段」逐字符对齐结构
		//（SplitQualifier 会把转义/锚点或未知语义拆错），无法证明必然不命中，一律保留。
		if !matcherAlignsQualifier(matcher) {
			res = append(res, *policy)
			continue
		}
		patternQualifier, _ := kind.SplitQualifier(policy.Pattern)
		if patternQualifier == "" || entity.Match(matcher, patternQualifier, qualifier) {
			res = append(res, *policy)
		}
	}
	return res
}

// matcherAlignsQualifier 匹配器是否保证分隔符只在模式与名字的对应位置对齐。
//
// 只有标准 exact/prefix/glob 是逐字符对齐实现，才能据此按限定符裁剪候选或拆尾段；
// 正则是表达式、自定义匹配器的语义未知，必须按「可能命中任意名字」保守处理，
// 新增匹配器时无需再回来补分支。
func matcherAlignsQualifier(matcher string) bool {
	switch matcher {
	case entity.MatchExact, entity.MatchPrefix, entity.MatchGlob:
		return true
	default:
		return false
	}
}

// enumerableDenyTail 判断 deny 模式的尾段能否还原成唯一精确名字。
// exact 匹配器按字面量比较；glob 不含通配符时退化为精确匹配；
// prefix/regex/自定义匹配器的尾段不是一个确定名字，枚举不出完整集合。
func enumerableDenyTail(matcher, pattern string) bool {
	if pattern == "" {
		return false
	}
	switch matcher {
	case entity.MatchExact:
		return true
	case entity.MatchGlob:
		return !strings.ContainsAny(pattern, "*?")
	default:
		return false
	}
}

// policyMatcher 取策略实际使用的匹配器。实现是 Policy.EffectiveMatcher 的薄转接：
// 匹配器语义只能有一处真源（单条裁决与集合判定必须同源），这里不重写选择逻辑。
func policyMatcher(kind *entity.ObjectKind, policy *entity.Policy) string {
	if policy == nil {
		return kind.MatcherOrDefault()
	}
	return policy.EffectiveMatcher(kind)
}

// normalizeName 按种类声明归一化对象名（含去空格）。集合判定与单条裁决共用
// NormalizedName 这一处实现，避免「Decide 命中、集合不命中」的分叉。
func normalizeName(kind *entity.ObjectKind, name string) string {
	return kind.NormalizedName(name)
}

// isDeniedVerdict 判定结论是否属于「不能放行」。
//
// 用于集合/名字级遮盖与拒绝：除了显式 deny 与白名单默认拒绝，不可判定也必须算拒绝
// ——证明不了有权就不能把值交出去。
func isDeniedVerdict(verdict entity.Verdict) bool {
	return verdict.Reason == entity.ReasonPolicyDeny ||
		verdict.Reason == entity.ReasonDefaultDeny ||
		verdict.Reason == entity.ReasonIndeterminate
}
