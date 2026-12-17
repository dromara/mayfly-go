package sqlparser_test

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/clickhouse"
	"mayfly-go/internal/db/dbm/sqlparser/dm"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

type deepDialect struct {
	name   string
	parser sqlparser.SQLParser
	cfg    tokenizer.DialectConfig
}

func deepAllDialects() []deepDialect {
	return []deepDialect{
		{"mysql", new(mysql.MysqlParser), mysql.Config},
		{"pgsql", new(pgsql.PgsqlParser), pgsql.Config},
		{"oracle", new(oracle.OracleParser), oracle.Config},
		{"dm", new(dm.DmParser), dm.Config},
		{"mssql", new(mssql.MssqlParser), mssql.Config},
		{"sqlite", new(sqlite.SqliteParser), sqlite.Config},
		{"clickhouse", new(clickhouse.ClickhouseParser), clickhouse.Config},
	}
}

func deepParse(t *testing.T, d deepDialect, sql string) (sqlstmt.Stmt, sqlstmt.StmtType) {
	t.Helper()
	stmt, err := d.parser.Parse(sql)
	if err != nil {
		t.Fatalf("[%s] 解析失败 %q: %v", d.name, sql, err)
	}
	typ := sqlparser.Classify(d.parser, sqlparser.NewSplitter(d.cfg), sql, stmt, err)
	return stmt, typ
}

func deepSelect(t *testing.T, d deepDialect, sql string) *sqlstmt.SelectStmt {
	t.Helper()
	stmt, typ := deepParse(t, d, sql)
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("[%s] %q 期望 SelectStmt，得到 %T (type=%s)", d.name, sql, stmt, typ)
	}
	return sel
}

func deepNorm(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func deepAssertText(t *testing.T, d deepDialect, stmt sqlstmt.Stmt, sql string) {
	t.Helper()
	if got, want := deepNorm(stmt.GetText()), deepNorm(sql); got != want {
		t.Errorf("[%s] 原文未完整保留 %q:\n got=%q\nwant=%q", d.name, sql, got, want)
	}
}

// TestDeepQueryTermsAndSetOperations 覆盖 7 方言共享骨架的查询项与集合操作：
// 括号查询表达式、TABLE/VALUES 查询、集合操作分支与全局 ORDER BY/LIMIT 上提。
func TestDeepQueryTermsAndSetOperations(t *testing.T) {
	for _, d := range deepAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			// 括号包裹的集合操作 + 全局排序/分页
			sql := "(SELECT a FROM t1) UNION (SELECT b FROM t2) ORDER BY 1 LIMIT 5"
			sel := deepSelect(t, d, sql)
			if len(sel.From) != 1 || sel.From[0].Name != "t1" {
				t.Errorf("第一个括号分支表清单错误: %+v", sel.From)
			}
			if len(sel.Unions) != 1 || sel.Unions[0].Op != "UNION" || sel.Unions[0].All {
				t.Errorf("UNION 分支错误: %+v", sel.Unions)
			}
			u := sel.Unions[0]
			if u.Select == nil || len(u.Select.From) != 1 || u.Select.From[0].Name != "t2" {
				t.Errorf("UNION 右侧分支表错误: %+v", u.Select)
			}
			if sel.Limit == nil || sel.Limit.Count != 5 || sel.Limit.Offset != 0 {
				t.Errorf("集合查询全局 LIMIT 错误: %+v", sel.Limit)
			}
			if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "1" {
				t.Errorf("集合查询全局 ORDER BY 错误: %+v", sel.OrderBy)
			}
			deepAssertText(t, d, sel, sql)

			// 跨分支 ORDER BY/LIMIT 上提
			sql = "SELECT a FROM t1 UNION ALL SELECT b FROM t2 ORDER BY a DESC LIMIT 10 OFFSET 5"
			sel = deepSelect(t, d, sql)
			if len(sel.Unions) != 1 || !sel.Unions[0].All || sel.Unions[0].Select == nil {
				t.Fatalf("UNION ALL 分支错误: %+v", sel.Unions)
			}
			if len(sel.Unions[0].Select.OrderBy) != 0 || sel.Unions[0].Select.Limit != nil {
				t.Errorf("分支 ORDER/LIMIT 应上提到外 层: order=%+v limit=%+v", sel.Unions[0].Select.OrderBy, sel.Unions[0].Select.Limit)
			}
			if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "a" || !sel.OrderBy[0].Desc {
				t.Errorf("全局 ORDER BY 错误: %+v", sel.OrderBy)
			}
			if sel.Limit == nil || sel.Limit.Count != 10 || sel.Limit.Offset != 5 {
				t.Errorf("全局 LIMIT 错误: %+v", sel.Limit)
			}
			deepAssertText(t, d, sel, sql)

			// 多段集合操作（INTERSECT/EXCEPT 是标准关键字）
			sql = "SELECT 1 INTERSECT SELECT 2 EXCEPT SELECT 3"
			sel = deepSelect(t, d, sql)
			if len(sel.Unions) != 2 || sel.Unions[0].Op != "INTERSECT" || sel.Unions[1].Op != "EXCEPT" {
				t.Errorf("多段集合操作错误: %+v", sel.Unions)
			}
			deepAssertText(t, d, sel, sql)

			// TABLE 表查询
			sql = "TABLE users"
			stmt, typ := deepParse(t, d, sql)
			tsel, ok := stmt.(*sqlstmt.SelectStmt)
			if !ok || typ != sqlstmt.StmtTypeSelect {
				t.Fatalf("TABLE 查询期望 SelectStmt/select，得到 %T/%s", stmt, typ)
			}
			if len(tsel.From) != 1 || tsel.From[0].Name != "users" {
				t.Errorf("TABLE 查询表引用错误: %+v", tsel.From)
			}
			deepAssertText(t, d, tsel, sql)

			// VALUES 行值查询（含 ROW 形态）
			for _, vsql := range []string{"VALUES (1, 'a'), (2, 'b')", "VALUES ROW(1, 2), ROW(3, 4)"} {
				stmt, typ = deepParse(t, d, vsql)
				vsel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok || typ != sqlstmt.StmtTypeSelect {
					t.Fatalf("VALUES 查询 %q 期望 SelectStmt/select，得到 %T/%s", vsql, stmt, typ)
				}
				deepAssertText(t, d, vsel, vsql)
			}

			// TABLE/VALUES 作为集合操作的一个操作数
			sql = "TABLE t1 UNION ALL TABLE t2"
			sel = deepSelect(t, d, sql)
			if len(sel.Unions) != 1 || sel.Unions[0].Select == nil || len(sel.Unions[0].Select.From) != 1 || sel.Unions[0].Select.From[0].Name != "t2" {
				t.Errorf("UNION TABLE 分支错误: %+v", sel)
			}
			deepAssertText(t, d, sel, sql)
		})
	}
}

