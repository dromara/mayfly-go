package migrations

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMigrationDDLGoesThroughDialectHelpers 守卫迁移实现不得直接调用 Migrator().HasColumn /
// DropColumn / RenameColumn：glebarez/sqlite 的三个实现在迁移依赖的场景都有缺陷——
// HasColumn 按建表 SQL 子串模糊匹配、DropColumn 对表名字符串 panic 且按模型重建表会丢整表索引、
// RenameColumn 不支持；MySQL 5.7/MariaDB 也不支持 RENAME COLUMN。
// 三者必须经 migrationx.ColumnExists / ModelHasColumn / DropColumn / RenameColumn 收口。
//
// 不扫描 migrationx（封装自身实现）与 _test.go（断言需要校验迁移后物理列）。
func TestMigrationDDLGoesThroughDialectHelpers(t *testing.T) {
	dirs := []string{"initdb", "v1_9", "v1_10", "v1_11", "v1_12", "v1_13"}
	forbidden := map[string]bool{"HasColumn": true, "DropColumn": true, "RenameColumn": true}
	fset := token.NewFileSet()
	scanned := 0

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			filePath := filepath.Join(dir, name)
			f, err := parser.ParseFile(fset, filePath, nil, parser.SkipObjectResolution)
			require.NoError(t, err)
			scanned++

			// 登记 file 内经 `migrator := tx.Migrator()` 得到的变量，`.HasColumn` 变量调用同样要拦
			migratorVars := map[string]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				assign, ok := n.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for i, rhs := range assign.Rhs {
					call, ok := rhs.(*ast.CallExpr)
					if !ok {
						continue
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Migrator" || i >= len(assign.Lhs) {
						continue
					}
					if id, ok := assign.Lhs[i].(*ast.Ident); ok {
						migratorVars[id.Name] = true
					}
				}
				return true
			})

			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !forbidden[sel.Sel.Name] {
					return true
				}
				direct := false
				if inner, ok := sel.X.(*ast.CallExpr); ok {
					if innerSel, ok := inner.Fun.(*ast.SelectorExpr); ok && innerSel.Sel.Name == "Migrator" {
						direct = true
					}
				}
				if id, ok := sel.X.(*ast.Ident); ok && migratorVars[id.Name] {
					direct = true
				}
				if direct {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d 直接调用 %s 在 SQLite/MySQL 5.7 上有缺陷，请改用 migrationx 跨方言辅助函数",
						filePath, pos.Line, sel.Sel.Name)
				}
				return true
			})
		}
	}
	require.Greater(t, scanned, 5, "迁移实现文件扫描结果异常偏少，守卫口径可能已失效")
}
