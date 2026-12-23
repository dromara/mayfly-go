package persistence

import (
	"context"
	"strings"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type policyRepoImpl struct {
	base.RepoImpl[*entity.PolicyRecord]
}

var _ repository.Policy = (*policyRepoImpl)(nil)

func newPolicyRepo() repository.Policy {
	return &policyRepoImpl{}
}

// ListByKind 诊断面取全量候选（不按作用域预筛）。
//
// 诊断面必须能看到「作用域不覆盖」这类未命中原因：预筛会把这些策略直接滤掉，
// 运维只能看到「没有候选」，而这正是最常见的「配了为什么不生效」。
func (r *policyRepoImpl) ListByKind(scopeType int8, kind string) ([]*entity.PolicyRecord, error) {
	return r.SelectByCond(model.NewCond().Eq("scope_type", scopeType).Eq("object_kind", kind).OrderByAsc("id"))
}

// ListCandidates 判定路径取候选策略：按作用域引用预筛。
//
// 作用域类型用 EqStrict：scopeCovers 要求策略与对象的作用域类型严格相等，
// 类型为 0 的对象不可能被任何策略覆盖，不该因此把全表拉出来。
// 空引用不覆盖任何对象（见 Policy.scopeCovers），预筛条件里因此不占一个 or 分支：
// 多一个 or 会让复合索引 (scope_type, scope_ref) 退化成索引合并。
// refs 为空表示对象既无编码也无路径，此时没有任何策略能覆盖它，直接返回空集。
func (r *policyRepoImpl) ListCandidates(scopeType int8, kind string, refs []string) ([]*entity.PolicyRecord, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	cond := model.NewCond().
		EqStrict("scope_type", scopeType).
		Eq("object_kind", kind).
		OrderByAsc("id").
		And("scope_ref in ?", refs)
	return r.SelectByCond(cond)
}

// applyStatusFilter 状态过滤与记录侧的 Enabled() 同判据：「启用」是不等于禁用，而不是等于 1。
//
// 库里可能留着零值行（列刚加上、迁移未跑完），按 =1 过滤会让这些「实际在生效」的规则在
// 「启用」筛选里集体隐身，而判定链仍然按它们拦——配置面与数据面就对不上。未识别的取值
// （如 2）不加条件，与其余维度「传了才过滤」的口径一致。
func applyStatusFilter(cond *model.QueryCond, status int8) *model.QueryCond {
	switch status {
	case entity.PolicyStatusDisabled:
		return cond.Eq("status", entity.PolicyStatusDisabled)
	case entity.PolicyStatusEnabled:
		return cond.Ne("status", entity.PolicyStatusDisabled)
	}
	return cond
}

// PageList 配置面按条件分页查询。
//
// 条件全部是「传了才过滤」：Eq 族零值跳过，keyword 空串不加片段，因此不传任何参数就是
// 按 id 升序的分页全量。排序固定 id 升序——分页必须建立在唯一且稳定的排序上，否则翻页
// 会重复或漏行。
func (r *policyRepoImpl) PageList(condition *entity.PolicyQuery) (*model.PageResult[*entity.PolicyRecord], error) {
	qd := model.NewCond().
		Eq("scope_type", condition.ScopeType).
		Eq("scope_ref", condition.ScopeRef).
		Eq("object_kind", condition.ObjectKind).
		Eq("effect", condition.Effect).
		Eq("subject_type", condition.SubjectType).
		OrderByAsc("id")
	if keyword := condition.Keyword; keyword != "" {
		qd = applyKeywordFilter(qd, keyword)
	}
	return r.PageByCond(applyStatusFilter(qd, condition.Status), condition.PageParam)
}

// PageRules 配置面按规则分页：只取组代表行。
//
// 排序依旧固定 id 升序（代表行 id 在组间唯一），否则翻页会重复或漏行。
// 按作用域与关键词搜索时必须先回查命中记录所属的分组：一条规则挂在多个节点上、也可配置多个
// 对象名模式（存储按「作用域 × 模式」拆行），代表行不必然是被搜到的那一行——直接用
// scope_ref/pattern 条件筛代表行会让整条规则从列表里消失（用户看到「配了却不见」）。
func (r *policyRepoImpl) PageRules(condition *entity.PolicyQuery) (*model.PageResult[*entity.PolicyRecord], error) {
	// 无组标识的历史行按自身成组：即便代表位尚未回填，也必须作为规则出现在列表里
	// （否则它仍在参与裁决，却看不见也改不动）。
	qd := model.NewCond().
		Eq("scope_type", condition.ScopeType).
		Eq("object_kind", condition.ObjectKind).
		Eq("effect", condition.Effect).
		Eq("subject_type", condition.SubjectType).
		And("(scope_head = 1 or scope_group = '')").
		OrderByAsc("id")
	if scopeRef := condition.ScopeRef; scopeRef != "" {
		rowCond := model.NewCond().
			Eq("scope_ref", scopeRef).
			Eq("scope_type", condition.ScopeType).
			Eq("object_kind", condition.ObjectKind)
		matched, err := r.applyRuleRowSearch(qd, rowCond)
		if err != nil {
			return nil, err
		}
		if !matched {
			return model.NewEmptyPageResult[*entity.PolicyRecord](), nil
		}
	}
	if keyword := condition.Keyword; keyword != "" {
		rowCond := model.NewCond().
			Eq("scope_type", condition.ScopeType).
			Eq("object_kind", condition.ObjectKind)
		matched, err := r.applyRuleRowSearch(qd, applyKeywordFilter(rowCond, keyword))
		if err != nil {
			return nil, err
		}
		if !matched {
			return model.NewEmptyPageResult[*entity.PolicyRecord](), nil
		}
	}
	return r.PageByCond(applyStatusFilter(qd, condition.Status), condition.PageParam)
}

// applyRuleRowSearch 按「组内任意一行命中」筛选规则：回查命中的行并转成代表行条件。
//
// 回查只为拿分组标识（及历史行的主键），只投这两列：一行策略带着 filter（最长 1000 字）与
// pattern/subject_ids/actions 多个 JSON/长文本列，命中行很多时整行回灌就是最贵的一段。
// 无组标识的历史行按自身主键命中；返回 false 表示没有任何命中行（调用方直接返回空页）。
func (r *policyRepoImpl) applyRuleRowSearch(qd *model.QueryCond, rowCond *model.QueryCond) (bool, error) {
	hits, err := r.SelectByCond(rowCond, "id", "scope_group")
	if err != nil {
		return false, err
	}
	groups := make([]string, 0, len(hits))
	legacyIds := make([]uint64, 0, len(hits))
	seen := make(map[string]bool, len(hits))
	for _, hit := range hits {
		if hit.ScopeGroup == "" {
			legacyIds = append(legacyIds, hit.Id)
			continue
		}
		if seen[hit.ScopeGroup] {
			continue
		}
		seen[hit.ScopeGroup] = true
		groups = append(groups, hit.ScopeGroup)
	}
	switch {
	case len(groups) > 0 && len(legacyIds) > 0:
		qd.And("(scope_group in ? or id in ?)", groups, legacyIds)
	case len(groups) > 0:
		qd.In("scope_group", groups)
	case len(legacyIds) > 0:
		qd.In("id", legacyIds)
	default:
		return false, nil
	}
	return true, nil
}

// applyKeywordFilter 关键词模糊匹配（模式列存结构化 JSON）。
//
// JSON 文本如下：{"column":"phone","table":"t_order"}，用户按「表.列」整体搜索时
// 两段值被 JSON 键隔开，单条 LIKE '%t_order.phone%' 不可能命中。因此含分隔符的关键词
// 拆段后逐段 AND LIKE（同一行同时包含两段即命中），单段保持原条件。
func applyKeywordFilter(cond *model.QueryCond, keyword string) *model.QueryCond {
	like := "%" + keyword + "%"
	segments := make([]string, 0, 2)
	for _, part := range strings.Split(keyword, ".") {
		if part = strings.TrimSpace(part); part != "" {
			segments = append(segments, part)
		}
	}
	if len(segments) <= 1 {
		return cond.And("(LOWER(pattern) LIKE LOWER(?) OR LOWER(remark) LIKE LOWER(?))", like, like)
	}
	parts := make([]string, 0, len(segments))
	args := make([]any, 0, len(segments)+1)
	args = append(args, like)
	for _, segment := range segments {
		parts = append(parts, "LOWER(pattern) LIKE LOWER(?)")
		args = append(args, "%"+segment+"%")
	}
	return cond.And("(LOWER(remark) LIKE LOWER(?) OR ("+strings.Join(parts, " and ")+"))", args...)
}

// ListByGroups 取若干分组的全部记录（按 id 升序，组内顺序稳定）
func (r *policyRepoImpl) ListByGroups(groups ...string) ([]*entity.PolicyRecord, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	return r.SelectByCond(model.NewCond().In("scope_group", groups).OrderByAsc("id"))
}

// DeleteByGroups 按分组删除整条规则
func (r *policyRepoImpl) DeleteByGroups(ctx context.Context, groups ...string) error {
	if len(groups) == 0 {
		return nil
	}
	return r.DeleteByCond(ctx, model.NewCond().In("scope_group", groups))
}

// ListByScope 某具体作用域下的某类策略（按 id 升序，保证列表稳定）
func (r *policyRepoImpl) ListByScope(scopeType int8, scopeRef, kind string) ([]*entity.PolicyRecord, error) {
	return r.SelectByCond(model.NewCond().
		Eq("scope_type", scopeType).
		Eq("scope_ref", scopeRef).
		Eq("object_kind", kind).
		OrderByAsc("id"))
}