// TestDeepSelectClausesAndLocking 子句边界、排序修饰与行锁子句消费：
// 行锁子句不得泄漏成未消费尾部，也不能被误判为写语句。
func TestDeepSelectClausesAndLocking(t *testing.T) {
	for _, d := range deepAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			lockSQLs := []string{
				"SELECT * FROM t FOR UPDATE",
				"SELECT * FROM t WHERE id = 1 FOR UPDATE OF t NOWAIT",
				"SELECT * FROM t FOR NO KEY UPDATE OF t SKIP LOCKED",
				"SELECT * FROM t FOR KEY SHARE OF t, u WAIT 5",
				"SELECT * FROM t FOR SHARE",
				"SELECT * FROM t LIMIT 10 FOR UPDATE",
			}
			for _, sql := range lockSQLs {
				stmt, typ := deepParse(t, d, sql)
				sel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok {
					t.Fatalf("行锁语句 %q 期望 SelectStmt，得到 %T", sql, stmt)
				}
				if typ != sqlstmt.StmtTypeSelect {
					t.Errorf("行锁语句 %q 不应判为写: %s", sql, typ)
				}
				deepAssertText(t, d, sel, sql)
			}

			// MySQL 旧式共享锁
			stmt, typ := deepParse(t, d, "SELECT * FROM t LOCK IN SHARE MODE")
			sel, ok := stmt.(*sqlstmt.SelectStmt)
			if !ok || typ != sqlstmt.StmtTypeSelect {
				t.Fatalf("LOCK IN SHARE MODE 期望 SelectStmt/select，得到 %T/%s", stmt, typ)
			}
			deepAssertText(t, d, sel, "SELECT * FROM t LOCK IN SHARE MODE")

			// ORDER BY 修饰：DESC/NULLS LAST 剥离方向后进行文本保留
			sql := "SELECT a FROM t ORDER BY a DESC NULLS LAST, b ASC, c"
			sel = deepSelect(t, d, sql)
			if len(sel.OrderBy) != 3 {
				t.Fatalf("ORDER BY 项数错误: %+v", sel.OrderBy)
			}
			if sel.OrderBy[0].Text != "a" || !sel.OrderBy[0].Desc {
				t.Errorf("ORDER BY 第1项错误: %+v", sel.OrderBy[0])
			}
			if sel.OrderBy[1].Text != "b" || sel.OrderBy[1].Desc {
				t.Errorf("ORDER BY 第2项错误: %+v", sel.OrderBy[1])
			}
			if sel.OrderBy[2].Text != "c" || sel.OrderBy[2].Desc {
				t.Errorf("ORDER BY 第3项错误: %+v", sel.OrderBy[2])
			}
			deepAssertText(t, d, sel, sql)

			// 行限制变体
			limitCases := []struct {
				sql        string
				wantOffset int
				wantCount  int
			}{
				{"SELECT * FROM t LIMIT 10", 0, 10},
				{"SELECT * FROM t LIMIT 10 OFFSET 20", 20, 10},
				{"SELECT * FROM t OFFSET 20 ROWS FETCH NEXT 10 ROWS ONLY", 20, 10},
				{"SELECT * FROM t FETCH FIRST 5 ROWS ONLY", 0, 5},
				{"SELECT * FROM t FETCH FIRST 5 ROWS WITH TIES", 0, 5},
				{"SELECT * FROM t LIMIT ALL", 0, 0},
				{"SELECT * FROM t LIMIT -1", 0, -1},
			}
			for _, lc := range limitCases {
				sel = deepSelect(t, d, lc.sql)
				if sel.Limit == nil {
					t.Fatalf("%q 行限制未建模", lc.sql)
				}
				if sel.Limit.Offset != lc.wantOffset || sel.Limit.Count != lc.wantCount {
					t.Errorf("%q 行限制错误: got %d/%d want %d/%d", lc.sql, sel.Limit.Offset, sel.Limit.Count, lc.wantOffset, lc.wantCount)
				}
				deepAssertText(t, d, sel, lc.sql)
			}
		})
	}
}

