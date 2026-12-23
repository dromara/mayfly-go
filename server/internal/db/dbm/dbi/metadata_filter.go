package dbi

import "strings"

// filterTablesByLike 不区分大小写的表名子串过滤（like 为空则不过滤）；先跳过 offset 条命中，再按 limit>0 截断。
// MetadataReader.SearchTables 的无下推回退路径复用；空 like + limit 即「限量探测」。
func filterTablesByLike(tables []Table, like string, limit int, offset int) []Table {
	pattern := strings.ToLower(like)
	out := make([]Table, 0, 16)
	skipped := 0
	for _, t := range tables {
		if pattern == "" || strings.Contains(strings.ToLower(t.TableName), pattern) {
			if skipped < offset {
				skipped++
				continue
			}
			out = append(out, t)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}
