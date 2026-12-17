package itest

// sqlparser 真库兼容性集成测试：不连真实服务端，7 方言的解析/生成矩阵只能证明内部自洽；
// 本文件把每种本地可达方言的「解析 → 生成 → 重解析 → 真实服务端执行」串起来，
// 用原始 SQL 与生成 SQL 的结果集逐行比对，验证生成器产出的语法与语义在真实数据库上成立。
//
// 覆盖边界：DM 本地无实例，不在此文件伪造通过；其余 MySQL/PostgreSQL/Oracle/MSSQL/SQLite/ClickHouse
// 均在各自真实实例（SQLite 为内嵌文件库）上执行。

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/ititest/scratchclean"
)

const realSQLTable = "sp_it_emp"

type realSQLQuery struct {
	name string
	sql  string
	want [][]string // 非 nil 时校验真实服务端返回的期望结果（按列顺序归一化后）
}

// clickhouseConn 连接本地 ClickHouse；Mayfly IT 以随机临时库隔离（见 scratchclean）。
func clickhouseConn(t *testing.T) *dbi.DbConn {
	t.Helper()
	conn, err := scratchclean.Conn(itCtx(), &dbi.DbInfo{
		Type: "clickhouse", Host: "127.0.0.1", Port: 9000,
		Username: "default", Password: "mayfly123",
		Database: "mayfly_clickhouse_it",
	})
	if err != nil {
		scratchclean.SkipOrRequire(t, "clickhouse", err.Error())
	}
	if err = conn.Ping(); err != nil {
		_ = conn.Close()
		scratchclean.SkipOrRequire(t, "clickhouse", err.Error())
	}
	return conn
}

// TestITSqlParserRealDialectSQL 六方言真实服务端语法兼容性与生成保真。
func TestITSqlParserRealDialectSQL(t *testing.T) {
	dialects := []struct {
		name string
		conn func(*testing.T) *dbi.DbConn
	}{
		{"mysql", mysqlConn},
		{"postgres", pgConn},
		{"oracle", oracleConn},
		{"mssql", gcMssqlConn},
		{"sqlite", sqliteConn},
		{"clickhouse", clickhouseConn},
	}
	for _, d := range dialects {
		d := d
		t.Run(d.name, func(t *testing.T) {
			conn := d.conn(t)
			defer func() { _ = conn.Close() }()
			if err := dropRealSQLFixture(conn, d.name); err != nil {
				t.Fatalf("[%s] 预清理测试表失败: %v", d.name, err)
			}
			for _, stmt := range realSQLFixtureDDL(d.name) {
				mustExec(t, conn, stmt)
			}
			defer func() {
				if err := dropRealSQLFixture(conn, d.name); err != nil {
					t.Errorf("[%s] 清理测试表失败: %v", d.name, err)
				}
			}()

			runRealSQLQueries(t, conn, realSQLQueries(d.name))
			runRealSQLPagination(t, conn)
		})
	}
}

func runRealSQLQueries(t *testing.T, conn *dbi.DbConn, queries []realSQLQuery) {
	t.Helper()
	parser := conn.GetDialect().GetSQLParser()
	require.NotNil(t, parser, "方言必须提供 SQLParser")
	cfg := conn.LexConfig()
	splitter := sqlparser.NewSplitter(cfg)
	gen := sqlparser.NewSQLGenerator(cfg)

	for _, q := range queries {
		q := q
		t.Run(q.name, func(t *testing.T) {
			stmt, err := parser.Parse(q.sql)
			require.NoError(t, err, "解析失败: %s", q.sql)
			require.NotNil(t, stmt)

			gotType, err := parser.ClassifyStmt(q.sql)
			require.NoError(t, err)
			require.Equal(t, sqlstmt.StmtTypeSelect, gotType)
			require.Equal(t, sqlstmt.StmtTypeSelect, sqlparser.Classify(parser, splitter, q.sql, stmt, nil))

			generated := gen.GenerateStmt(stmt)
			require.NotEmpty(t, generated)
			reparsed, err := parser.Parse(generated)
			require.NoError(t, err, "生成 SQL 在解析器侧不可回读: %s", generated)
			require.Equal(t, generated, gen.GenerateStmt(reparsed), "生成 SQL 非幂等: %s", generated)

			origRows, origCols := realSQLQueryRows(t, conn, q.sql)
			genRows, genCols := realSQLQueryRows(t, conn, generated)
			require.Equal(t, origCols, genCols, "原始/生成 SQL 列不一致，生成 SQL: %s", generated)
			require.Equal(t, origRows, genRows, "原始/生成 SQL 结果不一致，生成 SQL: %s", generated)
			require.NotEmpty(t, genRows, "样例查询应返回数据: %s", q.sql)
			if q.want != nil {
				require.Equal(t, q.want, genRows, "真实服务端结果与预期不符，生成 SQL: %s", generated)
			}
		})
	}
}

