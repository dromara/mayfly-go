package base

import "mayfly-go/internal/db/dbm/sqlparser/sqlstmt"

// ParseWith 解析单条 SQL 语句的公共入口：跳过分号，空语句返回 nil，其余交 dispatch 分发。
func (l *Lexer) ParseWith(dispatch func() sqlstmt.Stmt) (sqlstmt.Stmt, error) {
	l.SkipSemicolons()
	if l.Current().IsEOF() {
		return nil, nil
	}
	return dispatch(), nil
}
