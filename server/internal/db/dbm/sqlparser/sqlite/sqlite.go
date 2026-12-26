package sqlite

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// SqliteParser SQLite 解析器入口（实现 SQLParser 与可选能力接口）
type SqliteParser struct {
}

func (*SqliteParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("sqlite", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination SQLite 分页改写：LIMIT count OFFSET offset（仅 OFFSET 时用 LIMIT -1）
func (p *SqliteParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.SqliteRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *SqliteParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
