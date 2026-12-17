package application

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/service"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"strconv"
	"strings"
)

// ErrNamesNotEnumerable 无名字清单的出口无法完整枚举该作用域下的被拒名字。
//
// 两种情况无法枚举：白名单模式（被拒的是 allow 列表之外的全部名字），
// 或存在通配尾段、regex/prefix/自定义匹配器等枚举不出精确名字的 deny 规则。
// 返回不完整集合会被调用方读成「其余名字没有被拒」而放行，调用方必须按拒绝处理。
var ErrNamesNotEnumerable = errors.New("scope cannot be enumerated without a name list")

// ScopeChecker 资源树（scope）判定能力，由标签树模块实现。
//
// 只声明 access 需要的三个方法，不依赖标签树的完整接口：access 需要什么就声明什么，
// 标签树新增方法不会波及这里（ISP）。
type ScopeChecker interface {
	// CanAccess 按资源标签路径判定（路径来自资源自身，任一命中即可）
	CanAccess(accountId uint64, tagPath ...string) error
	// CanAccessByCode 按资源类型与编码判定：账号授权路径必须是资源路径的祖先
	CanAccessByCode(ctx context.Context, resourceType int8, resourceCode string) error
	// CanAccessBranchByCode 浏览型判定：授权路径与资源路径互为前缀即放行
	CanAccessBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error
}

// SubjectResolver 解析账号对应的团队主体（当前有效团队）。由标签树模块实现：
// 团队成员关系属于标签树的授权模型，access 只消费结果，不自己直连团队表。
type SubjectResolver interface {
	// GetTeamIdsByAccountId 账号当前有效（在团队有效期内）的团队 id
	GetTeamIdsByAccountId(ctx context.Context, accountId uint64) ([]uint64, error)
}

// RoleResolver 解析账号对应的角色主体。由系统模块实现：角色属于 sys 域，
// access 只声明能力（ISP），不依赖角色表与角色实体。
type RoleResolver interface {
	GetAccountRoleIds(accountId uint64) ([]uint64, error)
}

// Access 全站唯一的授权门面（PEP）。
//
// 所有资源模块的「能不能碰这个对象」都必须经这里判定，不得各自持有另一套判定逻辑：
// 调用点收敛后，将来换裁决引擎只需替换本实现的内部，调用点零改动。
type Access interface {
	// Check 判定对象是否可访问；拒绝时返回可直接上抛的错误
	Check(ctx context.Context, obj entity.Object) error
	// CheckByCode 资源本体可达性判定（等价于既有的按资源编码判定）
	CheckByCode(ctx context.Context, resourceType int8, resourceCode string) error
	// CheckByPaths 按资源标签路径判定（资源可能挂在多个标签下，任一命中即可）
	CheckByPaths(ctx context.Context, accountId uint64, tagPath ...string) error
	// CheckBranchByCode 浏览型判定：只被授权到子资源叶子时也要能展开父级列表
	CheckBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error
	// Decide 返回结构化判定结论（含命中链），供 Explain、列表过滤与双跑对照使用
	Decide(ctx context.Context, obj entity.Object) entity.Verdict
	// DecideAll 批量判定：一条语句涉及多张表/列、一个库上千张表的可见性过滤，
	// 逐个走完整链会把策略查询与资源树判定放大到 N 倍；批量入口按作用域复用 结论，
	// 每个对象的裁决语义与 Decide 完全一致（实现见 decideSession）
	DecideAll(ctx context.Context, objs []entity.Object) []entity.Verdict
	// HasObjectPolicies 指定作用域下是否存在覆盖它的对象级策略（按 kinds 逐个取候选 + 作用域覆盖）。
	// 数据面用它回答「该库是否受策略保护」：保护面 = ACL 规则 + 对象级策略，
	// 只看 ACL 会让「只配了策略」的库在视图展开与不可解析语句上出现绕过。
	HasObjectPolicies(ctx context.Context, scope entity.Scope, kinds ...string) (bool, error)
	// DeniedNames 对象级策略对「名字集合」的拒绝判定（结果集遮盖与列级拒绝专用）。
	//
	// 名字分层语义由种类声明：parents 是父对象名清单（db 侧即表名），names 是对象名；
	// 种类声明了 QualifierSep 时才把模式拆成「父对象 + 名」分别判定，未声明则模式整体就是对象名。
	//   - names 非空：逐个名字判定；父对象清单非空时按「父对象.名」判定，同时判一次「名」以兼容父无关策略；
	//   - names 为空：完整枚举可枚举的精确 deny 尾段名（无名字清单的出口用）；
	//     白名单作用域或存在不可枚举模式（通配尾段、regex/prefix/自定义匹配器）时
	//     返回 ErrNamesNotEnumerable（不返回不完整集合，调用方必须拒绝）。
	// 无登录账号（系统任务）没有个人/团队/角色身份：数据面名字集合出口不产出对象级过滤
	//（授权仍由资源树承载）。
	DeniedNames(ctx context.Context, scope entity.Scope, kind string, action entity.Action, parents, names []string) (map[string]struct{}, error)
	// RowFilters 这些父对象上命中的行级谓词（db.row 策略）。
	// 只收集 allow + 非空 Filter 的策略；返回 父对象名 → 谓词列表（调用方按 AND 合并）。
	// 引擎不解析谓词语法：改写安全性由查询改写接缝负责，无法改写时调用方必须拒绝执行。
	// 返回 map 的 key 是调用方传入的父对象名原值（不归一化），调用方按原值取用。
	RowFilters(ctx context.Context, scope entity.Scope, kind string, action entity.Action, parents []string) (map[string][]string, error)
	// HasPatternRules 这些父对象上是否存在「可能命中」的规则（不需要名字清单）。
	// 产物级出口（整表导出/复制）用它回答「该父对象是否有受保护对象」：
	// 通配模式枚举不出具体名字，但可以判断限定符是否命中这些父对象（含父无关模式与 allow-list 作用域）。
	HasPatternRules(ctx context.Context, scope entity.Scope, kind string, action entity.Action, parents []string) (bool, error)
}