func runRealSQLPagination(t *testing.T, conn *dbi.DbConn) {
	t.Helper()
	parser := conn.GetDialect().GetSQLParser()
	base := "SELECT id FROM " + realSQLTable + " ORDER BY id"
	cases := []struct {
		name          string
		offset, limit int64
		want          [][]string
	}{
		{"offset-limit", 1, 2, [][]string{{"2"}, {"3"}}},
		{"limit-only", 0, 2, [][]string{{"1"}, {"2"}}},
		{"offset-only", 2, 0, [][]string{{"3"}, {"4"}}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run("pagination-"+tc.name, func(t *testing.T) {
			rewritten, err := parser.RewritePagination(base, tc.offset, tc.limit)
			require.NoError(t, err)
			require.NotEqual(t, base, rewritten)

			stmt, err := parser.Parse(rewritten)
			require.NoError(t, err, "分页改写结果不可解析: %s", rewritten)
			require.NotNil(t, stmt)
			typ, err := parser.ClassifyStmt(rewritten)
			require.NoError(t, err)
			require.Equal(t, sqlstmt.StmtTypeSelect, typ)

			rows, _ := realSQLQueryRows(t, conn, rewritten)
			require.Equal(t, tc.want, rows, "分页结果不符: %s", rewritten)
		})
	}
}

func realSQLQueryRows(t *testing.T, conn *dbi.DbConn, query string) ([][]string, []string) {
	t.Helper()
	cols, rows, err := conn.Query(query)
	require.NoError(t, err, "真实服务端执行失败: %s", query)
	names := make([]string, len(cols))
	for i, col := range cols {
		names[i] = strings.ToLower(col.Name)
	}
	matrix := make([][]string, 0, len(rows))
	for ri, row := range rows {
		vals := make([]string, len(cols))
		for ci, col := range cols {
			val, ok := row[col.Key]
			if !ok {
				t.Fatalf("第 %d 行缺少列 %q（SQL: %s）", ri, col.Key, query)
			}
			vals[ci] = realSQLCellString(val)
		}
		matrix = append(matrix, vals)
	}
	return matrix, names
}

// realSQLCellString 归一化不同驱动对同一值的表示差异（int64/uint64/[]byte/数值字符串）。
func realSQLCellString(v any) string {
	if v == nil {
		return "<nil>"
	}
	v = normalizeDbValue(v)
	switch x := v.(type) {
	case int:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	if f, ok := toFloat(v); ok {
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	return fmt.Sprintf("%v", v)
}

func dropRealSQLFixture(conn *dbi.DbConn, dialect string) error {
	if dialect == "oracle" {
		_, err := conn.Exec("DROP TABLE " + realSQLTable + " PURGE")
		if err != nil && strings.Contains(err.Error(), "ORA-00942") {
			return nil
		}
		return err
	}
	_, err := conn.Exec("DROP TABLE IF EXISTS " + realSQLTable)
	return err
}

func realSQLFixtureDDL(dialect string) []string {
	switch dialect {
	case "mysql", "postgres":
		return []string{
			"CREATE TABLE " + realSQLTable + " (id INT PRIMARY KEY, name VARCHAR(50), dept VARCHAR(20), salary INT, pid INT NULL)",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (1, 'alice', 'dev', 100, NULL), (2, 'bob', 'dev', 200, 1), (3, 'carol', 'ops', 300, 1), (4, 'dave', 'ops', 400, 2)",
		}
	case "sqlite":
		return []string{
			"CREATE TABLE " + realSQLTable + " (id INTEGER PRIMARY KEY, name TEXT, dept TEXT, salary INTEGER, pid INTEGER)",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (1, 'alice', 'dev', 100, NULL), (2, 'bob', 'dev', 200, 1), (3, 'carol', 'ops', 300, 1), (4, 'dave', 'ops', 400, 2)",
		}
	case "mssql":
		return []string{
			"CREATE TABLE " + realSQLTable + " (id INT PRIMARY KEY, name NVARCHAR(50), dept NVARCHAR(20), salary INT, pid INT NULL)",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (1, 'alice', 'dev', 100, NULL), (2, 'bob', 'dev', 200, 1), (3, 'carol', 'ops', 300, 1), (4, 'dave', 'ops', 400, 2)",
		}
	case "oracle":
		return []string{
			"CREATE TABLE " + realSQLTable + " (id NUMBER(10) PRIMARY KEY, name VARCHAR2(50), dept VARCHAR2(20), salary NUMBER(10), pid NUMBER(10))",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (1, 'alice', 'dev', 100, NULL)",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (2, 'bob', 'dev', 200, 1)",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (3, 'carol', 'ops', 300, 1)",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid) VALUES (4, 'dave', 'ops', 400, 2)",
		}
	case "clickhouse":
		return []string{
			"CREATE TABLE " + realSQLTable + " (id UInt64, name String, dept String, salary Int64, pid Nullable(UInt64), tags Array(String)) ENGINE = MergeTree ORDER BY id",
			"INSERT INTO " + realSQLTable + " (id, name, dept, salary, pid, tags) VALUES " +
				"(1, 'alice', 'dev', 100, NULL, ['dev', 'go']), " +
				"(2, 'bob', 'dev', 200, 1, ['dev']), " +
				"(3, 'carol', 'ops', 300, 1, ['ops']), " +
				"(4, 'dave', 'ops', 400, 2, ['ops', 'x'])",
		}
	default:
		return nil
	}
}

func realSQLQueries(dialect string) []realSQLQuery {
	shared := []realSQLQuery{
		{
			name: "filter-order",
			sql:  "SELECT id, salary FROM " + realSQLTable + " WHERE salary >= 200 ORDER BY salary DESC, id ASC",
			want: [][]string{{"4", "400"}, {"3", "300"}, {"2", "200"}},
		},
		{
			name: "group-having",
			sql:  "SELECT dept, COUNT(*) AS cnt, SUM(salary) AS total FROM " + realSQLTable + " GROUP BY dept HAVING SUM(salary) > 100 ORDER BY total DESC",
			want: [][]string{{"ops", "2", "700"}, {"dev", "2", "300"}},
		},
		{
			name: "self-join",
			sql:  "SELECT e1.id, e1.name, e2.name AS next_name FROM " + realSQLTable + " e1 JOIN " + realSQLTable + " e2 ON e2.id = e1.id + 1 WHERE e1.dept = 'dev' ORDER BY e1.id",
			want: [][]string{{"1", "alice", "bob"}, {"2", "bob", "carol"}},
		},
		{
			name: "scalar-subquery",
			sql:  "SELECT id, name FROM " + realSQLTable + " WHERE salary > (SELECT AVG(salary) FROM " + realSQLTable + ") ORDER BY id",
			want: [][]string{{"3", "carol"}, {"4", "dave"}},
		},
		{
			name: "case-coalesce",
			sql:  "SELECT id, CASE WHEN salary >= 300 THEN 'high' ELSE 'low' END AS tier, COALESCE(name, 'unknown') AS nm FROM " + realSQLTable + " ORDER BY id",
			want: [][]string{{"1", "low", "alice"}, {"2", "low", "bob"}, {"3", "high", "carol"}, {"4", "high", "dave"}},
		},
		{
			name: "cte",
			sql:  "WITH dept_totals AS (SELECT dept, SUM(salary) AS total FROM " + realSQLTable + " GROUP BY dept) SELECT dept, total FROM dept_totals ORDER BY total DESC",
			want: [][]string{{"ops", "700"}, {"dev", "300"}},
		},
		{
			name: "window-function",
			sql:  "SELECT id, dept, ROW_NUMBER() OVER (PARTITION BY dept ORDER BY salary DESC) AS rn FROM " + realSQLTable + " ORDER BY id",
			want: [][]string{{"1", "dev", "2"}, {"2", "dev", "1"}, {"3", "ops", "2"}, {"4", "ops", "1"}},
		},
		{
			name: "union-all",
			sql:  "SELECT id, name FROM " + realSQLTable + " WHERE dept = 'dev' UNION ALL SELECT id, name FROM " + realSQLTable + " WHERE dept = 'ops' ORDER BY id",
			want: [][]string{{"1", "alice"}, {"2", "bob"}, {"3", "carol"}, {"4", "dave"}},
		},
		{
			name: "distinct-order",
			sql:  "SELECT DISTINCT dept FROM " + realSQLTable + " ORDER BY dept",
			want: [][]string{{"dev"}, {"ops"}},
		},
	}

	queries := append([]realSQLQuery{}, shared...)
	switch dialect {
	case "mysql":
		queries = append(queries,
			realSQLQuery{
				name: "paren-union-branch-tail",
				sql:  "(SELECT id, salary FROM " + realSQLTable + " WHERE dept = 'dev' ORDER BY salary DESC LIMIT 1) UNION ALL SELECT id, salary FROM " + realSQLTable + " WHERE dept = 'ops' ORDER BY salary DESC LIMIT 1",
				want: [][]string{{"4", "400"}},
			},
			realSQLQuery{
				name: "for-update",
				sql:  "SELECT id FROM " + realSQLTable + " WHERE id = 1 FOR UPDATE",
				want: [][]string{{"1"}},
			},
			realSQLQuery{
				name: "lock-in-share-mode",
				sql:  "SELECT id FROM " + realSQLTable + " WHERE id = 1 LOCK IN SHARE MODE",
				want: [][]string{{"1"}},
			},
			realSQLQuery{
				name: "backtick-quoted",
				sql:  "SELECT `id`, `name` FROM `" + realSQLTable + "` WHERE `id` = 1",
				want: [][]string{{"1", "alice"}},
			},
		)
	case "postgres":
		queries = append(queries,
			realSQLQuery{
				name: "distinct-on",
				sql:  "SELECT DISTINCT ON (dept) id, dept, salary FROM " + realSQLTable + " ORDER BY dept, salary DESC",
				want: [][]string{{"2", "dev", "200"}, {"4", "ops", "400"}},
			},
			realSQLQuery{
				name: "order-nulls-last",
				sql:  "SELECT id, name FROM " + realSQLTable + " ORDER BY salary DESC NULLS LAST, id ASC",
				want: [][]string{{"4", "dave"}, {"3", "carol"}, {"2", "bob"}, {"1", "alice"}},
			},
			realSQLQuery{
				name: "lateral-join",
				sql:  "SELECT e.id, s.name FROM " + realSQLTable + " e JOIN LATERAL (SELECT id, name FROM " + realSQLTable + " x WHERE x.id = e.id + 1) s ON true ORDER BY e.id",
				want: [][]string{{"1", "bob"}, {"2", "carol"}, {"3", "dave"}},
			},
			realSQLQuery{
				name: "for-update-skip-locked",
				sql:  "SELECT id FROM " + realSQLTable + " WHERE id = 1 FOR UPDATE SKIP LOCKED",
				want: [][]string{{"1"}},
			},
			realSQLQuery{
				name: "cte-materialized",
				sql:  "WITH d AS MATERIALIZED (SELECT dept, SUM(salary) AS total FROM " + realSQLTable + " GROUP BY dept) SELECT dept, total FROM d ORDER BY total DESC",
				want: [][]string{{"ops", "700"}, {"dev", "300"}},
			},
			realSQLQuery{
				name: "cast-extract",
				sql:  "SELECT id, CAST(salary AS BIGINT) AS sal, EXTRACT(YEAR FROM DATE '2024-05-06') AS yr FROM " + realSQLTable + " WHERE id = 1",
				want: [][]string{{"1", "100", "2024"}},
			},
			realSQLQuery{
				name: "aggregate-filter",
				sql:  "SELECT dept, COUNT(*) FILTER (WHERE salary >= 300) AS high FROM " + realSQLTable + " GROUP BY dept ORDER BY dept",
				want: [][]string{{"dev", "0"}, {"ops", "2"}},
			},
		)
	case "oracle":
		queries = append(queries,
			realSQLQuery{
				name: "hierarchic-connect-by",
				sql:  "SELECT id, name FROM " + realSQLTable + " START WITH id = 1 CONNECT BY NOCYCLE PRIOR id = pid ORDER BY id",
				want: [][]string{{"1", "alice"}, {"2", "bob"}, {"3", "carol"}, {"4", "dave"}},
			},
			realSQLQuery{
				name: "pivot",
				sql:  `SELECT "DEV", "OPS" FROM (SELECT dept, salary FROM ` + realSQLTable + `) PIVOT (SUM(salary) FOR dept IN ('dev' AS dev, 'ops' AS ops))`,
				want: [][]string{{"300", "700"}},
			},
			realSQLQuery{
				name: "model-clause",
				sql:  "SELECT id, salary FROM " + realSQLTable + " MODEL DIMENSION BY (id) MEASURES (salary) RULES (salary[1] = 1000) ORDER BY id",
				want: [][]string{{"1", "1000"}, {"2", "200"}, {"3", "300"}, {"4", "400"}},
			},
			realSQLQuery{
				name: "minus",
				sql:  "SELECT dept FROM " + realSQLTable + " MINUS SELECT dept FROM " + realSQLTable + " WHERE dept = 'ops' ORDER BY dept",
				want: [][]string{{"dev"}},
			},
			realSQLQuery{
				name: "quoted-identifiers",
				sql:  `SELECT "ID" FROM "SP_IT_EMP" WHERE "ID" = 1`,
				want: [][]string{{"1"}},
			},
			realSQLQuery{
				name: "cast-extract",
				sql:  "SELECT CAST(salary AS NUMBER(10)) AS sal, EXTRACT(YEAR FROM DATE '2024-05-06') AS yr FROM " + realSQLTable + " WHERE id = 1",
				want: [][]string{{"100", "2024"}},
			},
		)
	case "mssql":
		queries = append(queries,
			realSQLQuery{
				name: "top-n",
				sql:  "SELECT TOP 2 id, name FROM " + realSQLTable + " ORDER BY salary DESC",
				want: [][]string{{"4", "dave"}, {"3", "carol"}},
			},
			realSQLQuery{
				name: "table-hint-nolock",
				sql:  "SELECT id, name FROM " + realSQLTable + " WITH (NOLOCK) WHERE id = 1",
				want: [][]string{{"1", "alice"}},
			},
			realSQLQuery{
				name: "cross-apply-subquery",
				sql:  "SELECT e.id, x.name FROM " + realSQLTable + " e CROSS APPLY (SELECT TOP 1 name FROM " + realSQLTable + " y WHERE y.id = e.id + 1) x WHERE e.id <= 3 ORDER BY e.id",
				want: [][]string{{"1", "bob"}, {"2", "carol"}, {"3", "dave"}},
			},
			realSQLQuery{
				name: "bracket-quoted-alias",
				sql:  `SELECT id AS [user id], name AS [full name] FROM [dbo].[` + realSQLTable + `] WHERE [id] = 1`,
				want: [][]string{{"1", "alice"}},
			},
		)
	case "sqlite":
		queries = append(queries,
			realSQLQuery{
				name: "recursive-cte",
				sql:  "WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM seq WHERE x < 3) SELECT x FROM seq ORDER BY x",
				want: [][]string{{"1"}, {"2"}, {"3"}},
			},
			realSQLQuery{
				name: "cast-text",
				sql:  "SELECT CAST(salary AS TEXT) AS sal FROM " + realSQLTable + " WHERE id = 1",
				want: [][]string{{"100"}},
			},
			realSQLQuery{
				name: "quoted-identifiers",
				sql:  `SELECT "id", "name" FROM "` + realSQLTable + `" WHERE "id" = 1`,
				want: [][]string{{"1", "alice"}},
			},
		)
	case "clickhouse":
		queries = append(queries,
			realSQLQuery{
				name: "prewhere-where",
				sql:  "SELECT id, salary FROM " + realSQLTable + " PREWHERE dept = 'ops' WHERE salary >= 300 ORDER BY id",
				want: [][]string{{"3", "300"}, {"4", "400"}},
			},
			realSQLQuery{
				name: "array-join",
				sql:  "SELECT id, tag FROM " + realSQLTable + " ARRAY JOIN tags AS tag WHERE id IN (1, 4) ORDER BY id, tag",
				want: [][]string{{"1", "dev"}, {"1", "go"}, {"4", "ops"}, {"4", "x"}},
			},
			realSQLQuery{
				name: "settings",
				sql:  "SELECT id FROM " + realSQLTable + " WHERE id = 1 ORDER BY id SETTINGS max_threads = 1",
				want: [][]string{{"1"}},
			},
			realSQLQuery{
				name: "backtick-quoted",
				sql:  "SELECT `id`, `name` FROM `" + realSQLTable + "` WHERE `id` = 1",
				want: [][]string{{"1", "alice"}},
			},
		)
	}
	return queries
}
