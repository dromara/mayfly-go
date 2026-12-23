package sqlexec

import (
	"context"
	"database/sql"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/logx"
)

// collectAuditRows 在事务内回查最多 sqlExecAuditRows 行旧值，供写前审计与回滚生成使用。
//
// 用 WalkQueryRows 遍历并计数截断，避免写死 MySQL/PG 的 LIMIT 语法（Oracle/DM/MSSQL
// 不识别会整条报错）；到达上限以 StopWalkQueryError 提前终止扫描并保留已采部分。
// 查询失败只记日志并返回 ok=false（仅用于记录旧值审计，不影响写操作执行）。
func collectAuditRows(ctx context.Context, dbConn *dbi.DbConn, tx *sql.Tx, selectSQL, logLabel string) (rows []map[string]any, ok bool) {
	rows = make([]map[string]any, 0, sqlExecAuditRows)
	if _, err := dbConn.WalkQueryRowsInTx(ctx, tx, selectSQL, func(row map[string]any, _ []*dbi.QueryColumn) error {
		rows = append(rows, row)
		if len(rows) >= sqlExecAuditRows {
			return dbi.NewStopWalkQueryError("reached the maximum number of audit rows")
		}
		return nil
	}); err != nil {
		logx.ErrorfContext(ctx, "%s - failed to query old values for audit: %s", logLabel, err.Error())
		return nil, false
	}
	return rows, true
}
