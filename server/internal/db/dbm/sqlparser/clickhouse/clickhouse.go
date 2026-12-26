package clickhouse

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// ClickhouseParser ClickHouse 解析器入口（实现 SQLParser 与可选能力接口）
type ClickhouseParser struct {
}

func (*ClickhouseParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("clickhouse", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination ClickHouse 分页改写：LIMIT count OFFSET offset
func (p *ClickhouseParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.DefaultRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *ClickhouseParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
