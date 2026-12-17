package sqlexec

import (
	"sort"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// TestAclTableScopeDeep 语句级 ACL 作用域：表清单必须覆盖应判定目标，
// 无法静态穷举的形态（条件子查询/派生表/CTE/内嵌写/SELECT INTO/过程块）必须 resolvable=false，
// 而 EXPLAIN 包装必须穿透到内层语句取作用域（否则 ANALYZE 写会绕过表级 ACL）。
func TestAclTableScopeDeep(t *testing.T) {
	pg := deepScopeDialect{new(pgsql.PgsqlParser), pgsql.Config}
	my := deepScopeDialect{new(mysql.MysqlParser), mysql.Config}
	ora := deepScopeDialect{new(oracle.OracleParser), oracle.Config}
	ms := deepScopeDialect{new(mssql.MssqlParser), mssql.Config}
	sq := deepScopeDialect{new(sqlite.SqliteParser), sqlite.Config}

	cases := []struct {
		name           string
		d              deepScopeDialect
		sql            string
		wantTables     []string // nil 表示不校验表清单（只校验 resolvable）
		wantResolvable bool
	}{
		// 基础命中
		{"pg 单表查询", pg, "SELECT * FROM secret", []string{"secret"}, true},
		{"pg schema 限定表", pg, "SELECT * FROM app.secret", []string{"app.secret"}, true},
		{"pg 字符串里的 select 不算子查询", pg, "SELECT * FROM t WHERE note = 'select'", []string{"t"}, true},
		{"pg 字符串里的 select 字样重复", pg, "SELECT * FROM t WHERE note = 'select select'", []string{"t"}, true},
		{"pg 行锁查询仍可信", pg, "SELECT * FROM t FOR UPDATE", []string{"t"}, true},
		{"pg FOR NO KEY UPDATE 仍可信", pg, "SELECT * FROM t FOR NO KEY UPDATE", []string{"t"}, true},
		{"pg 简单 IN 列表仍可信", pg, "SELECT * FROM t WHERE id IN (1, 2)", []string{"t"}, true},

		// 不可静态穷举的读取形态
		{"pg 条件子查询", pg, "SELECT * FROM t WHERE id IN (SELECT id FROM secret)", []string{"t"}, false},
		{"pg EXISTS 子查询", pg, "SELECT * FROM t WHERE EXISTS (SELECT 1 FROM secret)", []string{"t"}, false},
		{"pg 括号 TABLE 子查询", pg, "SELECT * FROM t WHERE EXISTS (TABLE secret)", []string{"t"}, false},
		{"pg 标量子查询", pg, "SELECT (SELECT max(x) FROM secret) FROM t", []string{"t"}, false},
		{"pg 派生表", pg, "SELECT * FROM (SELECT * FROM secret) x", nil, false},
		{"pg UNION 多分支", pg, "SELECT a FROM t1 UNION ALL SELECT b FROM t2", []string{"t1", "t2"}, false},
		{"pg CTE 读", pg, "WITH c AS (SELECT id FROM secret) SELECT * FROM c", nil, false},
		{"pg CTE 写", pg, "WITH d AS (DELETE FROM secret RETURNING id) SELECT * FROM d", nil, false},
		{"pg SELECT INTO", pg, "SELECT * INTO new_t FROM t", []string{"t"}, false},
		{"pg 嵌套写 CTE 子查询", pg, "SELECT * FROM t WHERE id IN (WITH d AS (DELETE FROM secret RETURNING id) SELECT id FROM d)", []string{"t"}, false},

		// 写语句作用域
		{"pg 简单 INSERT", pg, "INSERT INTO t (a) VALUES (1)", []string{"t"}, true},
		{"pg 简单 UPDATE", pg, "UPDATE t SET a = 1 WHERE id = 2", []string{"t"}, true},
		{"pg 简单 DELETE", pg, "DELETE FROM t WHERE id = 1", []string{"t"}, true},
		{"pg INSERT SELECT 来源不可信", pg, "INSERT INTO t (a) SELECT a FROM secret", []string{"t"}, false},
		{"pg UPDATE 条件子查询", pg, "UPDATE t SET a = 1 WHERE id IN (SELECT id FROM secret)", []string{"t"}, false},
		{"pg DELETE 条件子查询", pg, "DELETE FROM t WHERE id IN (SELECT id FROM secret)", []string{"t"}, false},
		{"pg DELETE 括号 TABLE 子查询", pg, "DELETE FROM t WHERE id IN (TABLE secret)", []string{"t"}, false},
		{"pg UPDATE FROM 来源", pg, "UPDATE t SET a = s.a FROM s", []string{"t", "s"}, true},
		{"pg MERGE 不可静态判定", pg, "MERGE INTO t USING s ON (t.id = s.id) WHEN MATCHED THEN UPDATE SET a = 1", []string{"t"}, false},

		// EXPLAIN：作用域取内层语句（纯计划与 ANALYZE 同口径，不能成为保护表盲区）
		{"pg EXPLAIN SELECT", pg, "EXPLAIN SELECT * FROM secret", []string{"secret"}, true},
		{"pg EXPLAIN ANALYZE DELETE", pg, "EXPLAIN ANALYZE DELETE FROM secret", []string{"secret"}, true},
		{"pg EXPLAIN 括号选项 ANALYZE", pg, "EXPLAIN (ANALYZE, BUFFERS) DELETE FROM secret", []string{"secret"}, true},
		{"pg EXPLAIN 括号选项 ANALYZE false", pg, "EXPLAIN (ANALYZE false, BUFFERS) DELETE FROM secret", []string{"secret"}, true},
		{"pg EXPLAIN 括号包裹内层查询", pg, "EXPLAIN (SELECT * FROM secret)", []string{"secret"}, true},
		{"pg EXPLAIN 内层条件子查询", pg, "EXPLAIN SELECT * FROM t WHERE id IN (SELECT id FROM secret)", []string{"t"}, false},
		{"mysql EXPLAIN FORMAT=JSON", my, "EXPLAIN FORMAT=JSON SELECT * FROM secret", []string{"secret"}, true},
		{"mysql EXPLAIN ANALYZE", my, "EXPLAIN ANALYZE DELETE FROM secret", []string{"secret"}, true},
		{"oracle EXPLAIN PLAN SET INTO FOR", ora, "EXPLAIN PLAN SET STATEMENT_ID = 'x' INTO plan_table FOR SELECT * FROM secret", []string{"secret"}, true},
		{"sqlite EXPLAIN QUERY PLAN", sq, "EXPLAIN QUERY PLAN SELECT * FROM secret", []string{"secret"}, true},

		// 元数据读取语句：必须取出目标表交给表级 ACL
		{"mysql DESC 表", my, "DESC secret", []string{"secret"}, true},
		{"mysql DESCRIBE schema 表", my, "DESCRIBE app.secret", []string{"secret"}, true},
		{"mysql SHOW CREATE TABLE 反引号", my, "SHOW CREATE TABLE `secret`", []string{"secret"}, true},
		{"mysql SHOW CREATE TABLE schema", my, "SHOW CREATE TABLE app.secret", []string{"secret"}, true},
		{"mysql SHOW TABLES 无表目标", my, "SHOW TABLES", nil, true},

		// 导航/事务/会话类：确定不访问业务表
		{"mysql SET 变量", my, "SET @a = 1", nil, true},
		{"pg BEGIN 事务", pg, "BEGIN;", nil, true},
		{"pg BEGIN TRANSACTION", pg, "BEGIN TRANSACTION;", nil, true},
		{"pg START TRANSACTION", pg, "START TRANSACTION", nil, true},

		// 未知/过程块/CALL：可能写且表不可判定 -> resolvable=false
		{"oracle BEGIN 过程块含 DELETE", ora, "BEGIN DELETE FROM secret; END;", nil, false},
		{"oracle DECLARE 匿名块", ora, "DECLARE x INT; BEGIN DELETE FROM secret; END;", nil, false},
		{"mssql BEGIN TRY 批处理块", ms, "BEGIN TRY DELETE FROM secret; END TRY BEGIN CATCH END CATCH", nil, false},
		{"pg CALL 过程体不可判定", pg, "CALL p_proc(1)", nil, false},
		{"pg 未知语句", pg, "SOME_FUTURE_STATEMENT x", nil, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := tc.d.parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("解析失败 %q: %v", tc.sql, err)
			}
			tables, resolvable := aclTableScope(tc.sql, stmt, tc.d.parser, tc.d.cfg)
			if resolvable != tc.wantResolvable {
				t.Fatalf("resolvable = %v，期望 %v (tables=%v stmt=%T)", resolvable, tc.wantResolvable, tables, stmt)
			}
			if tc.wantTables != nil {
				got := append([]string(nil), tables...)
				want := append([]string(nil), tc.wantTables...)
				sort.Strings(got)
				sort.Strings(want)
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Fatalf("表清单 = %v，期望 %v", tables, tc.wantTables)
				}
			}
			// 导出包装函数必须与内部实现完全同口径
			exportedTables, exportedResolvable := StatementTableScope(tc.sql, stmt, tc.d.parser, tc.d.cfg)
			if exportedResolvable != resolvable || strings.Join(exportedTables, ",") != strings.Join(tables, ",") {
				t.Fatalf("StatementTableScope 与 aclTableScope 不一致: %v/%v vs %v/%v", exportedTables, exportedResolvable, tables, resolvable)
			}
		})
	}
}

