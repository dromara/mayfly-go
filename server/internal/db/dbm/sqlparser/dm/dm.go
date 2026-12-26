package dm

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

type DmParser struct {
}

func (*DmParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("dm", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination 达梦分页改写：与 Oracle 12c+ 兼容，使用 OFFSET-FETCH 语法
func (p *DmParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.OracleRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *DmParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
