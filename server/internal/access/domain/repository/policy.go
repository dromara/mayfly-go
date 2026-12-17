package repository

import (
	"context"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

// Policy 对象级授权策略仓储。
//
// 判定路径按「作用域类型 + 对象种类 + 可能覆盖的作用域引用」取候选，其余维度
// （主体/动作/名字模式/效果）在裁决函数里纯内存比较：这些维度没有索引价值，放进 SQL
// 反而让同一套语义在 SQL 与 Go 里各写一遍。
type Policy interface {
	base.Repo[*entity.PolicyRecord]

	// ListByKind 取某作用域资源类型 + 对象种类下的全部策略（诊断面用，不按作用域预筛）
	ListByKind(scopeType int8, kind string) ([]*entity.PolicyRecord, error)
	// ListCandidates 取可能覆盖给定作用域引用的候选策略（判定路径用）。
	//
	// refs 必须来自 Scope.CoveringRefs()：它保证「scopeCovers 判为覆盖的引用都在集合内」，
	// 少一个就是漏判。refs 为空表示对象既无编码也无挂载路径，没有任何策略能覆盖它，
	// 实现应直接返回空集（与 scopeCovers 对空引用不成立的语义一致）。
	ListCandidates(scopeType int8, kind string, refs []string) ([]*entity.PolicyRecord, error)
	// ListByScope 取某个具体作用域（类型 + 引用）下的某类策略，供按资源查看/编辑配置
	ListByScope(scopeType int8, scopeRef, kind string) ([]*entity.PolicyRecord, error)
	// PageRules 配置面按「规则」分页：一个作用域分组只取代表行，因此 total/页大小都是用户
	// 看到的规则数，而不是同一条规则被拆成的记录行数。
	PageRules(condition *entity.PolicyQuery) (*model.PageResult[*entity.PolicyRecord], error)
	// ListByGroups 取若干分组的全部记录（列表页回灌整组作用域、编辑回显用）
	ListByGroups(groups ...string) ([]*entity.PolicyRecord, error)
	// DeleteByGroups 按分组删除整条规则（用户视角删的是「一条规则」而不是某个节点）
	DeleteByGroups(ctx context.Context, groups ...string) error
	// PageList 配置面按条件分页查询。
	//
	// 配置面不能拉全量：策略条数随资源与团队数增长，一次请求把整表拖回来既慢又会把
	// 「看得见的保护面」变成一个无底洞，按条件过滤 + 分页是配置面的基本要求。
	PageList(condition *entity.PolicyQuery) (*model.PageResult[*entity.PolicyRecord], error)
}
