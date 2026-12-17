package clickhouse_test

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser/clickhouse"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// TestClickhouseFinal FINAL 修饰符（ClickHouse 合并引擎特有）。
func TestClickhouseFinal(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT * FROM users FINAL",
		"SELECT * FROM users FINAL WHERE status = 1",
		"SELECT id, name FROM orders FINAL ORDER BY id",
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
			// FINAL 必须完整保留
			if !strings.Contains(sel.GetText(), "FINAL") {
				t.Errorf("FINAL 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhouseSample SAMPLE 采样。
func TestClickhouseSample(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT * FROM users SAMPLE 0.1",
		"SELECT * FROM users SAMPLE 1000",
		"SELECT * FROM users SAMPLE 0.1 WHERE status = 1",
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
			// SAMPLE 必须完整保留
			if !strings.Contains(sel.GetText(), "SAMPLE") {
				t.Errorf("SAMPLE 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhousePrewhere PREWHERE 子句（ClickHouse 特有优化）。
func TestClickhousePrewhere(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT * FROM users PREWHERE status = 1",
		"SELECT * FROM users PREWHERE status = 1 WHERE name LIKE 'J%'",
		"SELECT id, name FROM orders PREWHERE created_at > '2024-01-01' AND status = 'pending'",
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
			// PREWHERE 必须完整保留
			if !strings.Contains(sel.GetText(), "PREWHERE") {
				t.Errorf("PREWHERE 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhouseSettings SETTINGS 子句。
func TestClickhouseSettings(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT * FROM users SETTINGS max_threads = 4",
		"SELECT * FROM users WHERE status = 1 SETTINGS max_block_size = 65505, read_overflow_mode = 'throw'",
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
			// SETTINGS 必须完整保留
			if !strings.Contains(sel.GetText(), "SETTINGS") {
				t.Errorf("SETTINGS 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhouseArrayJoin ARRAY JOIN。
func TestClickhouseArrayJoin(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT arr FROM t ARRAY JOIN arr",
		"SELECT x, y FROM t ARRAY JOIN x, y",
		"SELECT * FROM t LEFT ARRAY JOIN arr",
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
			// ARRAY JOIN 必须完整保留
			if !strings.Contains(sel.GetText(), "ARRAY JOIN") {
				t.Errorf("ARRAY JOIN 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhouseGlobalJoin GLOBAL JOIN（分布式查询）。
func TestClickhouseGlobalJoin(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT * FROM t1 GLOBAL JOIN t2 ON t1.id = t2.id",
		"SELECT * FROM t1 GLOBAL LEFT JOIN t2 USING (id)",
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
			// GLOBAL JOIN 必须完整保留
			if !strings.Contains(sel.GetText(), "GLOBAL") {
				t.Errorf("GLOBAL 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhouseJoinOn JOIN ... ON（ClickHouse 支持 ON 而非仅 USING）。
func TestClickhouseJoinOn(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	sql := "SELECT * FROM t1 JOIN t2 ON t1.id = t2.id AND t1.name = t2.name"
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
	// JOIN ON 必须完整保留
	if !strings.Contains(sel.GetText(), "ON") {
		t.Errorf("JOIN ON 未保留: %s", sel.GetText())
	}
}

// TestClickhouseFormat FORMAT 子句。
func TestClickhouseFormat(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"SELECT * FROM users FORMAT JSON",
		"SELECT * FROM users FORMAT CSV",
		"SELECT * FROM users FORMAT TabSeparated",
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
			// FORMAT 必须完整保留
			if !strings.Contains(sel.GetText(), "FORMAT") {
				t.Errorf("FORMAT 未保留: %s", sel.GetText())
			}
		})
	}
}

// TestClickhouseBacktickIdentifier 反引号标识符。
func TestClickhouseBacktickIdentifier(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []struct {
		name     string
		sql      string
		wantName string
	}{
		{"simple", "SELECT * FROM `users`", "users"},
		{"with-space", "SELECT * FROM `user name`", "user name"},
		{"database-table", "SELECT * FROM `db`.`users`", "users"},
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

// TestClickhouseHashComment # 行注释。
func TestClickhouseHashComment(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	sql := `SELECT * FROM users # 这是注释
WHERE status = 1`

	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("want SelectStmt, got %T", stmt)
	}
	// WHERE 必须正确解析（注释不影响）
	if sel.Where == nil {
		t.Fatal("WHERE is nil")
	}
}

// TestClickhouseLimitOffset LIMIT offset, count 形态。
func TestClickhouseLimitOffset(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []struct {
		name       string
		sql        string
		wantOffset int
		wantCount  int
	}{
		{"limit-only", "SELECT * FROM users LIMIT 10", 0, 10},
		{"limit-offset-comma", "SELECT * FROM users LIMIT 5, 10", 5, 10},
		{"limit-offset-keyword", "SELECT * FROM users LIMIT 10 OFFSET 5", 5, 10},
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
				t.Fatal("Limit is nil")
			}
			if sel.Limit.Offset != tc.wantOffset {
				t.Errorf("Offset = %d, want %d", sel.Limit.Offset, tc.wantOffset)
			}
			if sel.Limit.Count != tc.wantCount {
				t.Errorf("Count = %d, want %d", sel.Limit.Count, tc.wantCount)
			}
		})
	}
}

// TestClickhouseInsertEngine INSERT 带引擎（ClickHouse 特有）。
func TestClickhouseInsertEngine(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	sql := "INSERT INTO users VALUES (1, 'John'), (2, 'Jane')"
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	ins, ok := stmt.(*sqlstmt.InsertStmt)
	if !ok {
		t.Fatalf("want InsertStmt, got %T", stmt)
	}
	if ins.Table.Name != "users" {
		t.Errorf("table name = %q, want 'users'", ins.Table.Name)
	}
	if len(ins.ValueRows) != 2 {
		t.Errorf("ValueRows count = %d, want 2", len(ins.ValueRows))
	}
}

// TestClickhouseExplain EXPLAIN 语句（ClickHouse 支持多种 EXPLAIN 形态）。
func TestClickhouseExplain(t *testing.T) {
	parser := new(clickhouse.ClickhouseParser)

	cases := []string{
		"EXPLAIN SELECT * FROM users",
		"EXPLAIN AST SELECT * FROM users",
		"EXPLAIN SYNTAX SELECT * FROM users",
		"EXPLAIN PLAN SELECT * FROM users",
		"EXPLAIN PIPELINE SELECT * FROM users",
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
			// EXPLAIN 必须完整保留
			if !strings.HasPrefix(strings.ToUpper(stmt.GetText()), "EXPLAIN") {
				t.Errorf("EXPLAIN 未正确解析: %s", stmt.GetText())
			}
		})
	}
}