// TestDeepSelectIntoAndEmbeddedWrites SELECT INTO 与数据修改型 CTE 的写判定在各层级生效：
// SELECT...INTO、WITH...SELECT INTO、CTE 内嵌 INSERT/UPDATE/DELETE/MERGE、嵌套 CTE、
// 括号/集合操作分支中的写 CTE 以及条件子查询里的写 CTE。
func TestDeepSelectIntoAndEmbeddedWrites(t *testing.T) {
	cases := []struct {
		sql      string
		wantType sqlstmt.StmtType
		check    func(t *testing.T, stmt sqlstmt.Stmt)
	}{
		{
			sql: "SELECT * INTO new_t FROM t", wantType: sqlstmt.StmtTypeInsert,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				sel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok || !sel.Into {
					t.Fatalf("SELECT INTO 未标记 Into: %T", stmt)
				}
			},
		},
		{
			sql: "SELECT a FROM t INTO OUTFILE '/tmp/x.txt'", wantType: sqlstmt.StmtTypeInsert,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				sel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok || !sel.Into {
					t.Fatalf("INTO OUTFILE 未标记 Into: %T", stmt)
				}
			},
		},
		{
			sql: "WITH c AS (SELECT 1) SELECT * INTO new_t FROM c", wantType: sqlstmt.StmtTypeInsert,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				ws, ok := stmt.(*sqlstmt.WithStmt)
				if !ok || ws.MainType != sqlstmt.StmtTypeInsert {
					t.Fatalf("WITH...SELECT INTO MainType 错误: %T %+v", stmt, stmt)
				}
			},
		},
		{
			sql: "WITH c AS (SELECT * FROM t FOR UPDATE) SELECT * FROM c", wantType: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				ws, ok := stmt.(*sqlstmt.WithStmt)
				if !ok || ws.MainType != sqlstmt.StmtTypeSelect {
					t.Fatalf("CTE 内 FOR UPDATE 不应判写: %T %+v", stmt, stmt)
				}
			},
		},
		{
			sql: "WITH c AS (SELECT * FROM t FOR NO KEY UPDATE) SELECT * FROM c", wantType: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				ws, ok := stmt.(*sqlstmt.WithStmt)
				if !ok || ws.MainType != sqlstmt.StmtTypeSelect {
					t.Fatalf("CTE 内 FOR NO KEY UPDATE 不应判写: %T %+v", stmt, stmt)
				}
			},
		},
		{
			sql: "WITH d AS (DELETE FROM t RETURNING id) SELECT * FROM d", wantType: sqlstmt.StmtTypeDelete,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				ws, ok := stmt.(*sqlstmt.WithStmt)
				if !ok || ws.MainType != sqlstmt.StmtTypeDelete {
					t.Fatalf("写 CTE MainType 错误: %T %+v", stmt, stmt)
				}
			},
		},
		{
			sql: "WITH u AS (UPDATE t SET a = 1 RETURNING id) SELECT * FROM u", wantType: sqlstmt.StmtTypeUpdate,
		},
		{
			sql: "WITH i AS (INSERT INTO t (a) VALUES (1) RETURNING id) SELECT * FROM i", wantType: sqlstmt.StmtTypeInsert,
		},
		{
			sql: "WITH m AS (MERGE INTO t USING s ON (t.id = s.id) WHEN MATCHED THEN UPDATE SET a = 1) SELECT * FROM m", wantType: sqlstmt.StmtTypeMerge,
		},
		{
			sql: "WITH x AS (WITH y AS (DELETE FROM u RETURNING id) SELECT * FROM y) SELECT * FROM x", wantType: sqlstmt.StmtTypeDelete,
		},
		{
			sql: "WITH c AS (SELECT 1) DELETE FROM t WHERE id IN (SELECT 1 FROM c)", wantType: sqlstmt.StmtTypeDelete,
			check: func(t *testing.T, stmt sqlstmt.Stmt) {
				ws, ok := stmt.(*sqlstmt.WithStmt)
				if !ok || ws.MainType != sqlstmt.StmtTypeDelete {
					t.Fatalf("WITH 主语句 DELETE MainType 错误: %T %+v", stmt, stmt)
				}
			},
		},
		{
			sql: "WITH c AS (SELECT 1) INSERT INTO t (a) SELECT 1 FROM c", wantType: sqlstmt.StmtTypeInsert,
		},
		{
			sql: "WITH c AS (SELECT 1) UPDATE t SET a = 1 WHERE id IN (SELECT 1 FROM c)", wantType: sqlstmt.StmtTypeUpdate,
		},
		{
			sql: "SELECT * FROM t WHERE id IN (WITH d AS (DELETE FROM u RETURNING id) SELECT id FROM d)", wantType: sqlstmt.StmtTypeDelete,
		},
		{
			sql: "SELECT * FROM t WHERE EXISTS (SELECT 1 FROM u WHERE u.id = t.id FOR UPDATE)", wantType: sqlstmt.StmtTypeSelect,
		},
		{
			sql: "(SELECT 1) UNION (WITH d AS (DELETE FROM t RETURNING id) SELECT id FROM d)", wantType: sqlstmt.StmtTypeDelete,
		},
		{
			sql: "(WITH d AS (DELETE FROM t RETURNING id) SELECT * FROM d)", wantType: sqlstmt.StmtTypeDelete,
		},
		{
			sql: "SELECT 'DELETE FROM t' AS s, \"INSERT\" FROM t", wantType: sqlstmt.StmtTypeSelect,
		},
	}
	for _, d := range deepAllDialects() {
		for _, tc := range cases {
			t.Run(d.name+"/"+tc.sql, func(t *testing.T) {
				stmt, typ := deepParse(t, d, tc.sql)
				if typ != tc.wantType {
					t.Fatalf("分类错误: got %q want %q (stmt=%T)", typ, tc.wantType, stmt)
				}
				if strings.HasPrefix(tc.sql, "SELECT 'DELETE") {
					// 仅用于验证字面量/引用标识符不误判，不校验 WithStmt 结构
				}
				if tc.check != nil {
					tc.check(t, stmt)
				}
				deepAssertText(t, d, stmt, tc.sql)
			})
		}
	}
}

