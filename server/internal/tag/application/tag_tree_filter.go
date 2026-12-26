package application

import (
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
)

// 标签路径过滤与资源类型链匹配：GetAccountTags 的纯函数核心（无状态、可单独单测）。

// filterCodePaths 根据账号拥有的标签路径以及指定的标签路径，过滤出符合查询条件的标签路径
func filterCodePaths(accountTagPaths []string, tagPaths []string) []string {
	queryPaths := collx.ArrayFilter(tagPaths, func(tagPath string) bool {
		for _, acPath := range accountTagPaths {
			// 查询条件： a/b/  有权的：a/  查询结果应该是: a/b/
			if entity.CodePath(acPath).CanAccess(tagPath) {
				return true
			}
		}
		return false
	})

	acPaths := collx.ArrayFilter(accountTagPaths, func(acPath string) bool {
		for _, tagPath := range tagPaths {
			// 查询条件： a/  有权的：a/b/  查询结果应该是: a/b/，如果以a/去查可能会查出无权的 a/c/相关联的数据
			if entity.CodePath(tagPath).CanAccess(acPath) {
				return true
			}
		}
		return false
	})

	return collx.ArrayDeduplicate(append(queryPaths, acPaths...))
}

// hasConflictPath 判断标签路径中是否存在冲突路径，如不能同时存在tag1/tag2/tag3  tag1/  tag1/tag2等，因为拥有父级标签则拥有所有子标签资源等信息
// 与路径顺序无关，任意两条路径存在祖先/后代(或重复)关系均判定为冲突
func hasConflictPath(codePaths []string) bool {
	if len(codePaths) == 0 {
		return false
	}
	for i, str := range codePaths {
		for j, other := range codePaths {
			if i == j {
				continue
			}
			if entity.CodePath(str).CanAccess(other) {
				return true
			}
		}
	}
	return false
}