// scopeFallback 动作 → 资源树侧的判定方式。
//
// 表里绑的是「资源树提供哪种判定」（可达 / 浏览），不是具体资源的约定：新增一种需要树兜底的
// 动作时，只要它复用既有判定就只需在种类上声明 ScopeFallback，引擎与既有动作零改动；
// 只有资源树真的提供了新判定方式时才在这里加一项（并同步 entity.RegisterScopeFallback）。
//
// 本表的键必须与 entity 的回落动作登记表一一对应（守卫见 TestScopeFallbackTableMatchesRegistry）：
// 少一项 = 种类能声明却无人实现（该种类判定恒 Indeterminate），多一项 = 实现了一个没人能声明的回落。
var scopeFallbacks = map[entity.Action]func(app *accessAppImpl, ctx context.Context, accountId uint64, scope entity.Scope) error{
	entity.ActionAccess: func(app *accessAppImpl, ctx context.Context, accountId uint64, scope entity.Scope) error {
		if len(scope.Paths) > 0 {
			return app.scopeChecker.CanAccess(accountId, scope.Paths...)
		}
		return app.scopeChecker.CanAccessByCode(ctx, scope.Type, scope.Ref)
	},
	entity.ActionBrowse: func(app *accessAppImpl, ctx context.Context, accountId uint64, scope entity.Scope) error {
		return app.scopeChecker.CanAccessBranchByCode(ctx, scope.Type, scope.Ref)
	},
}

type accessAppImpl struct {
	scopeChecker ScopeChecker `inject:"T"`
	// policySource 对象级策略来源。未注入时策略集为空，裁决一律 defer 到资源树，
	// 与只有资源树可达性时的语义一致；接入后同一判定链直接生效，调用点零改动。
	policySource PolicySource `inject:"T"`
	// subjectResolver 团队主体解析。未注入时只有账号主体；以团队为主体的策略会因
	// 拿不到名单而报不可判定（fail-closed），不会静默当成“不命中”。
	subjectResolver SubjectResolver `inject:"T"`
	// roleResolver 角色主体解析（既有 db 表/列 ACL 的主体维度）
	roleResolver RoleResolver `inject:"T"`
}

var _ Access = (*accessAppImpl)(nil)

func (app *accessAppImpl) Check(ctx context.Context, obj entity.Object) error {
	return app.check(ctx, obj)
}