// TestDeepDMLForms 复杂 DML 结构：INSERT SET/PARTITION/DEFAULT/VALUES ROW、
// UPDATE 元组赋值与混合赋值、DELETE 分区/排序/行限制，以及 ValueRows 的字面量提取。
func TestDeepDMLForms(t *testing.T) {
	for _, d := range deepAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			// INSERT SET
			sql := "INSERT INTO t SET a = 1, b = 'x'"
			stmt, typ := deepParse(t, d, sql)
			ins, ok := stmt.(*sqlstmt.InsertStmt)
			if !ok || typ != sqlstmt.StmtTypeInsert {
				t.Fatalf("INSERT SET 期望 InsertStmt/insert，得到 %T/%s", stmt, typ)
			}
			if ins.Table.Name != "t" || len(ins.Columns) != 2 || ins.Columns[0] != "a" || ins.Columns[1] != "b" {
				t.Errorf("INSERT SET 列清单错误: table=%+v cols=%v", ins.Table, ins.Columns)
			}
			if ins.ValueRows != nil {
				t.Errorf("INSERT SET 不应产出确定值行: %+v", ins.ValueRows)
			}
			deepAssertText(t, d, ins, sql)

			// INSERT PARTITION + 字面量行
			sql = "INSERT INTO t PARTITION (p0) (a, b) VALUES (1, 'x'), (2, NULL)"
			stmt, _ = deepParse(t, d, sql)
			ins, ok = stmt.(*sqlstmt.InsertStmt)
			if !ok {
				t.Fatalf("INSERT PARTITION 期望 InsertStmt，得到 %T", stmt)
			}
			if ins.Table.Name != "t" || len(ins.Columns) != 2 {
				t.Errorf("INSERT PARTITION 结构错误: table=%+v cols=%v", ins.Table, ins.Columns)
			}
			if len(ins.ValueRows) != 2 || len(ins.ValueRows[0]) != 2 || ins.ValueRows[0][0].Text != "1" || ins.ValueRows[0][1].Text != "'x'" {
				t.Errorf("INSERT 值行错误: %+v", ins.ValueRows)
			}
			if !ins.ValueRows[1][1].Null {
				t.Errorf("第二行 NULL 未标记: %+v", ins.ValueRows[1])
			}
			deepAssertText(t, d, ins, sql)

			// INSERT DEFAULT VALUES
			sql = "INSERT INTO t DEFAULT VALUES"
			stmt, _ = deepParse(t, d, sql)
			ins, ok = stmt.(*sqlstmt.InsertStmt)
			if !ok || ins.Table.Name != "t" || len(ins.Columns) != 0 || ins.ValueRows != nil {
				t.Errorf("INSERT DEFAULT VALUES 结构错误: %T %+v", stmt, ins)
			}
			deepAssertText(t, d, ins, sql)

			// INSERT VALUES DEFAULT（非字面量：ValueRows 放弃但必须完整消费）
			sql = "INSERT INTO t (a, b) VALUES (DEFAULT, NOW())"
			stmt, _ = deepParse(t, d, sql)
			ins, ok = stmt.(*sqlstmt.InsertStmt)
			if !ok || ins.ValueRows != nil {
				t.Errorf("含 DEFAULT/函数的值行应放弃字面量建模: %T %+v", stmt, ins)
			}
			deepAssertText(t, d, ins, sql)

			// UPDATE 元组赋值：展开为逐列 Assignment
			sql = "UPDATE t SET (a, b) = (1, 2) WHERE id = 3"
			stmt, typ = deepParse(t, d, sql)
			up, ok := stmt.(*sqlstmt.UpdateStmt)
			if !ok || typ != sqlstmt.StmtTypeUpdate {
				t.Fatalf("UPDATE 元组赋值期望 UpdateStmt/update，得到 %T/%s", stmt, typ)
			}
			if len(up.Set) != 2 || up.Set[0].Column != "a" || up.Set[1].Column != "b" {
				t.Errorf("元组赋值列展开错误: %+v", up.Set)
			}
			if up.Set[0].Value == nil || deepNorm(up.Set[0].Value.Text) != "(1, 2)" {
				t.Errorf("元组赋值 RHS 文本错误: %+v", up.Set[0].Value)
			}
			if up.Where == nil || !strings.Contains(deepNorm(up.Where.Text), "id = 3") {
				t.Errorf("元组赋值 WHERE 错误: %+v", up.Where)
			}
			deepAssertText(t, d, up, sql)

			// UPDATE 元组赋值为子查询
			sql = "UPDATE t SET (a, b) = (SELECT x, y FROM s) WHERE id = 1"
			stmt, _ = deepParse(t, d, sql)
			up, ok = stmt.(*sqlstmt.UpdateStmt)
			if !ok || len(up.Set) != 2 || up.Set[0].Column != "a" || up.Set[1].Column != "b" {
				t.Errorf("子查询元组赋值错误: %T %+v", stmt, up)
			}
			deepAssertText(t, d, up, sql)

			// UPDATE 混合普通赋值与元组赋值
			sql = "UPDATE t SET a = 1, (b, c) = (2, 3), d = 4 WHERE id = 5"
			stmt, _ = deepParse(t, d, sql)
			up, ok = stmt.(*sqlstmt.UpdateStmt)
			if !ok || len(up.Set) != 4 {
				t.Fatalf("混合赋值项数错误: %T %+v", stmt, up)
			}
			wantCols := []string{"a", "b", "c", "d"}
			for i, col := range wantCols {
				if up.Set[i].Column != col {
					t.Errorf("第 %d 个赋值列=%q 期望 %q", i, up.Set[i].Column, col)
				}
			}
			deepAssertText(t, d, up, sql)

			// DELETE 分区/排序/行限制
			sql = "DELETE FROM t PARTITION (p0) WHERE st = 1 ORDER BY id LIMIT 5"
			stmt, typ = deepParse(t, d, sql)
			del, ok := stmt.(*sqlstmt.DeleteStmt)
			if !ok || typ != sqlstmt.StmtTypeDelete {
				t.Fatalf("DELETE 复杂形态期望 DeleteStmt/delete，得到 %T/%s", stmt, typ)
			}
			if len(del.Tables) != 1 || del.Tables[0].Name != "t" {
				t.Errorf("DELETE 目标表错误: %+v", del.Tables)
			}
			if del.Limit == nil || del.Limit.Count != 5 {
				t.Errorf("DELETE LIMIT 错误: %+v", del.Limit)
			}
			if del.Where == nil || strings.Contains(strings.ToUpper(deepNorm(del.Where.Text)), "ORDER BY") {
				t.Errorf("DELETE WHERE 混入 ORDER BY: %+v", del.Where)
			}
			deepAssertText(t, d, del, sql)
		})
	}
}

