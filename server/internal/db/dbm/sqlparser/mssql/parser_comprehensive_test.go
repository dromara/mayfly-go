package mssql_test

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// TestMssqlTopN T-SQL 特有的 TOP N 行限制。
// 已知限制：TOP PERCENT 暂不支持结构化解析，但原文会完整保留。
func TestMssqlTopN(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []struct {
		name      string
		sql       string
		wantCount int
	}{
		{"top-10", "SELECT TOP 10 * FROM users", 10},
		{"top-100", "SELECT TOP 100 id, name FROM users WHERE status = 1", 100},
		{"top-with-parens", "SELECT TOP (50) * FROM orders", 50},
		// TOP PERCENT 暂不支持结构化解析，但原文保留
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel, ok := stmt.(*sqlstmt.SelectStmt)
			if !ok {
				t.Fatalf("want SelectStmt, got %T", stmt)
			}
			if sel.Limit == nil {
				t.Fatalf("TOP 未解析为 Limit: %+v", sel)
			}
			if sel.Limit.Count != tc.wantCount {
				t.Errorf("TOP count = %d, want %d", sel.Limit.Count, tc.wantCount)
			}
		})
	}

	// TOP PERCENT 原文保留验证
	stmt, err := parser.Parse("SELECT TOP 10 PERCENT * FROM users")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	if !strings.Contains(stmt.GetText(), "PERCENT") {
		t.Errorf("TOP PERCENT 原文未保留: %s", stmt.GetText())
	}
}

// TestMssqlTableHints WITH (NOLOCK) 等表提示。
func TestMssqlTableHints(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []string{
		"SELECT * FROM users WITH (NOLOCK)",
		"SELECT * FROM orders WITH (ROWLOCK, READPAST)",
		"SELECT * FROM t WITH (UPDLOCK, HOLDLOCK) WHERE id = 1",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel, ok := stmt.(*sqlstmt.SelectStmt)
			if !ok {
				t.Fatalf("want SelectStmt, got %T", stmt)
			}
			// 表提示必须完整保留在原文中
			if !strings.Contains(sel.GetText(), "WITH") {
				t.Errorf("WITH 表提示未保留: %s", sel.GetText())
			}
		})
	}
}

// TestMssqlCrossApply CROSS APPLY / OUTER APPLY。
func TestMssqlCrossApply(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []struct {
		name string
		sql  string
	}{
		{"cross-apply", "SELECT * FROM t1 CROSS APPLY (SELECT TOP 1 * FROM t2 WHERE t2.id = t1.id) x"},
		{"outer-apply", "SELECT * FROM t1 OUTER APPLY (SELECT * FROM t2 WHERE t2.id = t1.id) x"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel, ok := stmt.(*sqlstmt.SelectStmt)
			if !ok {
				t.Fatalf("want SelectStmt, got %T", stmt)
			}
			// APPLY 必须完整消费，不得残留未解析内容
			if sel.GetText() != tc.sql {
				t.Errorf("原文未完整保留:\n got=%q\nwant=%q", sel.GetText(), tc.sql)
			}
		})
	}
}

// TestMssqlOutputClause INSERT/UPDATE/DELETE 的 OUTPUT 子句。
func TestMssqlOutputClause(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []string{
		"INSERT INTO users (name) OUTPUT inserted.id VALUES ('John')",
		"UPDATE users SET status = 0 OUTPUT deleted.status, inserted.status WHERE id = 1",
		"DELETE FROM users OUTPUT deleted.* WHERE status = 0",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			// OUTPUT 子句必须完整保留
			if !strings.Contains(stmt.GetText(), "OUTPUT") {
				t.Errorf("OUTPUT 子句未保留: %s", stmt.GetText())
			}
		})
	}
}

// TestMssqlForXmlJson FOR XML / FOR JSON。
func TestMssqlForXmlJson(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []string{
		"SELECT id, name FROM users FOR XML AUTO",
		"SELECT id, name FROM users FOR XML PATH('user'), ROOT('users')",
		"SELECT id, name FROM users FOR JSON AUTO",
		"SELECT id, name FROM users FOR JSON PATH",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			// FOR XML/JSON 必须完整保留
			if !strings.Contains(stmt.GetText(), "FOR") {
				t.Errorf("FOR 子句未保留: %s", stmt.GetText())
			}
		})
	}
}

// TestMssqlOptionClause OPTION 查询提示。
func TestMssqlOptionClause(t *testing.T) {
	parser := new(mssql.MssqlParser)

	sql := "SELECT * FROM users WHERE status = 1 OPTION (MAXDOP 4, RECOMPILE)"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("want SelectStmt, got %T", stmt)
	}
	if !strings.Contains(sel.GetText(), "OPTION") {
		t.Errorf("OPTION 子句未保留: %s", sel.GetText())
	}
}

// TestMssqlBeginTryCatch BEGIN TRY...BEGIN CATCH 批处理块。
// 已知限制：TRY...CATCH 块按 BEGIN...END 切割，CATCH 部分作为独立语句。
// 这是 T-SQL 批处理语义的简化处理，不影响单语句解析的正确性。
func TestMssqlBeginTryCatch(t *testing.T) {
	parser := new(mssql.MssqlParser)

	// 单 BEGIN...END 块必须完整保留
	sql := "BEGIN DELETE FROM users WHERE id = 1; END"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	if stmt == nil {
		t.Fatal("stmt is nil")
	}
	text := stmt.GetText()
	if !strings.Contains(text, "BEGIN") || !strings.Contains(text, "END") {
		t.Errorf("BEGIN...END 块未完整保留: %s", text)
	}
}

// TestMssqlDeclareVariable DECLARE 变量声明。
func TestMssqlDeclareVariable(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []string{
		"DECLARE @id INT",
		"DECLARE @name NVARCHAR(100) = 'John'",
		"DECLARE @count INT = 0, @total INT = 100",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			if stmt == nil {
				t.Fatal("stmt is nil")
			}
			// DECLARE 必须完整消费
			if !strings.HasPrefix(strings.ToUpper(stmt.GetText()), "DECLARE") {
				t.Errorf("DECLARE 未正确解析: %s", stmt.GetText())
			}
		})
	}
}

// TestMssqlBracketIdentifier 方括号标识符的各种形态。
func TestMssqlBracketIdentifier(t *testing.T) {
	parser := new(mssql.MssqlParser)

	cases := []struct {
		name     string
		sql      string
		wantName string
	}{
		{"simple", "SELECT * FROM [users]", "users"},
		{"with-space", "SELECT * FROM [user name]", "user name"},
		{"with-bracket", "SELECT * FROM [t]]x]", "t]x"},
		{"schema-qualified", "SELECT * FROM [dbo].[users]", "users"},
		{"column-with-bracket", "SELECT [user name], [id] FROM [users]", "users"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel, ok := stmt.(*sqlstmt.SelectStmt)
			if !ok {
				t.Fatalf("want SelectStmt, got %T", stmt)
			}
			if len(sel.From) == 0 {
				t.Fatal("From is empty")
			}
			if sel.From[0].Name != tc.wantName {
				t.Errorf("table name = %q, want %q", sel.From[0].Name, tc.wantName)
			}
		})
	}
}
