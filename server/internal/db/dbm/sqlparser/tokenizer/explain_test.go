package tokenizer

import "testing"

// TestExplainInnerSQL 覆盖各方言 EXPLAIN 包装形态的内层语句提取与 ANALYZE 判定。
// 该函数同时服务于分类（EXPLAIN ANALYZE <写> 判写）与 ACL（按内层语句取表作用域），
// 任何包装形态漏剥都会让内层语句被当成未知/写或让受保护表逃逸表级 ACL。
func TestExplainInnerSQL(t *testing.T) {
	cases := []struct {
		name        string
		cfg         DialectConfig
		sql         string
		wantInner   string
		wantAnalyze bool
	}{
		// 基础形态与大小写/空白/尾分号
		{"pg 纯 explain", testPgConfig, "EXPLAIN SELECT * FROM t", "SELECT * FROM t", false},
		{"pg 小写与尾分号", testPgConfig, "  explain   select * from t ;  ", "select * from t", false},
		{"pg analyze 简写", testPgConfig, "EXPLAIN ANALYZE SELECT * FROM t", "SELECT * FROM t", true},
		{"pg 英式 analyse", testPgConfig, "EXPLAIN ANALYSE DELETE FROM t", "DELETE FROM t", true},
		{"pg analyze 带内层写", testPgConfig, "EXPLAIN ANALYZE UPDATE t SET a = 1", "UPDATE t SET a = 1", true},

		// PostgreSQL 括号选项
		{"pg 括号选项 analyze 裸词", testPgConfig, "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM t", "SELECT * FROM t", true},
		{"pg 括号选项 analyze false", testPgConfig, "EXPLAIN (ANALYZE false, COSTS OFF) DELETE FROM t", "DELETE FROM t", false},
		{"pg 括号选项 analyze off", testPgConfig, "EXPLAIN (ANALYZE off) SELECT 1", "SELECT 1", false},
		{"pg 括号选项 analyze 0", testPgConfig, "EXPLAIN (ANALYZE 0) SELECT 1", "SELECT 1", false},
		{"pg 括号选项 analyze 等号形式", testPgConfig, "EXPLAIN (ANALYZE = on, FORMAT JSON) SELECT 1", "SELECT 1", true},
		{"pg 括号选项 analyze 双引号 false", testPgConfig, `EXPLAIN (ANALYZE "false") SELECT 1`, "SELECT 1", false},
		{"pg 括号选项后带其它选项", testPgConfig, "EXPLAIN (COSTS OFF, VERBOSE) SELECT * FROM t", "SELECT * FROM t", false},
		// 紧跟 EXPLAIN 的括号是查询本身而非选项组
		{"pg 括号包裹内层查询", testPgConfig, "EXPLAIN (SELECT * FROM t)", "(SELECT * FROM t)", false},
		{"pg 括号包裹 union 查询", testPgConfig, "EXPLAIN (SELECT 1) UNION (SELECT 2)", "(SELECT 1) UNION (SELECT 2)", false},

		// MySQL
		{"mysql format=json", testMysqlConfig, "EXPLAIN FORMAT=JSON SELECT * FROM t", "SELECT * FROM t", false},
		{"mysql format 空格", testMysqlConfig, "EXPLAIN FORMAT JSON SELECT * FROM t", "SELECT * FROM t", false},
		{"mysql extended partitions", testMysqlConfig, "EXPLAIN EXTENDED PARTITIONS SELECT * FROM t", "SELECT * FROM t", false},
		{"mysql analyze delete", testMysqlConfig, "EXPLAIN ANALYZE DELETE FROM t", "DELETE FROM t", true},
		{"mysql analyze select", testMysqlConfig, "EXPLAIN ANALYZE SELECT * FROM t", "SELECT * FROM t", true},

		// Oracle
		{"oracle plan for", testOracleConfig, "EXPLAIN PLAN FOR SELECT * FROM t", "SELECT * FROM t", false},
		{"oracle plan set into for", testOracleConfig, "EXPLAIN PLAN SET STATEMENT_ID = 'x' INTO plan_table FOR DELETE FROM t", "DELETE FROM t", false},
		{"oracle plan into for", testOracleConfig, "EXPLAIN PLAN INTO plan_table FOR UPDATE t SET a = 1", "UPDATE t SET a = 1", false},

		// SQLite
		{"sqlite query plan", testSQLiteConfig, "EXPLAIN QUERY PLAN SELECT * FROM t", "SELECT * FROM t", false},

		// ClickHouse
		{"clickhouse ast", testClickhouseConfig, "EXPLAIN AST SELECT 1", "SELECT 1", false},
		{"clickhouse plan settings", testClickhouseConfig, "EXPLAIN PLAN actions = 1, indexes = 1 SELECT * FROM t", "SELECT * FROM t", false},
		{"clickhouse pipeline", testClickhouseConfig, "EXPLAIN PIPELINE SELECT * FROM t", "SELECT * FROM t", false},
		{"clickhouse estimate syntax", testClickhouseConfig, "EXPLAIN ESTIMATE SYNTAX SELECT * FROM t", "SELECT * FROM t", false},
		{"clickhouse table override", testClickhouseConfig, "EXPLAIN TABLE OVERRIDE t SELECT 1", "SELECT 1", false},
		{"clickhouse query tree", testClickhouseConfig, "EXPLAIN QUERY TREE SELECT 1", "SELECT 1", false},

		// 内层语句各种起始形态
		{"inner merge into", testPgConfig, "EXPLAIN MERGE INTO t USING s ON (t.id = s.id) WHEN MATCHED THEN UPDATE SET a = 1", "MERGE INTO t USING s ON (t.id = s.id) WHEN MATCHED THEN UPDATE SET a = 1", false},
		{"inner with", testPgConfig, "EXPLAIN WITH c AS (SELECT 1) SELECT * FROM c", "WITH c AS (SELECT 1) SELECT * FROM c", false},
		{"inner values", testPgConfig, "EXPLAIN VALUES (1), (2)", "VALUES (1), (2)", false},
		{"inner table", testPgConfig, "EXPLAIN TABLE t", "TABLE t", false},
		{"inner insert", testPgConfig, "EXPLAIN INSERT INTO t VALUES (1)", "INSERT INTO t VALUES (1)", false},

		// 无法定位内层语句
		{"无 explain 前缀", testPgConfig, "SELECT 1", "", false},
		{"裸 explain", testPgConfig, "EXPLAIN", "", false},
		{"explain 后直接分号", testPgConfig, "EXPLAIN ;", "", false},
		{"括号选项未闭合", testPgConfig, "EXPLAIN (ANALYZE, BUFFERS SELECT 1", "", false},
		{"内层为空", testPgConfig, "EXPLAIN FORMAT=JSON", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotInner, gotAnalyze := ExplainInnerSQL(tc.sql, tc.cfg)
			if gotInner != tc.wantInner {
				t.Fatalf("ExplainInnerSQL(%q) inner = %q, want %q", tc.sql, gotInner, tc.wantInner)
			}
			if gotAnalyze != tc.wantAnalyze {
				t.Fatalf("ExplainInnerSQL(%q) analyze = %v, want %v", tc.sql, gotAnalyze, tc.wantAnalyze)
			}
		})
	}
}

// TestExplainInnerStartIndex 验证 ExplainInnerStart 返回的 token 下标指向内层语句首 token。
func TestExplainInnerStartIndex(t *testing.T) {
	sql := "EXPLAIN (ANALYZE false) /* c */ DELETE FROM t"
	tokens := New(sql, testPgConfig).Tokens
	idx, analyze := ExplainInnerStart(tokens, 0)
	if analyze {
		t.Fatalf("ANALYZE false 应判定为不执行")
	}
	if idx < 0 || idx >= len(tokens) {
		t.Fatalf("未定位到内层语句起点: idx=%d", idx)
	}
	if tokens[idx].Pos != len("EXPLAIN (ANALYZE false) /* c */ ") || tokens[idx].Value != "DELETE" {
		t.Fatalf("内层起点错误: %+v (sql=%q)", tokens[idx], sql)
	}
	if got, _ := ExplainInnerSQL(sql, testPgConfig); got != "DELETE FROM t" {
		t.Fatalf("内层原文错误: %q", got)
	}
}
