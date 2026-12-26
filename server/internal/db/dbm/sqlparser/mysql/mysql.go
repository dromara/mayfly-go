package mysql

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

type MysqlParser struct {
}

func (*MysqlParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("mysql", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination MySQL 分页改写：LIMIT count OFFSET offset（仅 OFFSET 时以最大 LIMIT 占位）
func (p *MysqlParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.MysqlRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *MysqlParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
