package service

import (
	"fmt"
	"mayfly-go/internal/access/domain/entity"
)

// allowListPolicy 把该对象所在作用域切到「白名单模式」的那条 allow 策略。
//
// 条件：种类未声明 AllowListExempt + allow + 作用域覆盖 + 动作被受理 +
// **主体覆盖当前判定主体**。种类声明豁免（如 db.row 的行级谓词）不切换白名单：
// 该种类的 allow 只按模式对命中对象生效，未命中模式的其他对象不受影响。
// 主体必须参与模式切换：白名单是「给谁的库切默认拒绝」，主体限定为账号 A 的
// allow 策略不得把无关账号（含超管）的库一并切成白名单——那是跨主体权限干扰，
// 与 deny 的主体隔离语义不对称。要保护整个库就用「全部账号」主体显式表达。
func allowListPolicy(kind *entity.ObjectKind, policies []entity.Policy, subjects []entity.Subject, obj entity.Object) *entity.Policy {
	if kind != nil && kind.AllowListExempt {
		return nil
	}
	for i := range policies {
		policy := &policies[i]
		// 停用的 allow 不能把作用域切成白名单：那会让一条用户以为已关掉的规则继续收走别人的访问
		// （本函数不走 MatchReason，因此这道守卫不能只靠匹配链里的同义判据）
		if policy.Disabled {
			continue
		}
		if policy.Effect != entity.EffectAllow || policy.Kind != obj.Kind {
			continue
		}
		if !policy.ScopeCovers(obj.Scope) || !policy.ActionCovers(obj.Action) {
			continue
		}
		if !policy.SubjectCovers(subjects) {
			continue
		}
		return policy
	}
	return nil
}

// AllowListScope 该对象所在作用域对给定主体是否已切到白名单模式（诊断面要单独回答这个问题）。
//
// 与 decide 使用同一个 kind 声明：AllowListExempt 的种类恒为 false，诊断面与数据面口径一致。
func AllowListScope(kind *entity.ObjectKind, policies []entity.Policy, subjects []entity.Subject, obj entity.Object) bool {
	return allowListPolicy(kind, policies, subjects, obj) != nil
}

// Decide 授权裁决的唯一实现（引擎不变量都在这里，调用方不得自行另判一套）。
//
// 三条不变量：
//  1. 命中集里作用域最具体者优先（库规则压过实例规则）；同一具体度上 deny-overrides
//     ——与 flow 触发策略「多条命中取最严」同向，但授权只能拒绝，不能升格成审批。
//  2. 无策略命中时按对象种类声明的 DefaultEffect 决定：defer 交回 scope（资源树）判定，
//     allow / deny 直接生效。默认效果属于种类，不属于引擎。
//  3. 输入不完整、种类未注册、动作不被种类受理 → 不可判定，一律拒绝（fail-closed）。
func Decide(kind *entity.ObjectKind, subjects []entity.Subject, obj entity.Object, policies []entity.Policy) entity.Verdict {
	return decide(kind, subjects, obj, policies, nil)
}

// Explain 与 Decide 同源：走同一个匹配循环，额外给出每条候选策略的参与情况。
//
// 命中链不能由第二套逻辑现算：诊断面一旦与判定面分叉，「Explain 说放行、实际拒绝」
// 这类结论会把排查引向反方向。
func Explain(kind *entity.ObjectKind, subjects []entity.Subject, obj entity.Object, policies []entity.Policy) (entity.Verdict, []entity.PolicyHit) {
	hits := make([]entity.PolicyHit, 0, len(policies))
	return decide(kind, subjects, obj, policies, &hits), hits
}

