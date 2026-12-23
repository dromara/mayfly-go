package sqlexec

import (
	"context"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func starSelect() *sqlstmt.SelectStmt {
	return &sqlstmt.SelectStmt{
		Items: []sqlstmt.SelectItem{{Kind: sqlstmt.SelectItemStar}},
		From:  []sqlstmt.TableRef{{Name: "t_user"}},
	}
}

// rowFilterCheckAcl 只覆写 check-only 需要的两个方法；其余能力由 nil 嵌入接口占位。
type rowFilterCheckAcl struct {
	TableAclGate
	filters  map[string][]string
	rowRules bool
}

func (f *rowFilterCheckAcl) RowFilters(context.Context, string, []string) (map[string][]string, error) {
	return f.filters, nil
}

func (f *rowFilterCheckAcl) HasRowRules(context.Context, string) (bool, error) {
	return f.rowRules, nil
}

// TestApplyRowFiltersForCheckNeverRewritesAndRejects 预检入口拿不到改写后的 SQL：
// 命中行谓词必须拒绝，否则调用方执行原 SQL 等于绕过；不可解析语句存在行规则时同样拒绝。
func TestApplyRowFiltersForCheckNeverRewritesAndRejects(t *testing.T) {
	param := &sqlExecParam{
		DbConn: &dbi.DbConn{Info: &dbi.DbInfo{InstanceCode: "inst_1", DbCode: "db_1"}},
		SQL:    "SELECT * FROM t_user",
		Stmt:   starSelect(),
	}
	app := &DbSQLExecAppImpl{tableAcl: &rowFilterCheckAcl{filters: map[string][]string{"t_user": {"tenant_id = 1"}}}}
	require.Error(t, app.applyRowFiltersForCheck(context.Background(), param, []string{"t_user"}, true))
	require.Equal(t, "SELECT * FROM t_user", param.SQL, "check-only 不得改写待执行 SQL")

	app.tableAcl = &rowFilterCheckAcl{}
	require.NoError(t, app.applyRowFiltersForCheck(context.Background(), param, []string{"t_user"}, true))

	app.tableAcl = &rowFilterCheckAcl{rowRules: true}
	require.Error(t, app.applyRowFiltersForCheck(context.Background(), param, nil, false),
		"不可解析语句无法证明不涉及受行规则保护的表，必须拒绝")
}

// rowFilterTestConfig 按测试使用的解析器取对应方言词法能力表（仅测试辅助）。
func rowFilterTestConfig(parser sqlparser.SQLParser) tokenizer.DialectConfig {
	switch parser.(type) {
	case *mysql.MysqlParser:
		return mysql.Config
	case *oracle.OracleParser:
		return oracle.Config
	case *mssql.MssqlParser:
		return mssql.Config
	default:
		return tokenizer.StdConfig
	}
}

func parseWith(t *testing.T, parser sqlparser.SQLParser, sql string) sqlstmt.Stmt {
	t.Helper()
	stmt, err := parser.Parse(sql)
	require.NoError(t, err)
	require.NotNil(t, stmt)
	return stmt
}

// TestRewriteRowFilteredSelectSupportedShapes 单表 SELECT 的 WHERE 注入：
// 投影/聚合/排序/分页原样保留，谓词只 AND 进 WHERE，且原 WHERE 必须整体括起。
func TestRewriteRowFilteredSelectSupportedShapes(t *testing.T) {
	filter := []string{"tenant_id = 'a'"}
	cases := []struct {
		name    string
		parser  sqlparser.SQLParser
		sql     string
		filters []string
		want    string
	}{
		{
			name: "plain select star", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user", filters: filter,
			want: "SELECT * FROM t_user WHERE (tenant_id = 'a')",
		},
		{
			name: "existing where wrapped", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user WHERE age > 18;", filters: filter,
			want: "SELECT * FROM t_user WHERE (age > 18) AND (tenant_id = 'a')",
		},
		{
			name: "multiple filters", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user WHERE age > 18", filters: []string{"tenant_id = 'a'", "deleted = 0"},
			want: "SELECT * FROM t_user WHERE (age > 18) AND (tenant_id = 'a') AND (deleted = 0)",
		},
		{
			name: "explicit columns", parser: &mysql.MysqlParser{}, sql: "SELECT id, name FROM t_user", filters: filter,
			want: "SELECT id, name FROM t_user WHERE (tenant_id = 'a')",
		},
		{
			name: "count star", parser: &mysql.MysqlParser{}, sql: "SELECT COUNT(*) count FROM `t_user`", filters: filter,
			want: "SELECT COUNT(*) count FROM `t_user` WHERE (tenant_id = 'a')",
		},
		{
			name: "page limit comma", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM `t_ai_memory`  LIMIT 0, 25;", filters: filter,
			want: "SELECT * FROM `t_ai_memory` WHERE (tenant_id = 'a') LIMIT 0, 25",
		},
		{
			name: "where order limit", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user WHERE age > 18 ORDER BY id DESC, name LIMIT 0, 25;", filters: filter,
			want: "SELECT * FROM t_user WHERE (age > 18) AND (tenant_id = 'a') ORDER BY id DESC, name LIMIT 0, 25",
		},
		{
			name: "qualified order by", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user ORDER BY t_user.id DESC LIMIT 10", filters: filter,
			want: "SELECT * FROM t_user WHERE (tenant_id = 'a') ORDER BY t_user.id DESC LIMIT 10",
		},
		{
			name: "or precedence isolated", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user WHERE age > 18 OR name = 'x'", filters: filter,
			want: "SELECT * FROM t_user WHERE (age > 18 OR name = 'x') AND (tenant_id = 'a')",
		},
		{
			name: "where literal order by", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user WHERE note = 'order by x'", filters: filter,
			want: "SELECT * FROM t_user WHERE (note = 'order by x') AND (tenant_id = 'a')",
		},
		{
			name: "literal keywords are not structure", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user WHERE note = 'select join union # --'", filters: filter,
			want: "SELECT * FROM t_user WHERE (note = 'select join union # --') AND (tenant_id = 'a')",
		},
		{
			name: "column name contains select", parser: &mysql.MysqlParser{}, sql: "SELECT selection FROM t_user", filters: filter,
			want: "SELECT selection FROM t_user WHERE (tenant_id = 'a')",
		},
		{
			name: "mysql limit offset", parser: &mysql.MysqlParser{}, sql: "SELECT * FROM t_user LIMIT 15 OFFSET 30", filters: filter,
			want: "SELECT * FROM t_user WHERE (tenant_id = 'a') LIMIT 15 OFFSET 30",
		},
		{
			name: "oracle offset fetch", parser: &oracle.OracleParser{}, sql: "SELECT * FROM t_user WHERE status = 1 ORDER BY id OFFSET 20 ROWS FETCH NEXT 10 ROWS ONLY", filters: filter,
			want: "SELECT * FROM t_user WHERE (status = 1) AND (tenant_id = 'a') ORDER BY id OFFSET 20 ROWS FETCH NEXT 10 ROWS ONLY",
		},
		{
			name: "mssql offset fetch", parser: &mssql.MssqlParser{}, sql: "SELECT * FROM t_user ORDER BY id OFFSET 0 ROWS FETCH NEXT 25 ROWS ONLY", filters: filter,
			want: "SELECT * FROM t_user WHERE (tenant_id = 'a') ORDER BY id OFFSET 0 ROWS FETCH NEXT 25 ROWS ONLY",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stmt := parseWith(t, c.parser, c.sql)
			got, ok := rewriteRowFilteredSelect(c.sql, stmt, c.filters, rowFilterTestConfig(c.parser))
			require.True(t, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestRewriteRowFilteredSelectRejectsUnsafeShapes(t *testing.T) {
	filter := []string{"tenant_id = 'a'"}
	cases := []struct {
		name   string
		parser sqlparser.SQLParser
		sql    string
	}{
		{"join", &mysql.MysqlParser{}, "SELECT * FROM t_user u JOIN t_order o ON u.id = o.uid"},
		{"comma from", &mysql.MysqlParser{}, "SELECT * FROM t_user, t_order"},
		{"subquery", &mysql.MysqlParser{}, "SELECT * FROM t_user WHERE id IN (SELECT id FROM t_order)"},
		{"cte", &mysql.MysqlParser{}, "WITH x AS (SELECT * FROM t_user) SELECT * FROM x"},
		{"derived table", &mysql.MysqlParser{}, "SELECT * FROM (SELECT * FROM t_user) x"},
		{"group by", &mysql.MysqlParser{}, "SELECT tenant_id, COUNT(*) FROM t_user GROUP BY tenant_id"},
		{"having", &mysql.MysqlParser{}, "SELECT tenant_id, COUNT(*) FROM t_user GROUP BY tenant_id HAVING COUNT(*) > 1"},
		{"union", &mysql.MysqlParser{}, "SELECT * FROM t_user UNION SELECT * FROM t_order"},
		{"update", &mysql.MysqlParser{}, "UPDATE t_user SET name = 'x'"},
		{"delete", &mysql.MysqlParser{}, "DELETE FROM t_user WHERE id = 1"},
		{"top limit", &mssql.MssqlParser{}, "SELECT TOP 10 * FROM t_user"},
		{"into", &mysql.MysqlParser{}, "SELECT * INTO t_copy FROM t_user"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stmt, err := c.parser.Parse(c.sql)
			if err != nil || stmt == nil {
				return // 解析失败同样 fail-closed
			}
			_, ok := rewriteRowFilteredSelect(c.sql, stmt, filter, rowFilterTestConfig(c.parser))
			assert.False(t, ok)
		})
	}

	_, ok := rewriteRowFilteredSelect("SELECT * FROM t_user", starSelect(), nil, mysql.Config)
	assert.False(t, ok, "empty filter")
}

func TestRewriteRowFilteredSelectRejectsCommentsAndHints(t *testing.T) {
	for _, sql := range []string{
		"SELECT * FROM t_user -- comment",
		"SELECT * FROM t_user /* hint */",
		"SELECT * FROM t_user FOR UPDATE",
		"SELECT * FROM t_user FOR SHARE",
		"SELECT * FROM t_user LOCK IN SHARE MODE",
	} {
		_, ok := rewriteRowFilteredSelect(sql, starSelect(), []string{"1=1"}, mysql.Config)
		assert.False(t, ok, sql)
	}
}

// TestRowFilterSQLSafeLexicalBoundaries 词法检查只认字符串/引用标识符之外的结构关键字：
// 字面量与列名里的 select/join/#/-- 不得误拒；注释/多语句/未闭合引号/换行分隔的 UNION 必须拒绝。
func TestRowFilterSQLSafeLexicalBoundaries(t *testing.T) {
	safe := []string{
		"SELECT * FROM t_user WHERE note = 'select'",
		"SELECT selection FROM t_user",
		"SELECT * FROM t_user WHERE msg = 'a join b union c'",
		"SELECT * FROM t_user WHERE tag = '#1 -- not comment'",
		"SELECT * FROM t_user WHERE note = 'it''s select'",
		"SELECT * FROM t_user WHERE path = 'C:\\temp'",
		"SELECT * FROM `select` WHERE `order` = 1",
	}
	for _, sql := range safe {
		assert.True(t, rowFilterSQLSafe(sql, mysql.Config), sql)
	}
	unsafe := []string{
		"SELECT * FROM t_user -- comment",
		"SELECT * FROM t_user # comment",
		"SELECT * FROM t_user /* hint */",
		"SELECT * FROM t_user; DELETE FROM t_user",
		"SELECT * FROM t_user WHERE a = 'unterminated",
		"SELECT * FROM t_user FOR UPDATE",
		"SELECT * FROM t_user FOR SHARE",
		"SELECT * FROM t_user UNION SELECT * FROM t_order",
		"SELECT * FROM t_user\nUNION\nSELECT * FROM t_order",
		"SELECT * FROM t_user WHERE id IN (SELECT id FROM t_order)",
		"WITH x AS (SELECT * FROM t_user) SELECT * FROM x",
		"SELECT * FROM t_user LOCK IN SHARE MODE",
	}
	for _, sql := range unsafe {
		assert.False(t, rowFilterSQLSafe(sql, mysql.Config), sql)
	}
}

// TestRowFilterSQLSafeDialectRegions 词法层按方言能力表识别字面量与注释边界：
// 方言专属字面量里的关键字/注释符不再误拦；真正的注释与未闭合区域仍 fail-closed。
func TestRowFilterSQLSafeDialectRegions(t *testing.T) {
	cases := []struct {
		name string
		cfg  tokenizer.DialectConfig
		sql  string
		safe bool
	}{
		{"mysql double-quote string", mysql.Config, `SELECT * FROM t_user WHERE note = "select join union"`, true},
		{"mysql arithmetic double dash", mysql.Config, "SELECT * FROM t_user WHERE tax = 100--2", true},
		{"pg double dash is comment", pgsql.Config, "SELECT * FROM t_user WHERE tax = 100--2", false},
		{"mysql hash comment", mysql.Config, "SELECT * FROM t_user # comment", false},
		{"pg hash operator", pgsql.Config, "SELECT * FROM t_user WHERE flags # 1 = 1", true},
		{"mssql temp table", mssql.Config, "SELECT * FROM #tmp WHERE id = 1", true},
		{"mysql hash rejects temp table", mysql.Config, "SELECT * FROM #tmp WHERE id = 1", false},
		{"pg dollar quote", pgsql.Config, `SELECT * FROM t_user WHERE body = $$select join union; -- it's$$`, true},
		{"pg dollar quote unclosed", pgsql.Config, `SELECT * FROM t_user WHERE body = $$select join union; -- it's`, false},
		{"pg escape string", pgsql.Config, `SELECT * FROM t_user WHERE body = E'it\'s join; --'`, true},
		{"pg escape string unclosed", pgsql.Config, `SELECT * FROM t_user WHERE body = E'it\'s`, false},
		{"oracle q quote", oracle.Config, `SELECT * FROM t_user WHERE note = q'[it's select join; --]'`, true},
		{"oracle q quote unclosed", oracle.Config, `SELECT * FROM t_user WHERE note = q'[it's select join; --]`, false},
		{"oracle standard string doubling", oracle.Config, `SELECT * FROM t_user WHERE note = 'it''s join'`, true},
		{"pg nested block comment rejected", pgsql.Config, `SELECT * FROM t_user /* outer /* inner */ */`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.safe, rowFilterSQLSafe(c.sql, c.cfg), c.sql)
		})
	}
}

func TestRewriteRowFilteredSelectRejectsWhereTextMismatch(t *testing.T) {
	stmt := starSelect()
	stmt.Where = &sqlstmt.Expr{Text: "id = 1"}
	// AST 的 WHERE 与原文对不上（解析器静默截断/合并 PREWHERE 等）时不得猜测注入位置
	_, ok := rewriteRowFilteredSelect("SELECT * FROM t_user WHERE other = 2", stmt, []string{"tenant_id = 'a'"}, mysql.Config)
	assert.False(t, ok)
}

func TestRewriteRowFilteredSelectRejectsMissingOrderOrLimitText(t *testing.T) {
	orderStmt := starSelect()
	orderStmt.OrderBy = []sqlstmt.OrderByItem{{Text: "id"}}
	_, ok := rewriteRowFilteredSelect("SELECT * FROM t_user ORDER BY id", orderStmt, []string{"tenant_id = 'a'"}, mysql.Config)
	assert.False(t, ok, "缺少 ORDER BY 原文时不得回放")

	limitStmt := starSelect()
	limitStmt.Limit = &sqlstmt.Limit{Count: 10}
	_, ok = rewriteRowFilteredSelect("SELECT * FROM t_user LIMIT 10", limitStmt, []string{"tenant_id = 'a'"}, mysql.Config)
	assert.False(t, ok, "缺少行限制原文时不得回放")
}