// TestDeepExpressions 表达式建树：复杂运算符、CAST/EXTRACT 结构化建模、
// 类型化字面量、CASE、子查询与谓词变体必须建树且完整消费。
func TestDeepExpressions(t *testing.T) {
	for _, d := range deepAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			rootOf := func(sql string) *sqlstmt.Expr {
				t.Helper()
				stmt, typ := deepParse(t, d, sql)
				sel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok || sel.Where == nil || typ != sqlstmt.StmtTypeSelect {
					t.Fatalf("%q WHERE 解析失败: %T type=%s", sql, stmt, typ)
				}
				deepAssertText(t, d, sel, sql)
				return sel.Where
			}

			// 多运算符优先级与 PG 运算符
			where := rootOf("SELECT id FROM t WHERE payload->>'name' = 'x' AND a @> b AND c::int > 2")
			if where.Root == nil {
				t.Fatalf("多运算符表达式未建树: %q", where.Text)
			}
			andNode, ok := where.Root.(*sqlstmt.BinaryExpr)
			if !ok || andNode.Op != "AND" {
				t.Fatalf("顶层应为 AND: %T", where.Root)
			}

			// CAST/EXTRACT 结构化建模为 CastExpr/ExtractExpr
			where = rootOf("SELECT id FROM t WHERE CAST(a AS DECIMAL(10, 2)) > 0 AND EXTRACT(YEAR FROM d) = 2024")
			if where.Root == nil {
				t.Fatalf("CAST/EXTRACT 表达式未建树: %q", where.Text)
			}
			head, ok := where.Root.(*sqlstmt.BinaryExpr)
			if !ok || head.Op != "AND" {
				t.Fatalf("CAST/EXTRACT 顶层应为 AND: %T", where.Root)
			}
			cmp, ok := head.Left.(*sqlstmt.BinaryExpr)
			if !ok || cmp.Op != ">" {
				t.Fatalf("CAST 比较应为 BinaryExpr: %T", head.Left)
			}
			if cast, ok := cmp.Left.(*sqlstmt.CastExpr); !ok {
				t.Errorf("CAST 应结构化建模为 CastExpr: %T", cmp.Left)
			} else {
				if cast.FuncName != "CAST" {
					t.Errorf("CAST FuncName 应为 CAST: %s", cast.FuncName)
				}
				if cast.TypeName == "" {
					t.Errorf("CAST TypeName 不应为空")
				}
			}
			// EXTRACT 结构化验证
			rhs, ok := head.Right.(*sqlstmt.BinaryExpr)
			if !ok || rhs.Op != "=" {
				t.Fatalf("EXTRACT 比较应为 BinaryExpr: %T", head.Right)
			}
			if ext, ok := rhs.Left.(*sqlstmt.ExtractExpr); !ok {
				t.Errorf("EXTRACT 应结构化建模为 ExtractExpr: %T", rhs.Left)
			} else {
				if ext.Field != "YEAR" {
					t.Errorf("EXTRACT Field 应为 YEAR: %s", ext.Field)
				}
			}

			// IS [NOT] DISTINCT FROM
			where = rootOf("SELECT id FROM t WHERE a IS DISTINCT FROM b AND c IS NOT DISTINCT FROM d")
			if b, ok := where.Root.(*sqlstmt.BinaryExpr); !ok || b.Op != "AND" {
				t.Fatalf("IS DISTINCT 组合应为 AND: %T", where.Root)
			}

			// SIMILAR TO / NOT SIMILAR TO / ILIKE / REGEXP
			where = rootOf("SELECT id FROM t WHERE a NOT SIMILAR TO 'x%' OR b ILIKE 'y%' OR c REGEXP '^z'")
			if b, ok := where.Root.(*sqlstmt.BinaryExpr); !ok || b.Op != "OR" {
				t.Fatalf("SIMILAR/ILIKE/REGEXP 组合应为 OR: %T", where.Root)
			}

			// CASE 表达式与类型化字面量
			where = rootOf("SELECT id FROM t WHERE CASE WHEN a = 1 THEN 'x' ELSE 'y' END = 'x' AND d >= DATE '2024-01-01'")
			if where.Root == nil {
				t.Fatalf("CASE/日期字面量未建树: %q", where.Text)
			}
			if b, ok := where.Root.(*sqlstmt.BinaryExpr); !ok || b.Op != "AND" {
				t.Fatalf("CASE 组合应为 AND: %T", where.Root)
			}

			// 标量/IN/EXISTS 子查询
			where = rootOf("SELECT id FROM t WHERE id IN (1, 2) AND EXISTS (SELECT 1 FROM s WHERE s.id = t.id) AND x = (SELECT MAX(y) FROM u)")
			if where.Root == nil {
				t.Fatalf("子查询谓词未建树: %q", where.Text)
			}

			// ANY/ALL 数组谓词降级为带 Kind 的 RawExpr
			where = rootOf("SELECT id FROM t WHERE x = ANY(ARRAY[1, 2, 3])")
			anEq, ok := where.Root.(*sqlstmt.BinaryExpr)
			if !ok || anEq.Op != "=" {
				t.Fatalf("ANY 谓词应为 = BinaryExpr: %T", where.Root)
			}
			if raw, ok := anEq.Right.(*sqlstmt.RawExpr); !ok {
				t.Errorf("ANY(...) 应为 RawExpr: %T", anEq.Right)
			} else if raw.Kind != sqlstmt.RawExprArray {
				t.Errorf("ANY(...) RawExpr.Kind 应为 RawExprArray: %d", raw.Kind)
			}

			// 跨方言通用 JSON/数组/字符串拼接可解析且不丢文本
			where = rootOf("SELECT id FROM t WHERE a || b = 'xy' OR j->>'k' IS NOT NULL")
			if where.Root == nil {
				t.Fatalf("拼接/JSON 谓词未建树: %q", where.Text)
			}

			// CASE 投影与窗口函数项类型
			sel := deepSelect(t, d, "SELECT CASE WHEN a > 1 THEN 'x' ELSE 'y' END AS c, ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) rn, COUNT(*) cnt FROM t")
			if len(sel.Items) != 3 {
				t.Fatalf("投影项数错误: %+v", sel.Items)
			}
			for i, item := range sel.Items {
				if item.Kind != sqlstmt.SelectItemExpr {
					t.Errorf("item[%d] 期望 Expr 类型: %+v", i, item)
				}
			}
			if sel.Items[0].Alias != "c" || sel.Items[1].Alias != "rn" || sel.Items[2].Alias != "cnt" {
				t.Errorf("投影别名错误: %+v", sel.Items)
			}
			deepAssertText(t, d, sel, "SELECT CASE WHEN a > 1 THEN 'x' ELSE 'y' END AS c, ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) rn, COUNT(*) cnt FROM t")

			// 嵌套复杂函数参数中带 ORDER BY/DISTINCT 仍完整消费
			sql := "SELECT GROUP_CONCAT(DISTINCT a ORDER BY b SEPARATOR ',') AS g FROM t WHERE x IN (1, 2)"
			sel = deepSelect(t, d, sql)
			if len(sel.Items) != 1 || sel.Items[0].Alias != "g" || sel.Where == nil {
				t.Errorf("GROUP_CONCAT 投影解析错误: %+v", sel.Items)
			}
			deepAssertText(t, d, sel, sql)
		})
	}
}