// decide 裁决主循环。hits 非 nil 时同步记录命中链（Explain），为 nil 时零额外开销。
func decide(kind *entity.ObjectKind, subjects []entity.Subject, obj entity.Object, policies []entity.Policy, hits *[]entity.PolicyHit) entity.Verdict {
	if len(subjects) == 0 {
		recordUnevaluated(hits, policies, kind, "not evaluated: no subject resolved")
		return entity.Indeterminate("no subject resolved")
	}
	if !obj.Valid() {
		recordUnevaluated(hits, policies, kind, "not evaluated: incomplete object")
		return entity.Indeterminate("incomplete object: scope or action is empty")
	}
	if obj.Kind != "" {
		if kind == nil {
			recordUnevaluated(hits, policies, kind, "not evaluated: kind is not registered")
			return entity.Indeterminate(fmt.Sprintf("object kind %q is not registered", obj.Kind))
		}
		if !kind.Accepts(obj.Action) {
			recordUnevaluated(hits, policies, kind, "not evaluated: action is not accepted by kind")
			return entity.Indeterminate(fmt.Sprintf("action %q is not accepted by kind %q", obj.Action, obj.Kind))
		}
	}

	name := obj.Name
	if kind != nil {
		name = kind.NormalizedName(name)
	}

	best := -1
	var allowPolicy, denyPolicy *entity.Policy
	for i := range policies {
		policy := &policies[i]
		// 历史脏数据/手工改库可能留下非法效果：不能让它参与「最具体者」竞争，
		// 否则一条更具体的坏规则会清掉低具体度的有效 deny。
		if policy.Effect != entity.EffectAllow && policy.Effect != entity.EffectDeny {
			appendHit(hits, policy, kind, false, "invalid effect")
			continue
		}
		if why := policy.MatchReason(kind, subjects, obj, name); why != "" {
			appendHit(hits, policy, kind, false, why)
			continue
		}
		specificity := policy.Scope.Specificity()
		switch {
		case specificity > best:
			best = specificity
			allowPolicy, denyPolicy = nil, nil
		case specificity < best:
			// 命中但具体度更低：被更具体的规则压过，不参与同级 deny-overrides
			appendHit(hits, policy, kind, true, "")
			continue
		}
		if policy.Effect == entity.EffectDeny {
			denyPolicy = policy
		} else if policy.Effect == entity.EffectAllow {
			allowPolicy = policy
		}
		appendHit(hits, policy, kind, true, "")
	}

	if denyPolicy != nil {
		markDecisive(hits, denyPolicy.Id)
		return entity.Verdict{
			Reason:      entity.ReasonPolicyDeny,
			PolicyId:    denyPolicy.Id,
			Specificity: best,
			Detail:      fmt.Sprintf("denied by policy %d at specificity %d", denyPolicy.Id, best),
		}
	}
	if allowPolicy != nil {
		markDecisive(hits, allowPolicy.Id)
		return entity.Verdict{
			Allowed:     true,
			Reason:      entity.ReasonPolicyAllow,
			PolicyId:    allowPolicy.Id,
			Specificity: best,
			Detail:      fmt.Sprintf("allowed by policy %d at specificity %d", allowPolicy.Id, best),
		}
	}

	// 白名单作用域：候选策略里存在「主体覆盖当前判定主体」的 allow 且覆盖本对象作用域时，
	// 未命中的对象默认拒绝。这是既有表级 ACL「任一 allow 规则 ⇒ 该库切默认拒绝」的统一表达，
	// 但模式切换必须与主体对齐：他人的 allow 策略不得影响本账号。
	// 不能用「deny * + allow 表名」拼：同级 deny-overrides 会让 allow 永远不生效。
	if listPolicy := allowListPolicy(kind, policies, subjects, obj); listPolicy != nil {
		// 白名单模式下对象之所以被拒，正是这条 allow 把作用域切成了默认拒绝
		markDecisive(hits, listPolicy.Id)
		return entity.Deny(entity.ReasonDefaultDeny, "scope is in allow-list mode and no allow policy matched")
	}

	defaultEffect := entity.DefaultDefer
	if kind != nil {
		defaultEffect = kind.DefaultEffect
	}
	switch defaultEffect {
	case entity.DefaultAllow:
		return entity.Allow(entity.ReasonDefaultAllow)
	case entity.DefaultDeny:
		return entity.Deny(entity.ReasonDefaultDeny, fmt.Sprintf("no policy matched, kind %q defaults to deny", obj.Kind))
	default:
		return entity.Verdict{Reason: entity.ReasonDefer, Detail: "no policy matched, defer to resource scope"}
	}
}

// appendHit 记录一条候选策略的参与情况；诊断面未开启时直接返回。
func appendHit(hits *[]entity.PolicyHit, policy *entity.Policy, kind *entity.ObjectKind, matched bool, why string) {
	if hits == nil {
		return
	}
	*hits = append(*hits, entity.PolicyHit{
		PolicyId:    policy.Id,
		Effect:      policy.Effect,
		Pattern:     policy.DisplayPattern(),
		Matcher:     policy.EffectiveMatcher(kind),
		ScopeType:   policy.Scope.Type,
		ScopeRef:    policy.Scope.Ref,
		Specificity: policy.Scope.Specificity(),
		Matched:     matched,
		Why:         why,
		Disabled:    policy.Disabled,
	})
}

// recordUnevaluated 裁决在进入匹配循环前就终止：候选策略一条都没被评估，
// 必须如实标出来，否则诊断面会显示「0 条命中」而看不出是输入不完整。
func recordUnevaluated(hits *[]entity.PolicyHit, policies []entity.Policy, kind *entity.ObjectKind, why string) {
	if hits == nil {
		return
	}
	for i := range policies {
		appendHit(hits, &policies[i], kind, false, why)
	}
}

// markDecisive 标出最终结论的直接依据。
func markDecisive(hits *[]entity.PolicyHit, policyId uint64) {
	if hits == nil || policyId == 0 {
		return
	}
	for i := range *hits {
		if (*hits)[i].PolicyId == policyId {
			(*hits)[i].Decisive = true
		}
	}
}
