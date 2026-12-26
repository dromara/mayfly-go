package persistence

import (
	"context"
	"strings"

	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type tagTreeRepoImpl struct {
	base.RepoImpl[*entity.TagTree]
}

var _ repository.TagTree = (*tagTreeRepoImpl)(nil)

func newTagTreeRepo() repository.TagTree {
	return &tagTreeRepoImpl{}
}

func (p *tagTreeRepoImpl) SelectByCondition(ctx context.Context, condition *entity.TagTreeQuery, toEntity any) error {
	return p.SelectByCondToAny(ctx, p.buildQueryCond(condition), toEntity)
}

func (p *tagTreeRepoImpl) buildQueryCond(condition *entity.TagTreeQuery) *model.QueryCond {
	cond := model.NewCond().Like("name", condition.Name).
		Eq("id", condition.Id).
		In("id", condition.Ids).
		In("code", lowerStrings(condition.Codes)).
		In("code_path", lowerStrings(condition.CodePaths)).
		In("type", condition.Types).
		OrderByAsc("type").OrderByAsc("code_path")

	patterns := make([]string, 0, len(condition.CodePathLikes)+len(condition.CodePathPrefixes))
	for _, like := range condition.CodePathLikes {
		if like == "" {
			continue
		}
		patterns = append(patterns, strings.ToLower(like)+"%")
	}
	for _, prefix := range condition.CodePathPrefixes {
		if prefix == "" {
			continue
		}
		patterns = append(patterns, entity.CodePathPrefixPattern(prefix))
	}
	if len(patterns) > 0 {
		parts := make([]string, len(patterns))
		params := make([]any, len(patterns))
		for i, pattern := range patterns {
			parts[i] = entity.CodePathPrefixLikeExpr
			params[i] = pattern
		}
		cond.And("("+strings.Join(parts, " OR ")+")", params...)
	}
	if len(condition.VisibleChainPaths) > 0 {
		addVisibleChainCond(cond, condition.VisibleChainPaths)
	}

	return cond
}

// addVisibleChainCond 把「节点位于账号授权路径链上」下推为 SQL 条件：
// 授权路径后代（前缀匹配）或授权路径祖先（精确匹配路径）。
func addVisibleChainCond(cond *model.QueryCond, chainPaths []string) {
	parts := make([]string, 0, len(chainPaths)+1)
	params := make([]any, 0, len(chainPaths)*2)
	for _, path := range chainPaths {
		if path == "" {
			continue
		}
		parts = append(parts, entity.CodePathPrefixLikeExpr)
		params = append(params, entity.CodePathPrefixPattern(path))
	}
	seen := make(map[string]struct{})
	ancestors := make([]string, 0)
	for _, path := range chainPaths {
		sections := entity.CodePath(path).GetPathSections()
		// 末段是授权路径自身，已由前缀匹配覆盖，只需补齐其上的祖先节点
		for i := 0; i < len(sections)-1; i++ {
			ancestor := strings.ToLower(sections[i].Path)
			if _, ok := seen[ancestor]; ok {
				continue
			}
			seen[ancestor] = struct{}{}
			ancestors = append(ancestors, ancestor)
		}
	}
	if len(ancestors) > 0 {
		placeholders := make([]string, len(ancestors))
		for i, ancestor := range ancestors {
			placeholders[i] = "?"
			params = append(params, ancestor)
		}
		parts = append(parts, "code_path IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(parts) == 0 {
		return
	}
	cond.And("("+strings.Join(parts, " OR ")+")", params...)
}

// lowerStrings 把查询侧的身份码输入归一为小写，与库内小写规范形态一致
func lowerStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = strings.ToLower(value)
	}
	return out
}
