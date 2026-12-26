package application

import (
	"context"
	"errors"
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
	// CanAccess 按资源标签路径判定（路径来自资源自身，任一命中即可；无登录账号系统任务放行）
	CanAccess(ctx context.Context, accountId uint64, tagPath ...string) error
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
	GetAccountRoleIds(ctx context.Context, accountId uint64) ([]uint64, error)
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
	// 无登录账号（系统任务）与 Decide 同口径：以全员主体（SubjectAll）参与对象级策略判定。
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
			return app.scopeChecker.CanAccess(ctx, accountId, scope.Paths...)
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
			sess.roleIds, sess.roleErr = app.roleResolver.GetAccountRoleIds(ctx, sess.accountId)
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