// TestDeepExplainClassification EXPLAIN 包装形态：ANALYZE 判定与内层写类型
// 必须与括号选项/PLAN FOR/FORMAT/QUERY PLAN 等方言包装解耦。
func TestDeepExplainClassification(t *testing.T) {
	cases := []struct {
		dialect  string
		sql      string
		wantType sqlstmt.StmtType
		wantAn   bool
		wantIn   sqlstmt.StmtType
	}{
		{"pgsql", "EXPLAIN SELECT * FROM t", sqlstmt.StmtTypeOtherRead, false, ""},
		{"pgsql", "EXPLAIN ANALYZE SELECT * FROM t", sqlstmt.StmtTypeOtherWrite, true, ""},
		{"pgsql", "EXPLAIN ANALYZE DELETE FROM t", sqlstmt.StmtTypeDelete, true, sqlstmt.StmtTypeDelete},
		{"pgsql", "EXPLAIN (ANALYZE, BUFFERS) DELETE FROM t", sqlstmt.StmtTypeDelete, true, sqlstmt.StmtTypeDelete},
		{"pgsql", "EXPLAIN (ANALYZE false) DELETE FROM t", sqlstmt.StmtTypeOtherRead, false, ""},
		{"pgsql", "EXPLAIN (ANALYZE off, FORMAT JSON) UPDATE t SET a = 1", sqlstmt.StmtTypeOtherRead, false, ""},
		{"pgsql", "EXPLAIN (ANALYZE true) UPDATE t SET a = 1", sqlstmt.StmtTypeUpdate, true, sqlstmt.StmtTypeUpdate},
		{"pgsql", "EXPLAIN (ANALYZE, BUFFERS) WITH d AS (DELETE FROM t RETURNING id) SELECT * FROM d", sqlstmt.StmtTypeDelete, true, sqlstmt.StmtTypeDelete},
		{"mysql", "EXPLAIN FORMAT=JSON SELECT * FROM t", sqlstmt.StmtTypeOtherRead, false, ""},
		{"mysql", "EXPLAIN ANALYZE SELECT * FROM t", sqlstmt.StmtTypeOtherWrite, true, ""},
		{"mysql", "EXPLAIN ANALYZE INSERT INTO t VALUES (1)", sqlstmt.StmtTypeInsert, true, sqlstmt.StmtTypeInsert},
		{"oracle", "EXPLAIN PLAN FOR SELECT * FROM t", sqlstmt.StmtTypeOtherRead, false, ""},
		{"oracle", "EXPLAIN PLAN SET STATEMENT_ID = 'x' INTO plan_table FOR DELETE FROM t", sqlstmt.StmtTypeOtherRead, false, ""},
		{"sqlite", "EXPLAIN QUERY PLAN SELECT * FROM t", sqlstmt.StmtTypeOtherRead, false, ""},
		{"clickhouse", "EXPLAIN AST SELECT 1", sqlstmt.StmtTypeOtherRead, false, ""},
	}
	byName := map[string]deepDialect{}
	for _, d := range deepAllDialects() {
		byName[d.name] = d
	}
	for _, tc := range cases {
		t.Run(tc.dialect+"/"+tc.sql, func(t *testing.T) {
			d := byName[tc.dialect]
			stmt, typ := deepParse(t, d, tc.sql)
			ex, ok := stmt.(*sqlstmt.ExplainStmt)
			if !ok {
				t.Fatalf("期望 ExplainStmt，得到 %T", stmt)
			}
			if ex.Analyze != tc.wantAn || ex.Inner != tc.wantIn {
				t.Errorf("ExplainStmt 字段错误: analyze=%v inner=%q，期望 analyze=%v inner=%q", ex.Analyze, ex.Inner, tc.wantAn, tc.wantIn)
			}
			if typ != tc.wantType {
				t.Errorf("分类错误: got %q want %q", typ, tc.wantType)
			}
			deepAssertText(t, d, ex, tc.sql)
		})
	}
}

