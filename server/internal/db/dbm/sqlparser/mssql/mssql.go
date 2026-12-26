package mssql

import (
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// MssqlParser SQL Server 解析器入口。
//
// 语法骨架与各方言共用 base（见 parser.go），本包装只提供 SQL Server 特有的能力面：
// 分页改写用 OFFSET-FETCH 语法，词法能力表（方括号标识符、BEGIN..END 块感知）见 config.go。
type MssqlParser struct {
}

func (*MssqlParser) Parse(stmt string) (sqlstmt.Stmt, error) {
	return sqlstmt.ParseSafely("mssql", parseStmt, stmt)
}

func parseStmt(sql string) (sqlstmt.Stmt, error) {
	return newParser(sql).Parse()
}

// RewritePagination SQL Server 分页改写：OFFSET-FETCH 语法（要求顶层 ORDER BY，缺失时补占位排序）
func (p *MssqlParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.MssqlRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *MssqlParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