// buildTypePathFilter 根据账号拥有的标签路径与待查询的资源类型路径，构建资源标签的 codePath 匹配模式
// （返回值为 SQL LIKE 模式，字面片段中的 _ % ! 已转义，% 通配符为有意保留）
// 返回值：
//   - codePathLikes: 资源标签codePath模糊匹配条件
//   - needFilter:    GetAllChildren模式下需对查询结果进行二次过滤的映射(实际匹配codePath -> 账号拥有的标签路径)
//   - appendTypes:   需要追加至查询条件中的资源类型(即各类型路径的最后一段类型)，GetAllChildren时为空
func buildTypePathFilter(accountTagPaths []string, typePaths []entity.TypePath, getAllChildren bool) ([]string, map[string][]string, []entity.TagType) {
	codePathLikes := make([]string, 0)
	needFilter := make(map[string][]string, 0)
	var appendTypes []entity.TagType

	for _, typePath := range typePaths {
		childOrderTypes := typePath.ToTagTypes()
		// 空类型链（如 type=0）不产生任何匹配条件：否则会拼出 0|%/ 这种恒不命中的模糊条件
		if len(childOrderTypes) == 0 || childOrderTypes[len(childOrderTypes)-1] <= 0 {
			continue
		}
		// 如果不是获取所有子节点，则需要追加Type进行过滤
		if !getAllChildren {
			appendTypes = append(appendTypes, childOrderTypes[len(childOrderTypes)-1])
		}

		// 资源类型模糊匹配，若childTypes = [machineType, authcertType]  => machineType|%/authcertType|%/
		// 标签加上路径即可过滤出需要的标签，-> tag1/tag2/machineType|%/authcertType|%/
		childOrderTypesMatch := strings.Join(collx.ArrayMap(childOrderTypes, func(tt entity.TagType) string {
			return cast.ToString(int8(tt)) + entity.CodePathResourceSeparator + "%"
		}), entity.CodePathSeparator) + entity.CodePathSeparator

		// 根据用户拥有的标签路径，赋值要过滤匹配的标签类型路径
		for _, accountTag := range accountTagPaths {
			accountTagCodePath := entity.CodePath(accountTag)
			// 标签路径，不包含资源段，如tag1/tag2/1|xxx => tag1/tag2/
			tagPath := accountTagCodePath.GetTag()
			// 账号路径中的字面片段必须转义，避免自定义凭证名/资源编码里的 _ % 变通配符串到兄弟分支
			safeAccountTag := entity.EscapeLikeLiteral(accountTag)
			// 纯纯的标签类型(不包含资源段)，则直接在该标签路径上补上对应的子资源类型匹配表达式
			if tagPath == accountTagCodePath {
				// 查询标签类型为标签时，特殊处理
				if len(childOrderTypes) == 1 && childOrderTypes[0] == entity.TagTypeTag {
					codePathLikes = append(codePathLikes, safeAccountTag)
					continue
				}

				// 纯标签可能还有其他子标签的纯标签，故需要多加一个匹配，如tagPath = tag1/，而系统还有 tag1/tag2/  tag1/tag2/tag3等，故需要多一个tag模糊匹配，即tag1/%/xxx
				codePathLikes = append(codePathLikes, safeAccountTag+childOrderTypesMatch, safeAccountTag+"%"+entity.CodePathSeparator+childOrderTypesMatch)
				continue
			}

			// 将用户有权限操作的标签如  tag1/tag2/type|code 替换为tag1/tag2/type|%，并与需要查询的资源类型进行匹配
			accountTagCodePathSections := accountTagCodePath.GetPathSections()
			for _, section := range accountTagCodePathSections {
				if section.Type == entity.TagTypeTag {
					continue
				}
				section.Code = "%"
			}

			// tag1/tag2/type1|%/type2|%/
			codePathLike := string(tagPath) + childOrderTypesMatch
			accountMatchPath := accountTagCodePathSections.ToCodePath()
			// 用户有权限操作该标签则直接添加即可
			if entity.CodePath(accountMatchPath).CanAccess(codePathLike) {
				codePathLikes = append(codePathLikes, safeAccountTag)
				continue
			}

			// 如用户分配了: "default/type1|code1/type2|code2/type3|code3/",即accountMathPath=default/type1|%/type2|%/type3/%/, 需要查询的codePathLike为: default/type1|%/type2|%/, 即用户分配的标签路径是查询的子节点。
			// 则codePathLike 使用default/type1|code1/type2|code2/去查
			if entity.CodePath(codePathLike).CanAccess(accountMatchPath) {
				actualMatchCodePath := accountTagCodePathSections[len(entity.CodePath(codePathLike).GetPathSections())-1].Path
				needFilter[actualMatchCodePath] = append(needFilter[actualMatchCodePath], accountTag)
				codePathLikes = append(codePathLikes, entity.EscapeLikeLiteral(actualMatchCodePath))
				continue
			}

			// 账号授权在资源层、且与查询类型链位置不齐（如只授权到指定库/指定机器凭证，却按单类型或另一条链查询）：
			// 先找类型链在账号资源段中连续出现的位置，回填该链末端节点（账号路径上的祖先或自身）；
			// 链未出现在账号路径上时（如按库类型查询只授权到实例/凭证的账号），按账号子树叠加类型链匹配更深节点
			if prefix := matchedChainPrefixPath(accountTagCodePathSections, childOrderTypes); prefix != "" {
				needFilter[prefix] = append(needFilter[prefix], accountTag)
				codePathLikes = append(codePathLikes, entity.EscapeLikeLiteral(prefix))
				continue
			}
			codePathLikes = append(codePathLikes, safeAccountTag+childOrderTypesMatch, safeAccountTag+"%"+entity.CodePathSeparator+childOrderTypesMatch)
		}
	}

	// 去重处理
	return collx.ArrayDeduplicate(codePathLikes), needFilter, appendTypes
}

// filterByNeedFilter 对查询结果按授权路径做二次过滤：
// 节点命中任一前缀键时，须位于该键对应任一授权路径及其后代；未命中任何键的节点保留。
// 多键命中时按「任一键放行」判定，避免依赖 map 遍历顺序造成结果不稳定。
func filterByNeedFilter(tags []*dto.SimpleTagTree, needFilter map[string][]string) []*dto.SimpleTagTree {
	if len(needFilter) == 0 {
		return tags
	}
	out := make([]*dto.SimpleTagTree, 0, len(tags))
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		matched := false
		allowed := false
		for prefix, accountTags := range needFilter {
			if !entity.CodePath(prefix).CanAccess(tag.CodePath) {
				continue
			}
			matched = true
			for _, accountTag := range accountTags {
				if entity.CodePath(accountTag).CanAccess(tag.CodePath) {
					allowed = true
					break
				}
			}
			if allowed {
				break
			}
		}
		if !matched || allowed {
			out = append(out, tag)
		}
	}
	return out
}

// matchedChainPrefixPath 在账号路径段中查找类型链连续出现的位置，返回链末段对应的累积路径；
// 未出现返回空串。用于资源层查询类型链与账号授权路径不对齐时定位链路末端的祖先/自身节点。
func matchedChainPrefixPath(sections entity.PathSections, chain []entity.TagType) string {
	if len(chain) == 0 {
		return ""
	}
	for end := len(chain); end <= len(sections); end++ {
		matched := true
		for j, tagType := range chain {
			if sections[end-len(chain)+j].Type != tagType {
				matched = false
				break
			}
		}
		if matched {
			return sections[end-1].Path
		}
	}
	return ""
}