func (app *accessAppImpl) CheckByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	return app.check(ctx, entity.Object{
		Scope:  entity.Scope{Type: resourceType, Ref: resourceCode},
		Action: entity.ActionAccess,
	})
}

func (app *accessAppImpl) CheckByPaths(ctx context.Context, accountId uint64, tagPath ...string) error {
	return app.checkWithAccount(ctx, accountId, entity.Object{
		Scope:  entity.Scope{Paths: tagPath},
		Action: entity.ActionAccess,
	})
}

func (app *accessAppImpl) CheckBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	return app.check(ctx, entity.Object{
		Scope:  entity.Scope{Type: resourceType, Ref: resourceCode},
		Action: entity.ActionBrowse,
	})
}

func (app *accessAppImpl) Decide(ctx context.Context, obj entity.Object) entity.Verdict {
	return app.decide(ctx, currentAccountId(ctx), obj)
}

func (app *accessAppImpl) DecideAll(ctx context.Context, objs []entity.Object) []entity.Verdict {
	verdicts := make([]entity.Verdict, len(objs))
	if len(objs) == 0 {
		return verdicts
	}
	sess := app.newSession(currentAccountId(ctx))
	for i, obj := range objs {
		verdicts[i] = app.decideWith(ctx, sess, obj)
	}
	return verdicts
}

