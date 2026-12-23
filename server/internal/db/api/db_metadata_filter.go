package api

import (
	"strings"

	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

// filterVisibleObjects 按表级保护名单过滤元数据清单（表/视图等），返回仍有访问权的项。
//
// 表级保护是「拒绝访问」：名字若照常出现在清单与补全里，用户会写出必然被拒的语句。
// 与列级口径保持一致（c-metadata 已过滤无权列）；按小写匹配与 ACL 归一化口径对齐。
func filterVisibleObjects[T any](rc *req.Ctx, items []T, nameOf func(T) string) []T {
	if len(items) == 0 {
		return items
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, nameOf(item))
	}
	visible, err := sqlexec.GetTableAclGate().VisibleTables(rc.MetaCtx, getDbCode(rc), names)
	biz.ErrIsNil(err)
	if len(visible) == len(names) {
		return items
	}
	allowed := make(map[string]bool, len(visible))
	for _, name := range visible {
		allowed[strings.ToLower(name)] = true
	}
	kept := make([]T, 0, len(visible))
	for _, item := range items {
		if allowed[strings.ToLower(nameOf(item))] {
			kept = append(kept, item)
		}
	}
	return kept
}
