package application

import (
	"context"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/service"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/model"
)

// Explainer 判定解释（诊断面）：回答「为什么是这个结论」。
//
// 与 Access 分开而不是并进门面：Access 是执行链上的 PEP，被几十个模块与大量测试替身
// 实现；诊断能力只给配置入口用，混进去会让每个替身都跟着改（ISP）。
// 同一实例同时满足两个接口，所以解释用到的策略、主体与回退结论与真实判定完全同源。
type Explainer interface {
	// Explain 按给定账号模拟一次判定，返回结论与完整命中链。
	// accountId 为 0 表示「无登录账号」（系统任务）：没有账号/团队/角色身份，
	// 以全员主体（SubjectAll）参与策略裁决；未命中策略时回落资源树。
	Explain(ctx context.Context, accountId uint64, obj entity.Object) (*ExplainResult, error)
}

// ExplainResult 一次判定的完整解释。
type ExplainResult struct {
	// Verdict 最终结论，与真实判定同一份裁决逻辑产出
	Verdict entity.Verdict
	// Subjects 本次判定实际解析出的主体集（解释「主体为什么不匹配」的唯一依据）
	Subjects []entity.Subject
	// Candidates 候选策略总数：该作用域类型 + 种类下的全部策略，未按作用域预筛
	// （预筛会把「作用域不覆盖」的策略滤掉，而那正是最常见的未命中原因）
	Candidates int
	// Hits 每条候选策略的参与情况（命中 / 未命中原因 / 是否为最终依据）
	Hits []entity.PolicyHit
	// AllowList 该作用域对目标账号是否处于白名单模式（未命中即拒绝的根源，按主体隔离）
	AllowList bool
}

var _ Explainer = (*accessAppImpl)(nil)

// explainSubjectNeeds 诊断面按需解析主体：逐条策略复用领域层判据
// （Policy.RequiredExtendedSubjects），只解析可能影响本次裁决或白名单归属的团队/角色主体。
// 停用、不覆盖、模式不命中且非 allow、主体已被全员或当前账号满足的策略都不会触发解析；
// 解析器缺失或报错时仍 fail-closed 报错。
func explainSubjectNeeds(policies []entity.Policy, kind *entity.ObjectKind, obj entity.Object, accountId uint64) (needTeams, needRoles bool) {
	name := obj.Name
	if kind != nil {
		name = kind.NormalizedName(name)
	}
	for i := range policies {
		teams, roles := policies[i].RequiredExtendedSubjects(kind, obj, name, accountId)
		needTeams = needTeams || teams
		needRoles = needRoles || roles
	}
	return needTeams, needRoles
}

func (app *accessAppImpl) Explain(ctx context.Context, accountId uint64, obj entity.Object) (*ExplainResult, error) {
	res := &ExplainResult{}
	if obj.Action == "" {
		res.Verdict = entity.Indeterminate("action is empty")
		return res, nil
	}
	if app.scopeChecker == nil {
		res.Verdict = entity.Indeterminate("resource scope checker is not available")
		return res, nil
	}
	var kind *entity.ObjectKind
	if obj.Kind != "" {
		if kind, _ = entity.GetKind(obj.Kind); kind == nil {
			res.Verdict = entity.Indeterminate("object kind " + obj.Kind + " is not registered")
			return res, nil
		}
	}

	// 模拟目标账号必须连 ctx 一起换：资源树回退（CanAccessByCode）读的是 ctx 里的登录账号，
	// 只改 sess.accountId 会得到「策略层按目标账号判、资源树按调用者判」的自相矛盾结论。
	switch {
	case accountId == 0:
		// 系统任务：ctx 里不得留着调用者的登录账号，否则资源树会按调用者放行
		ctx = contextx.WithLoginAccount(ctx, nil)
	case accountId != currentAccountId(ctx):
		ctx = contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: accountId})
	}
	sess := app.newSession(accountId)

	// 读不到策略/主体时直接报错而不是伪造一个「不可判定」结论：诊断工具报出真实故障，
	// 比给一个看不出原因的拒绝有用得多。
	policies, err := app.loadAllPolicies(ctx, obj)
	if err != nil {
		return nil, err
	}
	res.Candidates = len(policies)

	// 无登录账号（系统任务）没有账号/团队/角色身份，以全员主体参与策略裁决（与 decideWith 同源）；
	// 普通账号按需解析：只解析可能改变本次裁决（或白名单模式）的策略真正依赖的团队/角色。
	var subjects []entity.Subject
	if accountId == 0 {
		subjects = []entity.Subject{{Type: entity.SubjectAll}}
	} else {
		// 停用、种类/作用域/动作不覆盖、模式不命中且非 allow 的策略即使带团队主体也不会影响结论，
		// 不能因为它们让整个诊断在解析器不可用时直接报错。
		needTeams, needRoles := explainSubjectNeeds(policies, kind, obj, accountId)
		subjects, err = app.subjectsFor(ctx, sess, needTeams, needRoles)
		if err != nil {
			return nil, err
		}
	}
	res.Subjects = subjects

	verdict, hits := service.Explain(kind, subjects, obj, policies)
	res.Hits = hits
	res.AllowList = service.AllowListScope(kind, policies, subjects, obj)
	if verdict.Reason != entity.ReasonDefer {
		res.Verdict = verdict
		return res, nil
	}
	res.Verdict = app.decideByScope(ctx, sess, obj)
	return res, nil
}