type deepScopeDialect struct {
	parser sqlparser.SQLParser
	cfg    tokenizer.DialectConfig
}

// 保证被测语句在外部观察到的分类不为只读（BEGIN 过程块等），
// 避免 acl 侧与语句分类侧口径漂移。
func TestBeginPlsqlBlockIsNotReadOnly(t *testing.T) {
	parser := new(oracle.OracleParser)
	splitter := sqlparser.NewSplitter(oracle.Config)
	stmts := []string{
		"BEGIN DELETE FROM t; END;",
		"BEGIN UPDATE t SET a = 1; END;",
		"BEGIN INSERT INTO t VALUES (1); END;",
		"DECLARE x INT; BEGIN DELETE FROM t; END;",
	}
	for _, sql := range stmts {
		stmt, err := parser.Parse(sql)
		if err != nil {
			t.Fatalf("解析失败 %q: %v", sql, err)
		}
		typ := sqlparser.Classify(parser, splitter, sql, stmt, err)
		if typ == sqlstmt.StmtTypeOtherRead || typ == sqlstmt.StmtTypeSelect {
			t.Fatalf("过程块 %q 被判为只读类型 %q", sql, typ)
		}
		if _, ok := stmt.(*sqlstmt.OtherStmt); ok {
			if stmt.(*sqlstmt.OtherStmt).ReadOnly {
				t.Fatalf("过程块 %q OtherStmt.ReadOnly 不应为 true", sql)
			}
		}
	}
	// 事务控制仍应判只读
	for _, sql := range []string{"BEGIN;", "BEGIN TRANSACTION;", "START TRANSACTION"} {
		stmt, err := parser.Parse(sql)
		if err != nil {
			t.Fatalf("解析失败 %q: %v", sql, err)
		}
		typ := sqlparser.Classify(parser, splitter, sql, stmt, err)
		if typ != sqlstmt.StmtTypeOtherRead {
			t.Fatalf("事务语句 %q 应判 other-read，得到 %q", sql, typ)
		}
	}
}
