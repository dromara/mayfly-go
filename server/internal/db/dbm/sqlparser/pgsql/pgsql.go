package pgsql

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

type PgsqlParser struct {
}

func (*PgsqlParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("postgres", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination PostgreSQL 分页改写：LIMIT count OFFSET offset（仅 OFFSET 时用纯 OFFSET）
func (p *PgsqlParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.PgsqlRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *PgsqlParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
