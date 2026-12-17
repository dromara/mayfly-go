package tokenizer

import "testing"

// TestIsReadOnlyStatement 未结构化语句的只读判定：白名单外一律按可能写处理，
// BEGIN/START 需按后继内容区分事务控制与过程块/多语句（fail-closed）。
func TestIsReadOnlyStatement(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want bool
	}{
		// 只读白名单
		{"show tables", testMysqlConfig, "SHOW TABLES", true},
		{"show 前导注释", testMysqlConfig, "-- 注释\nSHOW TABLES", true},
		{"desc", testMysqlConfig, "DESC t", true},
		{"describe", testPgConfig, "DESCRIBE t", true},
		{"set 变量", testMysqlConfig, "SET @a = 1", true},
		{"use 库", testMysqlConfig, "USE db1", true},
		{"reset", testPgConfig, "RESET ALL", true},
		{"vacuum", testPgConfig, "VACUUM t", true},
		{"analyze", testPgConfig, "ANALYZE t", true},
		{"pragma", testSQLiteConfig, "PRAGMA table_info(t)", true},
		{"commit", testMysqlConfig, "COMMIT", true},
		{"rollback", testMysqlConfig, "ROLLBACK", true},

		// EXPLAIN：纯计划只读，ANALYZE 会真执行
		{"explain 纯计划", testPgConfig, "EXPLAIN SELECT * FROM t", true},
		{"explain 括号选项不带 analyze", testPgConfig, "EXPLAIN (COSTS OFF) DELETE FROM t", true},
		{"explain 括号选项 analyze false", testPgConfig, "EXPLAIN (ANALYZE false) DELETE FROM t", true},
		{"explain analyze", testPgConfig, "EXPLAIN ANALYZE SELECT 1", false},
		{"explain 括号选项 analyze", testPgConfig, "EXPLAIN (ANALYZE, BUFFERS) SELECT 1", false},
		{"mysql explain analyze", testMysqlConfig, "EXPLAIN ANALYZE SELECT 1", false},

		// BEGIN/START 事务形态（只读）
		{"begin 分号", testMysqlConfig, "BEGIN;", true},
		{"begin 无分号", testPgConfig, "BEGIN", true},
		{"begin transaction", testPgConfig, "BEGIN TRANSACTION;", true},
		{"begin work", testPgConfig, "BEGIN WORK", true},
		{"begin tran", testMssqlConfig, "BEGIN TRAN", true},
		{"begin read only", testPgConfig, "BEGIN READ ONLY", true},
		{"begin isolation level", testPgConfig, "BEGIN ISOLATION LEVEL SERIALIZABLE", true},
		{"begin 尾随注释", testMysqlConfig, "BEGIN; -- 开始", true},
		{"begin 中间注释", testPgConfig, "BEGIN /* c */ TRANSACTION", true},
		{"begin 尾随块注释", testPgConfig, "BEGIN; /* end */", true},
		{"begin 额外分号", testPgConfig, "BEGIN;;", true},
		{"start transaction", testMysqlConfig, "START TRANSACTION;", true},
		{"start transaction read only", testMysqlConfig, "START TRANSACTION READ ONLY", true},
		{"start transaction snapshot", testMysqlConfig, "START TRANSACTION WITH CONSISTENT SNAPSHOT", true},
		{"start work", testPgConfig, "START WORK", true},

		// BEGIN/START 过程块/批处理块形态（可能写，fail-closed）
		{"oracle begin delete 块", testOracleConfig, "BEGIN DELETE FROM t; END;", false},
		{"oracle begin update 块", testOracleConfig, "BEGIN UPDATE t SET a = 1; END;", false},
		{"oracle begin insert 块", testOracleConfig, "BEGIN INSERT INTO t VALUES (1); END;", false},
		{"mssql begin try 块", testMssqlConfig, "BEGIN TRY SELECT 1; END TRY BEGIN CATCH SELECT 2; END CATCH", false},
		{"mssql begin 后 Set", testMssqlConfig, "BEGIN SET @a = 1; END", false},
		{"begin 后直接语句", testPgConfig, "BEGIN SELECT 1;", false},
		{"begin 后括号", testPgConfig, "BEGIN (SELECT 1)", false},
		{"begin 后字符串", testPgConfig, "BEGIN 'x'", false},
		{"begin 后孤立符号", testPgConfig, "BEGIN @x", false},
		{"begin 后未知词", testPgConfig, "BEGIN DELETE FROM t", false},
		{"start 非事务词", testMysqlConfig, "START DELETE FROM t", false},
		{"start 裸分号", testMysqlConfig, "START;", false},
		{"start 后嵌套说明符", testMysqlConfig, "START TRANSACTION DELETE FROM t", false},

		// 多语句串必须 fail-closed
		{"begin 后接第二条语句", testMysqlConfig, "BEGIN TRANSACTION; DELETE FROM t", false},
		{"begin 后接 select", testPgConfig, "BEGIN; SELECT 1", false},
		{"start 后接第二条语句", testMysqlConfig, "START TRANSACTION; DELETE FROM t", false},
		{"begin 后接可执行注释", testMysqlConfig, "BEGIN; /*! DELETE FROM t */", false},

		// 白名单外的写/未知动词
		{"call", testMysqlConfig, "CALL p()", false},
		{"delete", testMysqlConfig, "DELETE FROM t", false},
		{"explain analyze delete", testPgConfig, "EXPLAIN ANALYZE DELETE FROM t", false},
		{"unknown", testMysqlConfig, "FOOBAR x", false},
		{"空串", testMysqlConfig, "", false},
		{"纯注释", testMysqlConfig, "-- only", false},
		{"引用开头", testMssqlConfig, "[t]", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsReadOnlyStatement(tc.sql, tc.cfg); got != tc.want {
				t.Fatalf("IsReadOnlyStatement(%q) = %v, want %v", tc.sql, got, tc.want)
			}
		})
	}
}
