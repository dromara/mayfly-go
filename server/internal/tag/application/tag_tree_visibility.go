package application

import (
	"mayfly-go/internal/tag/domain/entity"
	"sort"
)

// minimalTagCodePaths 把账号授权路径收敛为互不覆盖的最小前缀集合：
// 被更短授权路径前缀覆盖的路径不增加任何可见节点（后代已被覆盖，祖先也在短路径的覆盖链上），
// 剔除后可减少可见性下推 SQL 的 OR 条件数量。
func minimalTagCodePaths(paths []string) []string {
	cleaned := make([]string, 0, len(paths))
	for _, path := range paths {
		if path != "" {
			cleaned = append(cleaned, path)
		}
	}
	sort.Slice(cleaned, func(i, j int) bool {
		if len(cleaned[i]) != len(cleaned[j]) {
			return len(cleaned[i]) < len(cleaned[j])
		}
		return cleaned[i] < cleaned[j]
	})
	kept := make([]string, 0, len(cleaned))
	for _, path := range cleaned {
		covered := false
		for _, prefix := range kept {
			if entity.CodePath(prefix).CanAccess(path) {
				covered = true
				break
			}
		}
		if !covered {
			kept = append(kept, path)
		}
	}
	sort.Strings(kept)
	return kept
}
