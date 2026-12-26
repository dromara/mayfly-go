package oracle

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

type OracleParser struct {
}

func (*OracleParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("oracle", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination Oracle 12c+ 分页改写：OFFSET-FETCH 语法
func (p *OracleParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.OracleRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *OracleParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