// TestDeepStatementBoundarySemicolon 多语句输入下的语句级扫描（DDL 目标/列定义/改名对/
// MERGE 目标）必须在分号处收口，不得跨到后续语句取到错误对象。
func TestDeepStatementBoundarySemicolon(t *testing.T) {
	my := deepAllDialects()[0]
	stmt, _ := deepParse(t, my, "CREATE TABLE t (a INT, b VARCHAR(10)); CREATE TABLE u (c INT, d INT)")
	ddl, ok := stmt.(*sqlstmt.DdlStmt)
	if !ok {
		t.Fatalf("CREATE TABLE 期望 DdlStmt，得到 %T", stmt)
	}
	if ddl.Target != "t" {
		t.Errorf("DDL 目标越过 分号: %q", ddl.Target)
	}
	if len(ddl.Columns) != 2 || ddl.Columns[0].Name != "a" || ddl.Columns[1].Name != "b" {
		t.Errorf("DDL 列定义越过 分号: %+v", ddl.Columns)
	}

	stmt, _ = deepParse(t, my, "CREATE INDEX idx ON t (a); CREATE INDEX idx2 ON u (b)")
	ddl = stmt.(*sqlstmt.DdlStmt)
	if ddl.Target != "t" {
		t.Errorf("CREATE INDEX 目标错误: %q", ddl.Target)
	}

	stmt, _ = deepParse(t, my, "RENAME TABLE a TO b; RENAME TABLE c TO d")
	ddl = stmt.(*sqlstmt.DdlStmt)
	if len(ddl.Renames) != 1 || ddl.Renames[0].From != "a" || ddl.Renames[0].To != "b" {
		t.Errorf("RENAME 对越过 分号: %+v", ddl.Renames)
	}

	stmt, _ = deepParse(t, my, "MERGE INTO t USING s ON (t.id = s.id) WHEN MATCHED THEN UPDATE SET a = 1; MERGE INTO u USING v ON (u.id = v.id) WHEN MATCHED THEN UPDATE SET a = 1")
	merge := stmt.(*sqlstmt.MergeStmt)
	if merge.Target != "t" {
		t.Errorf("MERGE 目标错误: %q", merge.Target)
	}
}
