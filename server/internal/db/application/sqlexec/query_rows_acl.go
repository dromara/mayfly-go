package sqlexec

// 结果集出口的列级权限兜底：语句级判定决定「这条语句能不能跑」，这里决定「拿到的列该不该给」。
//
// 为什么抽成「一次判定、多处应用」的计划：把查询行交给调用方的出口有三个——交互执行
// （doQuery）、查询导出、AI DbQueryData——每个出口都要做同一套「可见表裁掉无权列 +
// 表引用不可静态确定时按列名遮盖盲区列」。此前 doQuery 与导出各接一份，AI 出口漏接：
// 同一条语句在编辑器里被遮成 ******、在 AI 对话里明文。这类漏接不报错、只泄露，
// 所以判定逻辑必须只有一份，新增出口拿计划 Apply 一次即可（开闭）。
//
// 出口分治仍然成立（见 column_acl.go 顶部）：交互出口裁掉无权列；产物出口不裁列
// （少一列比报错更危险），只对盲区做值遮盖，可见表的无权列由 AssertExportAllowed
// 整条拒绝挡在产物外。

import (
	"context"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// RowsAcl 一次结果集的列级处置计划：判定一次（作用域与断言共用 aclScopeFor，含视图展开），
// 逐批或逐行应用。零值/未配置规则的计划退化为「什么都不做」
type RowsAcl struct {
	acl  TableAcl
	dbId uint64
	// trimTables 参与「裁掉无权列」的表清单；nil = 本出口不裁列（产物出口）
	trimTables []string
	// maskNames 非空 = 表引用不可静态确定：盲区列按列名遮盖值、保留列
	maskNames map[string]struct{}
}

// InteractiveRowsAcl 交互出口（结果集回给前端或 Agent）的计划：
// 可见表的无权列裁掉，盲区列按列名遮盖。任何交付查询行的出口都必须经它处理后再交付
func (d *DbSQLExecAppImpl) InteractiveRowsAcl(ctx context.Context, conn *dbi.DbConn, sql string, stmt sqlstmt.Stmt) (*RowsAcl, error) {
	return d.rowsAclFor(ctx, conn, sql, stmt, true)
}

// productRowsAcl 产物出口（查询导出）的计划：只遮盖不裁剪。
//
// 产物缺列时用户看不出异常、也无从追溯是哪次导出少的，所以可见表的无权列走
// AssertExportAllowed 的整条拒绝，不在结果层动手脚；盲区列仍必须遮盖——
// 「不可解析语句放行」是既定决策，但放行不等于允许明文进产物
func (d *DbSQLExecAppImpl) productRowsAcl(ctx context.Context, conn *dbi.DbConn, sql string, stmt sqlstmt.Stmt) (*RowsAcl, error) {
	return d.rowsAclFor(ctx, conn, sql, stmt, false)
}

func (d *DbSQLExecAppImpl) rowsAclFor(ctx context.Context, conn *dbi.DbConn, sql string, stmt sqlstmt.Stmt, trim bool) (*RowsAcl, error) {
	if d.tableAcl == nil || conn == nil || conn.Info == nil {
		return &RowsAcl{}, nil
	}
	// 与断言同一份作用域（含视图展开）：任何第二处自算清单都会出现
	// 「判定展开了视图、遮盖没展开」的偏差（视图里的被保护列原样漏出）
	tables, resolvable := d.aclScopeFor(ctx, conn, sql, stmt)
	plan := &RowsAcl{acl: d.tableAcl, dbId: conn.Info.Id}
	if trim {
		plan.trimTables = tables
	}
	if !resolvable {
		// 盲区列无从归属来源表，只能按该库全部受保护列名撞名遮盖
		// （DeniedColumns 空表清单 = 整库判定）。撞名的无关列会被误遮：
		// 过遮可由用户反馈发现，泄露不可逆
		denied, err := d.tableAcl.DeniedColumns(ctx, conn.Info.Id, nil)
		if err != nil {
			// 规则读不出来不能当成「没有规则」：那正是权限被摘掉的路径
			return nil, err
		}
		plan.maskNames = denied
	}
	return plan, nil
}

// Apply 逐批应用（批量结果）：裁掉可见表的无权列，再遮盖盲区列的值。
// 空 trimTables 的裁剪语义就是「不裁」（见 TrimDeniedColumns），产物计划因此天然只做遮盖
func (a *RowsAcl) Apply(ctx context.Context, cols []*dbi.QueryColumn, rows []map[string]any) ([]*dbi.QueryColumn, []map[string]any, error) {
	if a == nil || a.acl == nil {
		return cols, rows, nil
	}
	trimmed, trimmedRows, err := a.acl.TrimDeniedColumns(ctx, a.dbId, a.trimTables, cols, rows)
	if err != nil {
		return nil, nil, err
	}
	for _, row := range trimmedRows {
		maskRowByDeniedNames(row, trimmed, a.maskNames)
	}
	return trimmed, trimmedRows, nil
}

// ApplyRow 流式逐行应用：只做盲区遮盖，不裁列。
// 流式出口的列集在写表头时已定，逐行删键只会写出空列——正是产物分治要避免的「静默缺列」
func (a *RowsAcl) ApplyRow(row map[string]any, cols []*dbi.QueryColumn) {
	if a == nil {
		return
	}
	maskRowByDeniedNames(row, cols, a.maskNames)
}
