package sqlite_test

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// TestSqlitePragma PRAGMA 语句（SQLite 特有元信息命令）。
func TestSqlitePragma(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []string{
		"PRAGMA table_info(users)",
		"PRAGMA index_list(users)",
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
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
			// PRAGMA 必须完整保留
			if !strings.HasPrefix(strings.ToUpper(stmt.GetText()), "PRAGMA") {
				t.Errorf("PRAGMA 未正确解析: %s", stmt.GetText())
			}
		})
	}
}

// TestSqliteInsertOrConflict INSERT OR REPLACE/IGNORE/ABORT/ROLLBACK/FAIL。
func TestSqliteInsertOrConflict(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []struct {
		name string
		sql  string
	}{
		{"or-replace", "INSERT OR REPLACE INTO users (id, name) VALUES (1, 'John')"},
		{"or-ignore", "INSERT OR IGNORE INTO users (id, name) VALUES (1, 'John')"},
		{"or-abort", "INSERT OR ABORT INTO users (id, name) VALUES (1, 'John')"},
		{"or-rollback", "INSERT OR ROLLBACK INTO users (id, name) VALUES (1, 'John')"},
		{"or-fail", "INSERT OR FAIL INTO users (id, name) VALUES (1, 'John')"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			ins, ok := stmt.(*sqlstmt.InsertStmt)
			if !ok {
				t.Fatalf("want InsertStmt, got %T", stmt)
			}
			// 冲突形态必须标记
			if !ins.HasConflictClause {
				t.Errorf("冲突形态未标记: %+v", ins)
			}
			// 原文必须完整保留
			if ins.GetText() != tc.sql {
				t.Errorf("原文未完整保留:\n got=%q\nwant=%q", ins.GetText(), tc.sql)
			}
		})
	}
}

// TestSqliteOnConflict ON CONFLICT 子句（UPSERT 形态）。
func TestSqliteOnConflict(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []string{
		"INSERT INTO users (id, name) VALUES (1, 'John') ON CONFLICT DO NOTHING",
		"INSERT INTO users (id, name) VALUES (1, 'John') ON CONFLICT (id) DO UPDATE SET name = excluded.name",
		"INSERT INTO users (id, name) VALUES (1, 'John') ON CONFLICT (id) WHERE active = 1 DO UPDATE SET name = excluded.name",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			ins, ok := stmt.(*sqlstmt.InsertStmt)
			if !ok {
				t.Fatalf("want InsertStmt, got %T", stmt)
			}
			// ON CONFLICT 必须标记
			if !ins.HasConflictClause {
				t.Errorf("ON CONFLICT 未标记: %+v", ins)
			}
			// 原文必须完整保留
			if ins.GetText() != sql {
				t.Errorf("原文未完整保留:\n got=%q\nwant=%q", ins.GetText(), sql)
			}
		})
	}
}

// TestSqliteAutoincrement AUTOINCREMENT 关键字。
func TestSqliteAutoincrement(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	sql := "CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	ddl, ok := stmt.(*sqlstmt.DdlStmt)
	if !ok {
		t.Fatalf("want DdlStmt, got %T", stmt)
	}
	if !strings.Contains(ddl.GetText(), "AUTOINCREMENT") {
		t.Errorf("AUTOINCREMENT 未保留: %s", ddl.GetText())
	}
}

// TestSqliteWithoutRowid WITHOUT ROWID 表选项。
func TestSqliteWithoutRowid(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	sql := "CREATE TABLE users (id TEXT PRIMARY KEY, name TEXT) WITHOUT ROWID"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	ddl, ok := stmt.(*sqlstmt.DdlStmt)
	if !ok {
		t.Fatalf("want DdlStmt, got %T", stmt)
	}
	if !strings.Contains(ddl.GetText(), "WITHOUT ROWID") {
		t.Errorf("WITHOUT ROWID 未保留: %s", ddl.GetText())
	}
}

// TestSqliteGlobOperator GLOB 运算符（SQLite 特有模式匹配）。
func TestSqliteGlobOperator(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	sql := "SELECT * FROM users WHERE name GLOB 'J*'"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("want SelectStmt, got %T", stmt)
	}
	if sel.Where == nil || !strings.Contains(sel.Where.Text, "GLOB") {
		t.Errorf("GLOB 运算符未保留: %+v", sel.Where)
	}
}

