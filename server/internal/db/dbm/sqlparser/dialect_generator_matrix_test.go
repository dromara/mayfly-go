package sqlparser_test

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// TestAllDialectsGeneratorRoundTrip 全量方言生成器保真自测：
// 解析 → 生成 → 关键子句不丢失 → 生成 SQL 可被同方言再次完整解析，且结构化字段一致。
func TestAllDialectsGeneratorRoundTrip(t *testing.T) {
	dialects := matrixDialectMap()

	type genCase struct {
		name    string
		dialect string
		sql     string
		want    []string
		check   func(t *testing.T, st sqlstmt.Stmt)
	}

	cases := []genCase{
		{
			name: "mysql-backtick-schema-index-hint", dialect: "mysql",
			sql:  "SELECT `id` FROM `db`.`MyTable` `u` USE INDEX (idx1) WHERE u.id > 1",
			want: []string{"`db`.`MyTable`", "USE INDEX (idx1)", "WHERE u.id > 1"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || sel.From[0].Schema != "db" || sel.From[0].Name != "MyTable" ||
					sel.From[0].Alias != "u" || !sel.From[0].IndexHint || !sel.From[0].BacktickQuoted {
					t.Errorf("mysql 生成后重解析表引用异常: %+v", sel.From)
				}
			},
		},
		{
			name: "mysql-straight-join", dialect: "mysql",
			sql:  "SELECT t1.id FROM t1 STRAIGHT_JOIN t2 ON t1.id = t2.id",
			want: []string{"STRAIGHT_JOIN t2 ON t1.id = t2.id"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureStraightJoin {
					t.Errorf("STRAIGHT_JOIN 生成后重解析异常: %+v", sel.Joins)
				}
			},
		},
		{
			name: "pgsql-distinct-on", dialect: "pgsql",
			sql:  "SELECT DISTINCT ON (a, b) a, b, c FROM t ORDER BY a, b",
			want: []string{"SELECT DISTINCT ON (a, b) a, b, c FROM t ORDER BY a, b"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.DistinctOn != "a, b" || !sel.Distinct {
					t.Errorf("DISTINCT ON 生成后重解析异常: %+v", sel)
				}
			},
		},
		{
			name: "pgsql-join-using", dialect: "pgsql",
			sql:  "SELECT t1.id FROM t1 JOIN t2 USING (id) WHERE t1.a = 1",
			want: []string{"JOIN t2 USING (id)", "WHERE t1.a = 1"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || strings.Join(sel.Joins[0].Using, ",") != "id" {
					t.Errorf("USING 生成后重解析异常: %+v", sel.Joins)
				}
			},
		},
		{
			name: "pgsql-lateral", dialect: "pgsql",
			sql:  "SELECT t1.id FROM t1 JOIN LATERAL (SELECT id FROM t2) s ON true",
			want: []string{"LATERAL (SELECT id FROM t2) s"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || !sel.Joins[0].Table.Lateral || sel.Joins[0].Table.Subquery == nil {
					t.Errorf("LATERAL 生成后重解析异常: %+v", sel.Joins)
				}
			},
		},
		{
			name: "pgsql-order-nulls", dialect: "pgsql",
			sql:  "SELECT id FROM t ORDER BY a DESC NULLS LAST, b NULLS FIRST",
			want: []string{"ORDER BY a DESC NULLS LAST, b NULLS FIRST"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.OrderBy) != 2 || sel.OrderBy[0].Nulls != "LAST" || sel.OrderBy[1].Nulls != "FIRST" {
					t.Errorf("ORDER BY NULLS 生成后重解析异常: %+v", sel.OrderBy)
				}
			},
		},
		{
			name: "pgsql-grouped-union", dialect: "pgsql",
			sql:  "(SELECT a FROM t1) UNION ALL (SELECT a FROM t2)",
			want: []string{"(SELECT a FROM t1) UNION ALL (SELECT a FROM t2)"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if !sel.Parenthesized || len(sel.Unions) != 1 || !sel.Unions[0].Grouped {
					t.Errorf("括号集合操作重解析异常: parenthesized=%v unions=%+v", sel.Parenthesized, sel.Unions)
				}
			},
		},
		{
			name: "pgsql-select-into", dialect: "pgsql",
			sql:  "SELECT id INTO bak_users FROM users WHERE id > 1",
			want: []string{"SELECT id INTO bak_users FROM users WHERE id > 1"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if !sel.Into || sel.IntoText == "" || sel.Where == nil {
					t.Errorf("SELECT INTO 重解析异常: into=%v text=%q where=%+v", sel.Into, sel.IntoText, sel.Where)
				}
			},
		},
		{
			name: "oracle-hierarchic", dialect: "oracle",
			sql:  "SELECT id FROM t START WITH pid IS NULL CONNECT BY NOCYCLE PRIOR id = pid",
			want: []string{"START WITH pid IS NULL", "CONNECT BY NOCYCLE PRIOR id = pid"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.Hierarchic == nil || !sel.Hierarchic.NoCycle {
					t.Errorf("层次查询重解析异常: %+v", sel.Hierarchic)
				}
			},
		},
		{
			name: "oracle-pivot", dialect: "oracle",
			sql:  "SELECT id FROM t PIVOT (SUM(x) FOR y IN ('a','b')) p",
			want: []string{"PIVOT (SUM(x) FOR y IN ('a','b')) p"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Pivot || sel.From[0].PivotText == "" || sel.From[0].Alias != "p" {
					t.Errorf("PIVOT 重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "oracle-flashback", dialect: "oracle",
			sql:  "SELECT id FROM t AS OF TIMESTAMP '2024-01-01 00:00:00'",
			want: []string{"AS OF TIMESTAMP '2024-01-01 00:00:00'"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Flashback || sel.From[0].FlashbackText == "" {
					t.Errorf("闪回查询重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "oracle-model", dialect: "oracle",
			sql:  "SELECT id FROM t WHERE x = 1 MODEL DIMENSION BY (id) MEASURES (v)",
			want: []string{"MODEL DIMENSION BY (id) MEASURES (v)"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if !sel.Model || sel.ModelText == "" {
					t.Errorf("MODEL 重解析异常: flag=%v text=%q", sel.Model, sel.ModelText)
				}
			},
		},
		{
			name: "oracle-derived-pivot", dialect: "oracle",
			sql:  `SELECT "DEV", "OPS" FROM (SELECT dept, salary FROM t) PIVOT (SUM(salary) FOR dept IN ('dev' AS dev, 'ops' AS ops))`,
			want: []string{"FROM (SELECT dept, salary FROM t) PIVOT (SUM(salary) FOR dept IN ('dev' AS dev, 'ops' AS ops))"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Pivot || sel.From[0].PivotText == "" || sel.From[0].Subquery == nil {
					t.Errorf("派生表 PIVOT 重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "oracle-model-after-from", dialect: "oracle",
			sql:  "SELECT id, salary FROM t MODEL DIMENSION BY (id) MEASURES (salary) RULES (salary[1] = 1000) ORDER BY id",
			want: []string{"MODEL DIMENSION BY (id) MEASURES (salary) RULES (salary[1] = 1000)", "ORDER BY id"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || sel.From[0].Name != "t" || !sel.Model ||
					!strings.Contains(sel.ModelText, "RULES (salary[1] = 1000)") {
					t.Errorf("FROM 后 MODEL 重解析异常: from=%+v model=%q", sel.From, sel.ModelText)
				}
			},
		},
		{
			name: "dm-pivot", dialect: "dm",
			sql:  "SELECT id FROM t PIVOT (SUM(x) FOR y IN ('a','b')) p",
			want: []string{"PIVOT (SUM(x) FOR y IN ('a','b')) p"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Pivot || sel.From[0].Alias != "p" {
					t.Errorf("DM PIVOT 重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "mssql-bracket-schema-nolock", dialect: "mssql",
			sql:  "SELECT id FROM [dbo].[MyTable] WITH (NOLOCK) WHERE id > 1",
			want: []string{"[dbo].[MyTable]", "WITH (NOLOCK)", "WHERE id > 1"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || sel.From[0].Schema != "dbo" || sel.From[0].Name != "MyTable" ||
					!sel.From[0].BracketQuoted || !sel.From[0].NoLock {
					t.Errorf("T-SQL 表提示重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "mssql-top", dialect: "mssql",
			sql:  "SELECT TOP 10 id FROM t",
			want: []string{"SELECT TOP 10 id FROM t"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.Limit == nil || sel.Limit.Count != 10 {
					t.Errorf("TOP 重解析异常: %+v", sel.Limit)
				}
			},
		},
		{
			name: "mssql-cross-apply-subquery", dialect: "mssql",
			sql:  "SELECT t1.id FROM t1 CROSS APPLY (SELECT TOP 1 id FROM t2 WHERE t2.id = t1.id) x",
			want: []string{"CROSS APPLY (SELECT TOP 1 id FROM t2 WHERE t2.id = t1.id) x"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureCrossApply || sel.Joins[0].Table.Subquery == nil {
					t.Errorf("CROSS APPLY 重解析异常: %+v", sel.Joins)
				}
			},
		},
		{
			name: "mssql-cross-apply-tvf", dialect: "mssql",
			sql:  "SELECT t1.id FROM t1 CROSS APPLY fn_split(t1.id) x",
			want: []string{"CROSS APPLY fn_split(t1.id) x"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureCrossApply || !strings.Contains(sel.Joins[0].Text, "fn_split") {
					t.Errorf("APPLY TVF 重解析异常: %+v", sel.Joins)
				}
			},
		},
		{
			name: "mssql-outer-apply", dialect: "mssql",
			sql:  "SELECT t1.id FROM t1 OUTER APPLY (SELECT TOP 1 id FROM t2 WHERE t2.id = t1.id) x",
			want: []string{"OUTER APPLY (SELECT TOP 1 id FROM t2 WHERE t2.id = t1.id) x"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureCrossApply || sel.Joins[0].Kind != sqlstmt.JoinKindLeft {
					t.Errorf("OUTER APPLY 重解析异常: %+v", sel.Joins)
				}
			},
		},
		{
			name: "mssql-tablesample", dialect: "mssql",
			sql:  "SELECT id FROM t TABLESAMPLE (10 PERCENT) WHERE id > 1",
			want: []string{"TABLESAMPLE (10 PERCENT)"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Sample || sel.Where == nil {
					t.Errorf("TABLESAMPLE 重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "sqlite-bracket", dialect: "sqlite",
			sql:  "SELECT id FROM [t] WHERE a = 1",
			want: []string{"FROM \"t\"", "WHERE a = 1"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || sel.From[0].Name != "t" || !sel.From[0].DoubleQuoted {
					t.Errorf("SQLite 方括号重解析异常: %+v", sel.From)
				}
			},
		},
		{
			name: "clickhouse-complex", dialect: "clickhouse",
			sql:  "SELECT id FROM t FINAL PREWHERE a > 0 WHERE b = 1 ARRAY JOIN arr AS x SETTINGS max_threads = 4 LIMIT 10",
			want: []string{"FINAL", "ARRAY JOIN arr AS x", "PREWHERE a > 0", "WHERE b = 1", "LIMIT 10", "SETTINGS max_threads = 4"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Final || !sel.ArrayJoin ||
					sel.Prewhere == nil || !strings.Contains(sel.Settings, "max_threads") ||
					sel.Limit == nil || sel.Limit.Count != 10 {
					t.Errorf("ClickHouse 复杂子句重解析异常: %+v", sel)
				}
			},
		},
		{
			name: "clickhouse-global-join", dialect: "clickhouse",
			sql:  "SELECT t1.id FROM t1 GLOBAL JOIN t2 ON t1.id = t2.id",
			want: []string{"GLOBAL JOIN t2"},
			check: func(t *testing.T, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || !sel.Joins[0].Global {
					t.Errorf("GLOBAL JOIN 重解析异常: %+v", sel.Joins)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := dialects[tc.dialect]
			stmt := mustParseMatrix(t, d, tc.sql)
			gen := sqlparser.NewSQLGenerator(d.cfg)
			out := gen.GenerateStmt(stmt)
			if strings.TrimSpace(out) == "" {
				t.Fatalf("生成结果为空")
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("生成 SQL 缺少 %q:\n got=%q", w, out)
				}
			}
			// 再解析生成结果，确保生成语法合法且结构化字段保持一致
			stmt2 := mustParseMatrix(t, d, out)
			if tc.check != nil {
				tc.check(t, stmt2)
			}
		})
	}
}

// TestGeneratorIdentifierQuoting 标识符引用保真：源 SQL 显式引用表名时保留引用，
// 且跨方言生成时改用目标方言引用符（不把反引号带到 PostgreSQL）。
func TestGeneratorIdentifierQuoting(t *testing.T) {
	dialects := matrixDialectMap()
	cases := []struct {
		name    string
		dialect string
		sql     string
		want    string
	}{
		{"mysql", "mysql", "SELECT id FROM `MyTable`", "`MyTable`"},
		{"pgsql", "pgsql", `SELECT id FROM "MyTable"`, `"MyTable"`},
		{"mssql", "mssql", "SELECT id FROM [MyTable]", "[MyTable]"},
		{"sqlite", "sqlite", "SELECT id FROM [MyTable]", `"MyTable"`},
		{"clickhouse", "clickhouse", "SELECT id FROM `MyTable`", "`MyTable`"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := dialects[tc.dialect]
			stmt := mustParseMatrix(t, d, tc.sql)
			out := sqlparser.NewSQLGenerator(d.cfg).GenerateStmt(stmt)
			if !strings.Contains(out, tc.want) {
				t.Errorf("表名引用未保留 %q: %q", tc.want, out)
			}
		})
	}

	// 跨方言：MySQL 反引号表名用 PG 生成器应变为双引号（保持大小写语义）
	my := dialects["mysql"]
	stmt := mustParseMatrix(t, my, "SELECT id FROM `MyTable`")
	out := sqlparser.NewSQLGenerator(matrixDialectMap()["pgsql"].cfg).GenerateStmt(stmt)
	if !strings.Contains(out, `"MyTable"`) {
		t.Errorf("跨方言表名引用转换异常: %q", out)
	}
	if strings.Contains(out, "`") {
		t.Errorf("PG 生成结果不应含反引号: %q", out)
	}
}

// TestGeneratorNonSelectReplay 非 SELECT 语句原样回放（不丢方言特有子句）
func TestGeneratorNonSelectReplay(t *testing.T) {
	dialects := matrixDialectMap()
	cases := []struct {
		dialect string
		sql     string
	}{
		{"mysql", "INSERT INTO t (a) VALUES (1) ON DUPLICATE KEY UPDATE a = 2"},
		{"mysql", "REPLACE INTO t (a) VALUES (1)"},
		{"pgsql", "INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO NOTHING RETURNING id"},
		{"sqlite", "REPLACE INTO t (id) VALUES (1)"},
		{"sqlite", "INSERT OR REPLACE INTO t (id) VALUES (1) RETURNING id"},
		{"mssql", "INSERT INTO t (a) OUTPUT inserted.id VALUES (1)"},
		{"oracle", "MERGE INTO t USING s ON (t.id = s.id) WHEN MATCHED THEN UPDATE SET t.v = s.v"},
		{"clickhouse", "INSERT INTO t (a) VALUES (1)"},
	}
	for _, tc := range cases {
		t.Run(tc.dialect+"/"+tc.sql, func(t *testing.T) {
			d := dialects[tc.dialect]
			stmt := mustParseMatrix(t, d, tc.sql)
			out := sqlparser.NewSQLGenerator(d.cfg).GenerateStmt(stmt)
			if normalizeSQL(out) != strings.TrimSuffix(normalizeSQL(tc.sql), ";") {
				t.Errorf("非 SELECT 未原样回放:\n got=%q\nwant=%q", out, tc.sql)
			}
		})
	}
}
