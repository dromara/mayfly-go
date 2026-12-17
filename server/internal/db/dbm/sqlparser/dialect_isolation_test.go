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
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

func normalizeSQL(sql string) string {
	return strings.Join(strings.Fields(sql), " ")
}

func parseSelect(t *testing.T, parser sqlparser.SQLParser, sql string) *sqlstmt.SelectStmt {
	t.Helper()
	stmt, err := parser.Parse(sql)
	if err != nil {
		t.Fatalf("解析失败 %q: %v", sql, err)
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		t.Fatalf("期望 SelectStmt，实际 %T: %q", stmt, sql)
	}
	return sel
}

func assertTables(t *testing.T, sel *sqlstmt.SelectStmt, want ...string) {
	t.Helper()
	if got := tablesOf(sel); !sameSet(got, want) {
		t.Errorf("表清单=%v，期望 %v", got, want)
	}
}

func assertFullConsume(t *testing.T, sel *sqlstmt.SelectStmt, sql string) {
	t.Helper()
	if got, want := normalizeSQL(sel.GetText()), normalizeSQL(sql); got != want {
		t.Errorf("语句未被完整消费: got=%q want=%q", got, want)
	}
}

// TestMySQLIdentifierNotShadowedByOtherDialectClauses 其他方言的专属子句词在 MySQL 中
// 必须按普通列名/别名/表名解析，不得截断 WHERE 或投影。
func TestMySQLIdentifierNotShadowedByOtherDialectClauses(t *testing.T) {
	p := new(mysql.MysqlParser)

	sql := "SELECT settings, prewhere, within, final FROM t WHERE settings = 1 AND prewhere = 2 AND final = 3"
	sel := parseSelect(t, p, sql)
	assertTables(t, sel, "t")
	if len(sel.Items) != 4 {
		t.Errorf("列项数=%d，期望 4", len(sel.Items))
	}
	if sel.Where == nil || normalizeSQL(sel.Where.Text) != "settings = 1 AND prewhere = 2 AND final = 3" {
		t.Errorf("WHERE 条件被误截断: %+v", sel.Where)
	}
	assertFullConsume(t, sel, sql)

	// within 作隐式别名：不得被当成投影边界而吞掉别名与 FROM
	sel = parseSelect(t, p, "SELECT x within FROM t")
	assertTables(t, sel, "t")
	if len(sel.Items) != 1 || sel.Items[0].ColumnName != "x" || sel.Items[0].Alias != "within" {
		t.Errorf("within 隐式别名解析异常: %+v", sel.Items)
	}

	// only/final/tablesample 作为裸表名可正常解析（仅在声明它们的方言中才是修饰词）
	for _, table := range []string{"only", "final", "tablesample"} {
		sql := "SELECT * FROM " + table
		sel = parseSelect(t, p, sql)
		assertTables(t, sel, table)
		assertFullConsume(t, sel, sql)
	}

	// ARRAY 作表名后接 JOIN 不得被误判为 ClickHouse ARRAY JOIN
	sql = "SELECT * FROM array JOIN other ON array.id = other.id"
	sel = parseSelect(t, p, sql)
	assertTables(t, sel, "array", "other")
	if len(sel.Joins) != 1 {
		t.Errorf("ARRAY 作表名后的 JOIN 未被解析: %+v", sel.Joins)
	}
	assertFullConsume(t, sel, sql)
}

