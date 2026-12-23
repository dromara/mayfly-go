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

// PolicyColumnMasker 对象级列策略的按名判定（可选能力位）。
//
// 独立成小接口而不是给 TableAclGate 加方法：后者被大量测试替身实现，加一个方法会逼所有替身
// 跟着改（ISP）；未提供该能力的实现与「没有任何策略」等价。
type PolicyColumnMasker interface {
	DeniedPolicyColumns(ctx context.Context, dbCode string, columns []string) (map[string]struct{}, error)
}

// RowsAcl 一次结果集的列级处置计划：判定一次（作用域与断言共用 aclScopeFor，含视图展开），
// 逐批或逐行应用。零值/未配置规则的计划退化为「什么都不做」
type RowsAcl struct {
	acl    TableAclGate
	dbCode string
	// trimTables 参与「裁掉无权列」的表清单；nil = 本出口不裁列（产物出口）
	trimTables []string
	// masker 对象级列策略的按名判定（可选能力）：交互出口的可见表已由 TrimDeniedColumns 裁掉，
	// 这里主要是给产物出口与盲区兜底——策略保护列在导出里不应明文出现，而产物又不能裁列。
	masker PolicyColumnMasker
	// policyMask 按结果列名算出的策略拒绝集，每次结果集只算一次
	policyMask       map[string]struct{}
	policyMaskLoaded bool
	// skipPolicyMask 交互出口的可解析语句由 TrimDeniedColumns 统一裁列（已含策略），
	// 不需要再按名算一次；产物出口（不裁列）与盲区（无表归属）才需要这层遮盖
	skipPolicyMask bool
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
	scope, err := d.aclScopeFor(ctx, conn, sql, stmt)
	if err != nil {
		return nil, err
	}
	plan := &RowsAcl{acl: d.tableAcl, dbCode: conn.Info.DbCode}
	if masker, ok := d.tableAcl.(PolicyColumnMasker); ok {
		plan.masker = masker
	}
	if trim {
		plan.trimTables = trimTablesFor(stmt, scope.Tables)
	}
	// 可解析且不涉视图的交互语句：裁剪/断言已含策略（TrimDeniedColumns 与 AssertColumnsAllowed），
	// 不必再按名算一遍；涉视图时视图列名可能与底层列不同名，始终保留按名遮盖兜底
	plan.skipPolicyMask = trim && scope.Resolvable && !scope.HasView
	return plan, nil
}

// trimTablesFor 结果集裁剪需要参与比对（按整条语句表清单兜底）的表清单。
//
// 显式列投影（无 *）的语句在 AssertColumnsAllowed 阶段已按列归属逐列判过并拒绝了无权列；
// 此处若再拿整条语句的表清单去裁结果列名，多表 JOIN 下会把「来自其它表的同名列」
// 一并裁掉（显式要的列静默消失）。因此只有 `*`（含 t.*，列归属要到执行后展开才可知）
// 或非 SELECT 语句才需要结果集裁剪。
func trimTablesFor(stmt sqlstmt.Stmt, tables []string) []string {
	selectStmt, ok := stmt.(*sqlstmt.SelectStmt)
	if ok && selectStmt != nil && !selectHasStar(selectStmt) {
		return nil
	}
	return tables
}

// Apply 逐批应用（批量结果）：裁掉可见表的无权列，再遮盖盲区列的值。
// 空 trimTables 的裁剪语义就是「不裁」（见 TrimDeniedColumns），产物计划因此天然只做遮盖
func (a *RowsAcl) Apply(ctx context.Context, cols []*dbi.QueryColumn, rows []map[string]any) ([]*dbi.QueryColumn, []map[string]any, error) {
	if a == nil || a.acl == nil {
		return cols, rows, nil
	}
	if err := a.loadPolicyMask(ctx, cols); err != nil {
		return nil, nil, err
	}
	trimmed, trimmedRows, err := a.acl.TrimDeniedColumns(ctx, a.dbCode, a.trimTables, cols, rows)
	if err != nil {
		return nil, nil, err
	}
	for _, row := range trimmedRows {
		maskRowByDeniedNames(row, trimmed, a.policyMask)
	}
	return trimmed, trimmedRows, nil
}

// ApplyRow 流式逐行应用：只做盲区与策略列遮盖，不裁列。
// 流式出口的列集在写表头时已定，逐行删键只会写出空列——正是产物分治要避免的「静默缺列」
func (a *RowsAcl) ApplyRow(ctx context.Context, row map[string]any, cols []*dbi.QueryColumn) error {
	if a == nil {
		return nil
	}
	if err := a.loadPolicyMask(ctx, cols); err != nil {
		// 判不出来不能继续写：产物一旦落盘，事后无法约束已经出去的内容
		return err
	}
	maskRowByDeniedNames(row, cols, a.policyMask)
	return nil
}

// loadPolicyMask 按结果列名取对象级列策略的拒绝集，每个结果集只算一次。
// 失败必须上抛：策略读不出来时把值原样交付，等于一次数据库抖动就把保护放掉了。
func (a *RowsAcl) loadPolicyMask(ctx context.Context, cols []*dbi.QueryColumn) error {
	if a == nil || a.policyMaskLoaded || a.skipPolicyMask {
		return nil
	}
	if a.masker == nil || a.dbCode == "" || len(cols) == 0 {
		a.policyMaskLoaded = true
		return nil
	}
	names := make([]string, 0, len(cols))
	for _, col := range cols {
		if col != nil {
			names = append(names, col.Name)
		}
	}
	denied, err := a.masker.DeniedPolicyColumns(ctx, a.dbCode, names)
	if err != nil {
		// 不标记已加载：失败必须持续上抛，不能因为第一次失败就把后续行当「无策略」放行
		return err
	}
	a.policyMask = denied
	a.policyMaskLoaded = true
	return nil
}