func (app *accessAppImpl) HasObjectPolicies(ctx context.Context, scope entity.Scope, kinds ...string) (bool, error) {
	if app.policySource == nil || scope.Type == 0 || len(kinds) == 0 {
		return false, nil
	}
	for _, kind := range kinds {
		policies, err := app.policySource.ListByObject(ctx, entity.Object{Scope: scope, Kind: kind})
		if err != nil {
			return false, err
		}
		for i := range policies {
			if policies[i].Disabled {
				continue
			}
			if policies[i].ScopeCovers(scope) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (app *accessAppImpl) DeniedNames(ctx context.Context, scope entity.Scope, kindKey string, action entity.Action, parents, names []string) (map[string]struct{}, error) {
	denied := make(map[string]struct{})
	accountId := currentAccountId(ctx)
	if accountId == 0 || app.policySource == nil {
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
	sess := app.newSession(accountId)
	subjects, err := app.subjectsIn(ctx, sess, policies)
	if err != nil {
		return nil, err
	}
	normalizedParents := make([]string, len(parents))
	for i, parent := range parents {
		normalizedParents[i] = normalizeName(kind, parent)
	}

	if len(names) == 0 {
		// 没有名字清单的出口：要么完整枚举全部被拒名字，要么报不可枚举。
		// 只返回可枚举子集会被调用方读成「其余名字没有被拒」——那是静默 fail-open。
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

	// 公共预筛 + 按判定名字收敛：候选集只保留「可能影响结论」的策略。
	// 收敛只裁掉在 Decide 里必然不参与结论的候选，因此裁决与全量候选完全一致（见 nameCandidates）。
	base := baseCandidates(policies, subjects, entity.Object{Scope: scope, Kind: kindKey, Action: action})
	// 收敛结果按判定名字缓存：父对象维度的子集与具体名字无关，names 有几百个时不能重算。
	narrowed := make(map[string][]entity.Policy, len(parents)+1)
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
	if len(parents) == 0 && kind.QualifierSep != "" {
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
	return denied, nil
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

func (app *accessAppImpl) RowFilters(ctx context.Context, scope entity.Scope, kindKey string, action entity.Action, parents []string) (map[string][]string, error) {
	accountId := currentAccountId(ctx)
	if accountId == 0 || app.policySource == nil || len(parents) == 0 {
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
	sess := app.newSession(accountId)
	subjects, err := app.subjectsIn(ctx, sess, policies)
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

func (app *accessAppImpl) HasPatternRules(ctx context.Context, scope entity.Scope, kindKey string, action entity.Action, parents []string) (bool, error) {
	accountId := currentAccountId(ctx)
	if accountId == 0 || app.policySource == nil || len(parents) == 0 {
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
	sess := app.newSession(accountId)
	subjects, err := app.subjectsIn(ctx, sess, policies)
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

func (app *accessAppImpl) check(ctx context.Context, obj entity.Object) error {
	return app.checkWithAccount(ctx, currentAccountId(ctx), obj)
}

func (app *accessAppImpl) checkWithAccount(ctx context.Context, accountId uint64, obj entity.Object) error {
	return VerdictError(ctx, app.decide(ctx, accountId, obj))
}

// VerdictError 把判定结论转成可直接上抛的错误。
//
// 资源树拒绝时原样透传 Cause：错误码与文案（前端 toast、业务码）都依赖它，不得改写。
// 数据面（库表/列）在批量判定后要按单个对象取错误，也走这里，保证与单对象判定同码同文案。
func VerdictError(ctx context.Context, verdict entity.Verdict) error {
	if verdict.Allowed {
		return nil
	}
	if verdict.Cause != nil {
		return verdict.Cause
	}
	// 策略显式拒绝与白名单默认拒绝都是明确的「无权访问」，不是不可判定；
	// 映射成 indeterminate 会把权限拒绝报成系统故障，调用方也无法按业务错误码处理。
	if verdict.Reason == entity.ReasonPolicyDeny || verdict.Reason == entity.ReasonDefaultDeny {
		return errorx.NewBizI(ctx, imsg.ErrAccessDenied)
	}
	return errorx.NewBizI(ctx, imsg.ErrAuthorizationIndeterminate)
}

// decideSession 一次判定（或一批同作用域判定）的账本。
//
// 对象级策略、主体集（含团队）、资源树回退结论都按需解析并复用：批量入口共享同一本账，
// 单对象判定的语义与顺序完全不变（策略 → 主体 → 裁决 → 回退）。
type decideSession struct {
	accountId uint64
	// 团队/角色主体只在候选策略里真的出现对应主体类型时才解析：
	// 绝大多数库没有对象级策略，为一条不存在的规则给每条 SQL 加一次查询不划算。
	teamLoaded bool
	teamIds    []uint64
	teamErr    error
	roleLoaded bool
	roleIds    []uint64
	roleErr    error
	policies   map[string]policyResult
	fallbacks  map[string]error
	// subjects 按「是否需要团队/角色名单」缓存已组装的主体集：批量判定里每个对象
	// 共用同一账号主体，不必逐个重建切片与重复扫描候选策略的主体类型。
	subjects map[uint8]subjectResult
}

type policyResult struct {
	policies []entity.Policy
	err      error
}

type subjectResult struct {
	subjects []entity.Subject
	err      error
}

func (app *accessAppImpl) newSession(accountId uint64) *decideSession {
	return &decideSession{
		accountId: accountId,
		policies:  make(map[string]policyResult),
		fallbacks: make(map[string]error),
		subjects:  make(map[uint8]subjectResult, 4),
	}
}

// decide 判定主链：策略层 → 未命中则交回资源树。
func (app *accessAppImpl) decide(ctx context.Context, accountId uint64, obj entity.Object) entity.Verdict {
	return app.decideWith(ctx, app.newSession(accountId), obj)
}

func (app *accessAppImpl) decideWith(ctx context.Context, sess *decideSession, obj entity.Object) entity.Verdict {
	if obj.Action == "" {
		return entity.Indeterminate("action is empty")
	}
	if app.scopeChecker == nil {
		return entity.Indeterminate("resource scope checker is not available")
	}

	var kind *entity.ObjectKind
	if obj.Kind != "" {
		if kind, _ = entity.GetKind(obj.Kind); kind == nil {
			return entity.Indeterminate("object kind " + obj.Kind + " is not registered")
		}
	}

	policies, err := app.loadPoliciesIn(ctx, sess, obj)
	if err != nil {
		// 读不到策略一律拒绝：把读库失败当「无策略」会让一次数据库抖动变成全面放开
		return entity.Indeterminate("failed to load access policies: " + err.Error())
	}
	subjects, err := app.subjectsForDecide(ctx, sess, policies)
	if err != nil {
		// 主体解析失败按不可判定处理：拿不到团队名单就可能漏掉一条 deny，不能当没有
		return entity.Indeterminate("failed to resolve subjects: " + err.Error())
	}
	if verdict := service.Decide(kind, subjects, obj, policies); verdict.Reason != entity.ReasonDefer {
		return verdict
	}

	return app.decideByScope(ctx, sess, obj)
}

// decideByScope 策略层未决（defer）时交回资源树判定。
//
// 抽成方法而不是内联：Explain 也必须走同一段回退，否则诊断面会停在「defer」，
// 而真实结论是资源树拒绝——那正是最常见的「我明明没配策略为什么被拒」。
func (app *accessAppImpl) decideByScope(ctx context.Context, sess *decideSession, obj entity.Object) entity.Verdict {
	// 回落动作由种类声明（未声明时沿用 ActionAccess），内核不按动作名猜回落方式。
	// 资源本体（Kind 为空）没有种类契约：动作必须在内核表里注册，否则只能是调用方写错。
	action := obj.Action
	if kind, ok := entity.GetKind(obj.Kind); obj.Kind != "" && ok {
		action = kind.ScopeFallbackAction()
	}
	fallback, ok := scopeFallbacks[action]
	if !ok {
		return entity.Indeterminate("no resource scope fallback for action " + string(action))
	}
	if err := app.runFallback(ctx, sess, action, obj, fallback); err != nil {
		return entity.Verdict{Reason: entity.ReasonScopeDeny, Detail: "denied by resource scope", Cause: err}
	}
	return entity.Allow(entity.ReasonScopeAllow)
}

// loadPoliciesIn 按（作用域 + 种类）复用策略查询结果。
//
// 候选集已按作用域预筛，不同作用域不能共用同一份结果：共用会把别的作用域的策略
// 当成本作用域的候选（误判）或漏掉本作用域的策略（漏判）。
func (app *accessAppImpl) loadPoliciesIn(ctx context.Context, sess *decideSession, obj entity.Object) ([]entity.Policy, error) {
	key := policySessionKey(obj)
	if cached, ok := sess.policies[key]; ok {
		return cached.policies, cached.err
	}
	policies, err := app.loadPolicies(ctx, obj)
	sess.policies[key] = policyResult{policies: policies, err: err}
	return policies, err
}

// policySessionKey 一次判定账本里的候选集键：种类 + 作用域（类型/编码/挂载路径）。
func policySessionKey(obj entity.Object) string {
	return obj.Kind + "|" + strconv.Itoa(int(obj.Scope.Type)) + "|" + obj.Scope.Ref + "|" + strings.Join(obj.Scope.Paths, "\x00")
}

// runFallback 资源树回退，并按（回落动作 + 作用域）复用结论：
// 一批对象共享同一作用域时，回退判定对它们是同一个问题。
func (app *accessAppImpl) runFallback(ctx context.Context, sess *decideSession, action entity.Action, obj entity.Object, fallback func(*accessAppImpl, context.Context, uint64, entity.Scope) error) error {
	key := string(action) + "|" + strconv.Itoa(int(obj.Scope.Type)) + "|" + obj.Scope.Ref + "|" + strings.Join(obj.Scope.Paths, "\x00")
	if err, ok := sess.fallbacks[key]; ok {
		return err
	}
	err := fallback(app, ctx, sess.accountId, obj.Scope)
	sess.fallbacks[key] = err
	return err
}

// subjectsForDecide 判定主链使用的主体集。
//
// 无登录账号（系统任务 / 定时任务 / 执行任务，accountId==0）没有账号、团队与角色身份，
// 但不是「没有主体」：以全员主体参与策略裁决，使 SubjectAll 规则（如迁移来的机器命令
// 黑名单、库表全员规则）在无人值守执行路径同样生效；账号/团队/角色主体规则不会命中。
// 资源本体（Kind 为空）没有对象级策略，主体集不改变结论，仍由资源树回落决定。
func (app *accessAppImpl) subjectsForDecide(ctx context.Context, sess *decideSession, policies []entity.Policy) ([]entity.Subject, error) {
	if sess.accountId == 0 {
		return []entity.Subject{{Type: entity.SubjectAll}}, nil
	}
	return app.subjectsIn(ctx, sess, policies)
}

// subjectsIn 构造本次判定的主体集：账号 +（策略需要时的）有效团队与角色。
//
// 两类扩展主体都只在候选策略真的用到时才解析；解析器缺失或解析失败一律 fail-closed：
// 拿不到名单就可能漏掉一条 deny，不能当成“没有这个主体”。
func (app *accessAppImpl) subjectsIn(ctx context.Context, sess *decideSession, policies []entity.Policy) ([]entity.Subject, error) {
	needTeams, needRoles := neededSubjects(policies)
	return app.subjectsFor(ctx, sess, needTeams, needRoles)
}

// subjectsFor 按需组装主体集：只有调用方确认本次判定用到团队/角色主体时才解析。
// 数据面传 neededSubjects(候选策略) 的结论；诊断面按候选策略对本次对象的影响力裁剪后再传，
// 避免停用/无关的团队策略拖垮一次诊断。
// 同一会话内按扩展主体组合复用已组装的结果（批量判定共享同一账号主体）。
func (app *accessAppImpl) subjectsFor(ctx context.Context, sess *decideSession, needTeams, needRoles bool) ([]entity.Subject, error) {
	key := subjectNeedKey(needTeams, needRoles)
	if cached, ok := sess.subjects[key]; ok {
		return cached.subjects, cached.err
	}
	subjects, err := app.buildSubjects(ctx, sess, needTeams, needRoles)
	if sess.subjects == nil {
		sess.subjects = make(map[uint8]subjectResult, 4)
	}
	sess.subjects[key] = subjectResult{subjects: subjects, err: err}
	return subjects, err
}

func subjectNeedKey(needTeams, needRoles bool) uint8 {
	var key uint8
	if needTeams {
		key |= 1
	}
	if needRoles {
		key |= 2
	}
	return key
}

func (app *accessAppImpl) buildSubjects(ctx context.Context, sess *decideSession, needTeams, needRoles bool) ([]entity.Subject, error) {
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: sess.accountId}}

	if needTeams {
		if app.subjectResolver == nil {
			return nil, errors.New("team subject resolver is not available")
		}
		if !sess.teamLoaded {
			sess.teamLoaded = true
			sess.teamIds, sess.teamErr = app.subjectResolver.GetTeamIdsByAccountId(ctx, sess.accountId)
		}
		if sess.teamErr != nil {
			return nil, sess.teamErr
		}
		for _, teamId := range sess.teamIds {
			subjects = append(subjects, entity.Subject{Type: entity.SubjectTeam, Id: teamId})
		}
	}

	if needRoles {
		if app.roleResolver == nil {
			return nil, errors.New("role subject resolver is not available")
		}
		if !sess.roleLoaded {
			sess.roleLoaded = true
			sess.roleIds, sess.roleErr = app.roleResolver.GetAccountRoleIds(sess.accountId)
		}
		if sess.roleErr != nil {
			return nil, sess.roleErr
		}
		for _, roleId := range sess.roleIds {
			subjects = append(subjects, entity.Subject{Type: entity.SubjectRole, Id: roleId})
		}
	}
	return subjects, nil
}

// neededSubjects 候选策略里实际出现了哪几种扩展主体
func neededSubjects(policies []entity.Policy) (needTeams, needRoles bool) {
	for i := range policies {
		for _, subject := range policies[i].Subjects {
			switch subject.Type {
			case entity.SubjectTeam:
				needTeams = true
			case entity.SubjectRole:
				needRoles = true
			}
		}
	}
	return needTeams, needRoles
}

func currentAccountId(ctx context.Context) uint64 {
	if la := contextx.GetLoginAccount(ctx); la != nil {
		return la.Id
	}
	return 0
}

// loadPolicies 取对象候选策略；资源本体或未注入来源时返回空集（纯资源树语义）
func (app *accessAppImpl) loadPolicies(ctx context.Context, obj entity.Object) ([]entity.Policy, error) {
	// 资源本体没有对象种类，也就不存在对象级策略：这里直接短路，不查来源
	if obj.Kind == "" || app.policySource == nil {
		return nil, nil
	}
	return app.policySource.ListByObject(ctx, obj)
}

// loadAllPolicies 取该种类下的全部策略（不按作用域预筛），仅诊断面使用。
//
// 预筛会把「作用域不覆盖」的策略直接滤掉，而那正是「配了为什么不生效」最常见的答案；
// 两份候选集都是 scopeCovers 的超集，因此裁决结论一致（见 ExplainResult.Candidates）。
func (app *accessAppImpl) loadAllPolicies(ctx context.Context, obj entity.Object) ([]entity.Policy, error) {
	if obj.Kind == "" || app.policySource == nil {
		return nil, nil
	}
	return app.policySource.ListByKind(ctx, obj.Scope.Type, obj.Kind)
}
