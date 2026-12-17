package sqlite

import (
	"fmt"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/pkg/logx"
)

// SqliteParser SQLite 解析器入口（实现 SQLParser 与可选能力接口）
type SqliteParser struct {
}

func (*SqliteParser) Parse(stmt string) (result sqlstmt.Stmt, err error) {
	defer func() {
		if e := recover(); e != nil {
			// panic不得静默吞掉：返回错误让调用方能感知解析失败
			logx.ErrorTrace("sqlite sql parser err: ", e)
			err = fmt.Errorf("sqlite sql parse failed: %v", e)
		}
	}()
	return newParser(stmt).Parse()
}

// RewritePagination SQLite 分页改写：LIMIT count OFFSET offset（仅 OFFSET 时用 LIMIT -1）
func (p *SqliteParser) RewritePagination(sql string, offset, limit int64) (string, error) {
	return sqlstmt.SqliteRewritePagination(sql, offset, limit, Config), nil
}

// ClassifyStmt 基于 AST 判定语句类型，通用逻辑（含 nil AST 兜底）收敛于 sqlstmt.ClassifyByParse
func (p *SqliteParser) ClassifyStmt(sql string) (sqlstmt.StmtType, error) {
	return sqlstmt.ClassifyByParse(p.Parse, sql)
}