// TestSqliteConcatOperator || 字符串拼接运算符。
func TestSqliteConcatOperator(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	sql := "SELECT first_name || ' ' || last_name AS full_name FROM users"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("want SelectStmt, got %T", stmt)
	}
	// || 必须完整保留
	if !strings.Contains(sel.GetText(), "||") {
		t.Errorf("|| 拼接运算符未保留: %s", sel.GetText())
	}
}

// TestSqliteQuoteStyles SQLite 支持的多种引用符。
func TestSqliteQuoteStyles(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []struct {
		name     string
		sql      string
		wantName string
	}{
		{"double-quote", `SELECT * FROM "users"`, "users"},
		{"backtick", "SELECT * FROM `users`", "users"},
		{"bracket", "SELECT * FROM [users]", "users"},
		{"mixed", `SELECT "id", ` + "`name`" + `, [age] FROM ` + "`users`", "users"},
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
			if len(sel.From) == 0 || sel.From[0].Name != tc.wantName {
				t.Errorf("table name = %v, want %q", sel.From, tc.wantName)
			}
		})
	}
}

// TestSqliteUpdateDeleteLimit UPDATE/DELETE 带 LIMIT（SQLite 特有）。
func TestSqliteUpdateDeleteLimit(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []struct {
		name      string
		sql       string
		wantCount int
	}{
		{"update-limit", "UPDATE users SET status = 0 WHERE status = 1 LIMIT 10", 10},
		{"delete-limit", "DELETE FROM users WHERE status = 0 LIMIT 100", 100},
		{"update-order-limit", "UPDATE users SET status = 0 ORDER BY id LIMIT 5", 5},
		{"delete-order-limit", "DELETE FROM users ORDER BY id LIMIT 50", 50},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			// LIMIT 必须被结构化捕获
			switch s := stmt.(type) {
			case *sqlstmt.UpdateStmt:
				if s.Limit == nil || s.Limit.Count != tc.wantCount {
					t.Errorf("UPDATE Limit = %+v, want %d", s.Limit, tc.wantCount)
				}
			case *sqlstmt.DeleteStmt:
				if s.Limit == nil || s.Limit.Count != tc.wantCount {
					t.Errorf("DELETE Limit = %+v, want %d", s.Limit, tc.wantCount)
				}
			default:
				t.Fatalf("want UpdateStmt or DeleteStmt, got %T", stmt)
			}
		})
	}
}

// TestSqliteJoinUsing JOIN ... USING 语法。
func TestSqliteJoinUsing(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	sql := "SELECT * FROM t1 JOIN t2 USING (id, name)"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("want SelectStmt, got %T", stmt)
	}
	if len(sel.Joins) == 0 {
		t.Fatal("no joins parsed")
	}
	// USING 必须完整保留
	if !strings.Contains(sel.GetText(), "USING") {
		t.Errorf("USING 未保留: %s", sel.GetText())
	}
}

// TestSqliteReturning RETURNING 子句（SQLite 3.35+）。
func TestSqliteReturning(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []string{
		"INSERT INTO users (name) VALUES ('John') RETURNING id",
		"UPDATE users SET status = 0 WHERE id = 1 RETURNING *",
		"DELETE FROM users WHERE status = 0 RETURNING id, name",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			// RETURNING 必须完整保留
			if !strings.Contains(stmt.GetText(), "RETURNING") {
				t.Errorf("RETURNING 未保留: %s", stmt.GetText())
			}
		})
	}
}

// TestSqliteCommonTableExpression WITH 子句（CTE）。
func TestSqliteCommonTableExpression(t *testing.T) {
	parser := new(sqlite.SqliteParser)

	cases := []string{
		"WITH cte AS (SELECT * FROM users) SELECT * FROM cte",
		"WITH RECURSIVE cte AS (SELECT 1 UNION ALL SELECT n+1 FROM cte WHERE n < 10) SELECT * FROM cte",
	}

	for _, sql := range cases {
		t.Run(sql, func(t *testing.T) {
			stmt, err := parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			// WITH 必须完整保留
			if !strings.HasPrefix(strings.ToUpper(stmt.GetText()), "WITH") {
				t.Errorf("WITH 未正确解析: %s", stmt.GetText())
			}
		})
	}
}
