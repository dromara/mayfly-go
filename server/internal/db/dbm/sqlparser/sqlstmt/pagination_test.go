package sqlstmt_test

import (
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser/clickhouse"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// TestPaginationPostgresAndClickHouse 标准 LIMIT/OFFSET 改写：尾部分号保留、
// 分页子句插在锁子句（FOR UPDATE / FOR NO KEY UPDATE / FOR SHARE / FOR KEY SHARE）之前。
func TestPaginationPostgresAndClickHouse(t *testing.T) {
	cases := []struct {
		name    string
		rewrite func(string, int64, int64) string
		sql     string
		offset  int64
		limit   int64
		want    string
	}{
		{"limit+offset", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10"},
		{"仅 limit", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t", 0, 5, "SELECT * FROM t LIMIT 5"},
		{"仅 offset 用纯 OFFSET", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t", 10, 0, "SELECT * FROM t OFFSET 10"},
		{"空条件不改写", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t", 0, 0, "SELECT * FROM t"},
		{"负 offset 视为不跳过", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t", -5, 5, "SELECT * FROM t LIMIT 5"},
		{"尾分号保留", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t;", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10;"},
		{"尾分号与空白", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t \n;", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10 \n;"},
		{"FOR UPDATE 插在锁前", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t FOR UPDATE", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10 FOR UPDATE"},
		{"FOR UPDATE 带分号", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t FOR UPDATE;", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10 FOR UPDATE;"},
		{"FOR NO KEY UPDATE OF NOWAIT", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t FOR NO KEY UPDATE OF t NOWAIT", 0, 5, "SELECT * FROM t LIMIT 5 FOR NO KEY UPDATE OF t NOWAIT"},
		{"FOR SHARE SKIP LOCKED", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t FOR SHARE SKIP LOCKED", 5, 10, "SELECT * FROM t LIMIT 10 OFFSET 5 FOR SHARE SKIP LOCKED"},
		{"FOR KEY SHARE", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t FOR KEY SHARE", 0, 5, "SELECT * FROM t LIMIT 5 FOR KEY SHARE"},
		{"字符串内 FOR UPDATE 不误判", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT 'FOR UPDATE' AS s FROM t", 0, 5, "SELECT 'FOR UPDATE' AS s FROM t LIMIT 5"},
		{"注释内 FOR UPDATE 不误判", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM t /* FOR UPDATE */", 0, 5, "SELECT * FROM t /* FOR UPDATE */ LIMIT 5"},
		{"子查询内 FOR UPDATE 不误判", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT * FROM (SELECT * FROM t FOR UPDATE) x", 0, 5, "SELECT * FROM (SELECT * FROM t FOR UPDATE) x LIMIT 5"},
		{"多语句不改写", func(s string, o, l int64) string { return sqlstmt.PgsqlRewritePagination(s, o, l, pgsql.Config) }, "SELECT 1; SELECT 2", 0, 5, "SELECT 1; SELECT 2"},
		{"clickhouse 仅 offset", func(s string, o, l int64) string { return sqlstmt.DefaultRewritePagination(s, o, l, clickhouse.Config) }, "SELECT * FROM t", 10, 0, "SELECT * FROM t OFFSET 10"},
		{"clickhouse 尾分号", func(s string, o, l int64) string { return sqlstmt.DefaultRewritePagination(s, o, l, clickhouse.Config) }, "SELECT * FROM t;", 0, 5, "SELECT * FROM t LIMIT 5;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.rewrite(tc.sql, tc.offset, tc.limit); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestPaginationMySQLAndSQLite offset-only 需要方言特定的占位 LIMIT；
// 尾部 LOCK IN SHARE MODE / FOR UPDATE 同样保留在分页子句之后。
func TestPaginationMySQLAndSQLite(t *testing.T) {
	cases := []struct {
		name    string
		rewrite func(string, int64, int64) string
		sql     string
		offset  int64
		limit   int64
		want    string
	}{
		{"mysql limit+offset", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT * FROM t", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10"},
		{"mysql 仅 offset 用最大 LIMIT", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT * FROM t", 20, 0, "SELECT * FROM t LIMIT 18446744073709551615 OFFSET 20"},
		{"mysql 尾分号", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT * FROM t;", 0, 5, "SELECT * FROM t LIMIT 5;"},
		{"mysql FOR UPDATE 插在锁前", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT * FROM t FOR UPDATE", 0, 5, "SELECT * FROM t LIMIT 5 FOR UPDATE"},
		{"mysql LOCK IN SHARE MODE 插在锁前", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT * FROM t LOCK IN SHARE MODE", 0, 5, "SELECT * FROM t LIMIT 5 LOCK IN SHARE MODE"},
		{"mysql 多个尾分号", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT * FROM t;;", 0, 5, "SELECT * FROM t LIMIT 5;;"},
		{"mysql 字符串内分号不视为多语句", func(s string, o, l int64) string { return sqlstmt.MysqlRewritePagination(s, o, l, mysql.Config) }, "SELECT 'a;b' FROM t", 0, 5, "SELECT 'a;b' FROM t LIMIT 5"},
		{"sqlite limit+offset", func(s string, o, l int64) string { return sqlstmt.SqliteRewritePagination(s, o, l, sqlite.Config) }, "SELECT * FROM t", 10, 5, "SELECT * FROM t LIMIT 5 OFFSET 10"},
		{"sqlite 仅 offset 用 LIMIT -1", func(s string, o, l int64) string { return sqlstmt.SqliteRewritePagination(s, o, l, sqlite.Config) }, "SELECT * FROM t", 20, 0, "SELECT * FROM t LIMIT -1 OFFSET 20"},
		{"sqlite 尾分号", func(s string, o, l int64) string { return sqlstmt.SqliteRewritePagination(s, o, l, sqlite.Config) }, "SELECT * FROM t;", 0, 5, "SELECT * FROM t LIMIT 5;"},
		{"sqlite FOR UPDATE 插在锁前", func(s string, o, l int64) string { return sqlstmt.SqliteRewritePagination(s, o, l, sqlite.Config) }, "SELECT * FROM t FOR UPDATE", 5, 10, "SELECT * FROM t LIMIT 10 OFFSET 5 FOR UPDATE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.rewrite(tc.sql, tc.offset, tc.limit); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestPaginationMSSQL SQL Server 必须跟在顶层 ORDER BY 之后：
// 子查询/OVER() 内的 ORDER BY 不算；缺失时补占位排序；OPTION/FOR JSON/FOR XML 之前插入。
func TestPaginationMSSQL(t *testing.T) {
	rewrite := func(s string, o, l int64) string { return sqlstmt.MssqlRewritePagination(s, o, l, mssql.Config) }
	cases := []struct {
		name   string
		sql    string
		offset int64
		limit  int64
		want   string
	}{
		{"无 ORDER BY 补占位", "SELECT * FROM t", 10, 5, "SELECT * FROM t ORDER BY (SELECT NULL) OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"有顶层 ORDER BY", "SELECT * FROM t ORDER BY id", 10, 5, "SELECT * FROM t ORDER BY id OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"仅 offset 不带 FETCH", "SELECT * FROM t ORDER BY id", 10, 0, "SELECT * FROM t ORDER BY id OFFSET 10 ROWS"},
		{"负 offset 归零", "SELECT * FROM t ORDER BY id", -5, 5, "SELECT * FROM t ORDER BY id OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"空条件不改写", "SELECT * FROM t", 0, 0, "SELECT * FROM t"},
		{"尾分号保留", "SELECT * FROM t ORDER BY id;", 10, 5, "SELECT * FROM t ORDER BY id OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY;"},
		{"OPTION 之前插入", "SELECT * FROM t ORDER BY id OPTION (RECOMPILE)", 10, 5, "SELECT * FROM t ORDER BY id OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY OPTION (RECOMPILE)"},
		{"FOR JSON 之前插入", "SELECT * FROM t ORDER BY id FOR JSON PATH", 0, 5, "SELECT * FROM t ORDER BY id OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY FOR JSON PATH"},
		{"FOR XML 之前插入", "SELECT * FROM t FOR XML AUTO", 0, 5, "SELECT * FROM t ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY FOR XML AUTO"},
		{"子查询 ORDER BY 不算顶层", "SELECT * FROM (SELECT * FROM t ORDER BY id) x", 0, 5, "SELECT * FROM (SELECT * FROM t ORDER BY id) x ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"窗口 ORDER BY 不算顶层", "SELECT ROW_NUMBER() OVER (ORDER BY id) rn FROM t", 0, 5, "SELECT ROW_NUMBER() OVER (ORDER BY id) rn FROM t ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"子查询与顶层均有 ORDER BY", "SELECT * FROM (SELECT * FROM t ORDER BY id) x ORDER BY x.id", 0, 5, "SELECT * FROM (SELECT * FROM t ORDER BY id) x ORDER BY x.id OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"多语句不改写", "SELECT 1; SELECT 2", 0, 5, "SELECT 1; SELECT 2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewrite(tc.sql, tc.offset, tc.limit); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestPaginationOracle Oracle/DM 使用 OFFSET-FETCH，分页子句插在尾部分号与行锁之前。
func TestPaginationOracle(t *testing.T) {
	rewrite := func(s string, o, l int64) string { return sqlstmt.OracleRewritePagination(s, o, l, oracle.Config) }
	cases := []struct {
		name   string
		sql    string
		offset int64
		limit  int64
		want   string
	}{
		{"limit+offset", "SELECT * FROM t", 10, 5, "SELECT * FROM t OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY"},
		{"仅 limit", "SELECT * FROM t", 0, 5, "SELECT * FROM t FETCH NEXT 5 ROWS ONLY"},
		{"仅 offset", "SELECT * FROM t", 10, 0, "SELECT * FROM t OFFSET 10 ROWS"},
		{"尾分号保留", "SELECT * FROM t;", 10, 5, "SELECT * FROM t OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY;"},
		{"FOR UPDATE 插在锁前", "SELECT * FROM t FOR UPDATE", 10, 5, "SELECT * FROM t OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY FOR UPDATE"},
		{"FOR UPDATE 带分号", "SELECT * FROM t FOR UPDATE;", 0, 5, "SELECT * FROM t FETCH NEXT 5 ROWS ONLY FOR UPDATE;"},
		{"FOR UPDATE NOWAIT", "SELECT * FROM t FOR UPDATE NOWAIT", 0, 5, "SELECT * FROM t FETCH NEXT 5 ROWS ONLY FOR UPDATE NOWAIT"},
		{"字符串内 FOR UPDATE 不误判", "SELECT 'FOR UPDATE' FROM dual", 0, 5, "SELECT 'FOR UPDATE' FROM dual FETCH NEXT 5 ROWS ONLY"},
		{"多语句不改写", "SELECT 1 FROM dual; SELECT 2 FROM dual", 0, 5, "SELECT 1 FROM dual; SELECT 2 FROM dual"},
		{"空条件不改写", "SELECT * FROM t", 0, 0, "SELECT * FROM t"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewrite(tc.sql, tc.offset, tc.limit); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}