// TestClickHouseSpecificClauses 验证 ClickHouse 专属子句按方言关键字作用域正确消费与建模。
func TestClickHouseSpecificClauses(t *testing.T) {
	p := new(clickhouse.ClickhouseParser)

	// 无 FINAL 时 PREWHERE 不能被吞成表别名
	sql := "SELECT * FROM t PREWHERE a > 0"
	sel := parseSelect(t, p, sql)
	assertTables(t, sel, "t")
	if len(sel.From) != 1 || sel.From[0].Alias != "" {
		t.Errorf("PREWHERE 被误解析为表别名: %+v", sel.From)
	}
	if sel.Where == nil || normalizeSQL(sel.Where.Text) != "a > 0" {
		t.Errorf("PREWHERE 条件解析异常: %+v", sel.Where)
	}
	assertFullConsume(t, sel, sql)

	for _, sql := range []string{
		"SELECT * FROM t FINAL SETTINGS max_threads = 1",
		"SELECT * FROM t SETTINGS max_threads = 1, max_block_size = 100",
		"SELECT * FROM t SAMPLE 0.1 OFFSET 0.5 WHERE a = 1",
		"SELECT * FROM t FINAL PREWHERE a > 0 WHERE b = 1 ARRAY JOIN arr AS x LIMIT 10",
		"SELECT * FROM t1 LEFT ARRAY JOIN arr AS x WHERE a = 1",
		"SELECT * FROM t1 LEFT ARRAY JOIN arr AS x JOIN t2 ON t1.id = t2.id",
	} {
		sel := parseSelect(t, p, sql)
		if len(sel.From) != 1 || sel.From[0].Name != "t" && sel.From[0].Name != "t1" {
			t.Errorf("表引用解析异常 %q: %+v", sql, sel.From)
		}
		if len(sel.From) == 1 && sel.From[0].Alias != "" {
			t.Errorf("方言修饰词被误解析为表别名 %q: %+v", sql, sel.From)
		}
		assertFullConsume(t, sel, sql)
	}
}

// TestMssqlTableSampleAndStartAsTable 验证 T-SQL 的 TABLESAMPLE 形态与 start 作表名 + 表提示。
func TestMssqlTableSampleAndStartAsTable(t *testing.T) {
	p := new(mssql.MssqlParser)

	for _, sql := range []string{
		"SELECT * FROM t TABLESAMPLE (10 PERCENT)",
		"SELECT * FROM t TABLESAMPLE (100 ROWS) REPEATABLE (42)",
		"SELECT * FROM t TABLESAMPLE (10 PERCENT) WHERE a = 1",
	} {
		sel := parseSelect(t, p, sql)
		assertTables(t, sel, "t")
		if len(sel.From) != 1 || sel.From[0].Alias != "" {
			t.Errorf("TABLESAMPLE 被误解析为表别名 %q: %+v", sql, sel.From)
		}
		assertFullConsume(t, sel, sql)
	}

	// start 不是层次子句头部（MSSQL 未声明 Hierarchic），表名与 WITH (NOLOCK) 提示均应完整解析
	sql := "SELECT * FROM start WITH (NOLOCK) WHERE a = 1"
	sel := parseSelect(t, p, sql)
	assertTables(t, sel, "start")
	if sel.Where == nil || normalizeSQL(sel.Where.Text) != "a = 1" {
		t.Errorf("WITH (NOLOCK) 后的 WHERE 丢失: %+v", sel.Where)
	}
	assertFullConsume(t, sel, sql)
}

// TestWithinGroupKeepsAliasAndFrom 验证有序聚合 WITHIN GROUP 属于投影表达式本身：
// 后续别名与 FROM/WHERE 不得丢失；其他方言中 within 仍是普通标识符。
func TestWithinGroupKeepsAliasAndFrom(t *testing.T) {
	for name, parser := range map[string]sqlparser.SQLParser{
		"oracle": new(oracle.OracleParser),
		"dm":     new(dm.DmParser),
	} {
		sql := "SELECT LISTAGG(name, ',') WITHIN GROUP (ORDER BY name) AS names FROM t WHERE a = 1"
		sel := parseSelect(t, parser, sql)
		if len(sel.Items) != 1 || sel.Items[0].Alias != "names" {
			t.Errorf("[%s] WITHIN GROUP 后的别名丢失: %+v", name, sel.Items)
		}
		assertTables(t, sel, "t")
		if sel.Where == nil || normalizeSQL(sel.Where.Text) != "a = 1" {
			t.Errorf("[%s] WHERE 丢失: %+v", name, sel.Where)
		}
		assertFullConsume(t, sel, sql)
	}

	// PG 未声明顶层 WITHIN 边界：within 作列名/别名仍可解析
	p := new(pgsql.PgsqlParser)
	sel := parseSelect(t, p, "SELECT x within FROM t")
	assertTables(t, sel, "t")
	if len(sel.Items) != 1 || sel.Items[0].Alias != "within" {
		t.Errorf("pg within 别名解析异常: %+v", sel.Items)
	}
}
