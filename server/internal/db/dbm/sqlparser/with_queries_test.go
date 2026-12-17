package sqlparser_test

import (
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// withQueriesStmt 解析并返回 WithStmt 断言
func withQueriesStmt(t *testing.T, d matrixDialect, sql string) *sqlstmt.WithStmt {
	t.Helper()
	st := mustParseMatrix(t, d, sql)
	w, ok := st.(*sqlstmt.WithStmt)
	if !ok {
		t.Fatalf("[%s] 期望 WithStmt, 得到 %T (%s)", d.name, st, sql)
	}
	return w
}

// TestWithStmtQueriesExtractionAllDialects 7 方言 WITH 结构化查询提取：
// CTE 主体与主查询应解析为 SelectStmt 列表，且不影响既有文本/MainType/分类语义
func TestWithStmtQueriesExtractionAllDialects(t *testing.T) {
	cases := []struct {
		name      string
		sql       string
		wantCount int
		wantMain  sqlstmt.StmtType
		check     func(t *testing.T, w *sqlstmt.WithStmt)
	}{
		{
			name: "single-cte", sql: "WITH c AS (SELECT 1) SELECT id FROM c",
			wantCount: 2, wantMain: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				if len(w.Queries[0].Items) != 1 {
					t.Errorf("CTE Select 项数=%d 期望 1", len(w.Queries[0].Items))
				}
				if len(w.Queries[1].From) != 1 || w.Queries[1].From[0].Name != "c" {
					t.Errorf("主查询 FROM 未解析为 c: %+v", w.Queries[1].From)
				}
			},
		},
		{
			name: "multi-cte", sql: "WITH a AS (SELECT 1), b AS (SELECT 2 FROM a) SELECT id FROM b",
			wantCount: 3, wantMain: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				if len(w.Queries[1].From) != 1 || w.Queries[1].From[0].Name != "a" {
					t.Errorf("第二个 CTE FROM 未解析为 a: %+v", w.Queries[1].From)
				}
				if len(w.Queries[2].From) != 1 || w.Queries[2].From[0].Name != "b" {
					t.Errorf("主查询 FROM 未解析为 b: %+v", w.Queries[2].From)
				}
			},
		},
		{
			name: "column-list", sql: "WITH c(x, y) AS (SELECT 1, 2) SELECT x FROM c",
			wantCount: 2, wantMain: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				if len(w.Queries[0].Items) != 2 {
					t.Errorf("CTE Select 项数=%d 期望 2", len(w.Queries[0].Items))
				}
			},
		},
		{
			name: "nested-with", sql: "WITH x AS (WITH y AS (SELECT 1) SELECT id FROM y) SELECT id FROM x",
			wantCount: 3, wantMain: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				for i, q := range w.Queries {
					if q == nil || len(q.Items) == 0 {
						t.Errorf("第 %d 个结构化查询为空: %+v", i, q)
					}
				}
			},
		},
		{
			name: "write-main", sql: "WITH c AS (SELECT 1) DELETE FROM t WHERE id = 1",
			wantCount: 1, wantMain: sqlstmt.StmtTypeDelete,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				if len(w.Queries[0].Items) != 1 {
					t.Errorf("写主语句的 CTE 查询未提取: %+v", w.Queries[0])
				}
			},
		},
		{
			name: "dml-cte-conservative", sql: "WITH d AS (DELETE FROM t RETURNING id) SELECT id FROM d",
			wantCount: 1, wantMain: sqlstmt.StmtTypeDelete,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				// 数据修改型 CTE 主体不建模为 SelectStmt（既有设计边界），主查询仍结构化
				if len(w.Queries[0].From) != 1 || w.Queries[0].From[0].Name != "d" {
					t.Errorf("主查询 FROM 未解析为 d: %+v", w.Queries[0].From)
				}
			},
		},
		{
			name: "union-cte-body", sql: "WITH c AS (SELECT 1 UNION ALL SELECT 2) SELECT id FROM c",
			wantCount: 2, wantMain: sqlstmt.StmtTypeSelect,
			check: func(t *testing.T, w *sqlstmt.WithStmt) {
				if len(w.Queries[0].Unions) != 1 {
					t.Errorf("CTE 内 UNION 分支未建模: %+v", w.Queries[0].Unions)
				}
			},
		},
	}
	for _, d := range matrixDialects() {
		for _, tc := range cases {
			t.Run(d.name+"/"+tc.name, func(t *testing.T) {
				w := withQueriesStmt(t, d, tc.sql)
				if len(w.Queries) != tc.wantCount {
					t.Errorf("[%s] Queries 数量=%d 期望 %d", d.name, len(w.Queries), tc.wantCount)
				}
				if w.MainType != tc.wantMain {
					t.Errorf("[%s] MainType=%q 期望 %q", d.name, w.MainType, tc.wantMain)
				}
				if tc.check != nil && len(w.Queries) == tc.wantCount {
					tc.check(t, w)
				}
				// 结构化提取不改变统一分类结果
				got, err := d.parser.ClassifyStmt(tc.sql)
				if err != nil || got != tc.wantMain {
					t.Errorf("[%s] ClassifyStmt=%q err=%v 期望 %q", d.name, got, err, tc.wantMain)
				}
			})
		}
	}
}

// TestWithStmtTrailingSemicolonQueries 带结尾分号的 WITH 同样提取结构化查询
// （WithStmt.GetText 保留原始结尾分号，提取层内部自行裁剪，不改变原文语义）
func TestWithStmtTrailingSemicolonQueries(t *testing.T) {
	for _, d := range matrixDialects() {
		st, err := d.parser.Parse("WITH c AS (SELECT 1) SELECT id FROM c;")
		if err != nil || st == nil {
			t.Fatalf("[%s] 解析失败: %v", d.name, err)
		}
		w, ok := st.(*sqlstmt.WithStmt)
		if !ok {
			t.Fatalf("[%s] 期望 WithStmt, 得到 %T", d.name, st)
		}
		if len(w.Queries) != 2 {
			t.Errorf("[%s] 带分号 WITH Queries=%d 期望 2", d.name, len(w.Queries))
		}
	}
}

// TestWithStmtQueriesPgSpecific PostgreSQL 扩展形态：MATERIALIZED、SEARCH/CYCLE
func TestWithStmtQueriesPgSpecific(t *testing.T) {
	d := matrixDialectMap()["pgsql"]

	mat := withQueriesStmt(t, d, "WITH c AS MATERIALIZED (SELECT 1), d AS NOT MATERIALIZED (SELECT 2) SELECT id FROM c")
	if len(mat.Queries) != 3 {
		t.Errorf("MATERIALIZED WITH Queries=%d 期望 3", len(mat.Queries))
	}

	search := withQueriesStmt(t, d,
		"WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM t WHERE n < 5) "+
			"SEARCH DEPTH FIRST BY n SET ordercol CYCLE n SET is_cycle USING path SELECT n FROM t")
	if !search.Recursive {
		t.Errorf("SEARCH/CYCLE WITH 未标记 Recursive")
	}
	if len(search.Queries) != 2 {
		t.Errorf("SEARCH/CYCLE WITH Queries=%d 期望 2", len(search.Queries))
	}
}

// TestWithStmtQueriesCapabilityPropagation WITH 内部（CTE 与主查询）能力位校验：
// 历史缺陷：WithStmt 仅文本结构化，CTE/主查询里的窗口函数、PREWHERE 等完全漏检
func TestWithStmtQueriesCapabilityPropagation(t *testing.T) {
	dialects := matrixDialectMap()

	t.Run("pg-window-in-cte", func(t *testing.T) {
		d := dialects["pgsql"]
		sql := "WITH c AS (SELECT ROW_NUMBER() OVER (PARTITION BY d) rn FROM t) SELECT id FROM c"
		w := withQueriesStmt(t, d, sql)
		assertNoCapabilityWarning(t, d, w)
		ws := capWarnings(sqlparser.NewValidatorChain().Validate(w, withoutCap(d.cfg, tokenizer.FeatureWindowFunctions)))
		if len(ws) != 1 {
			t.Errorf("CTE 内窗口函数移除能力位后告警数=%d 期望 1: %+v", len(ws), ws)
		}
	})

	t.Run("pg-window-dedup-across-queries", func(t *testing.T) {
		d := dialects["pgsql"]
		sql := "WITH c AS (SELECT ROW_NUMBER() OVER (PARTITION BY d) rn FROM t) " +
			"SELECT id, ROW_NUMBER() OVER (ORDER BY id) rn FROM c"
		w := withQueriesStmt(t, d, sql)
		ws := capWarnings(sqlparser.NewValidatorChain().Validate(w, withoutCap(d.cfg, tokenizer.FeatureWindowFunctions)))
		if len(ws) != 1 {
			t.Errorf("CTE 与主查询重复能力应去重为 1, 实际 %d: %+v", len(ws), ws)
		}
	})

	t.Run("oracle-hierarchic-in-cte", func(t *testing.T) {
		d := dialects["oracle"]
		sql := "WITH c AS (SELECT id FROM t START WITH pid IS NULL CONNECT BY PRIOR id = pid) SELECT id FROM c"
		w := withQueriesStmt(t, d, sql)
		assertNoCapabilityWarning(t, d, w)
		ws := capWarnings(sqlparser.NewValidatorChain().Validate(w, withoutCap(d.cfg, tokenizer.FeatureHierarchicQuery)))
		if len(ws) != 1 {
			t.Errorf("CTE 内层次查询移除能力位后告警数=%d 期望 1: %+v", len(ws), ws)
		}
	})

	t.Run("clickhouse-prewhere-settings-across-with", func(t *testing.T) {
		d := dialects["clickhouse"]
		sql := "WITH c AS (SELECT id FROM t PREWHERE id > 1) SELECT id FROM c SETTINGS max_threads = 1"
		w := withQueriesStmt(t, d, sql)
		assertNoCapabilityWarning(t, d, w)
		ws := capWarnings(sqlparser.NewValidatorChain().Validate(w, withoutCap(d.cfg, tokenizer.FeaturePrewhereClause)))
		if len(ws) != 1 {
			t.Errorf("CTE 内 PREWHERE 移除能力位后告警数=%d 期望 1: %+v", len(ws), ws)
		}
		ws = capWarnings(sqlparser.NewValidatorChain().Validate(w, withoutCap(d.cfg, tokenizer.FeatureSettingsClause)))
		if len(ws) != 1 {
			t.Errorf("主查询 SETTINGS 移除能力位后告警数=%d 期望 1: %+v", len(ws), ws)
		}
	})

	t.Run("pg-recursive-with", func(t *testing.T) {
		d := dialects["pgsql"]
		sql := "WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM t WHERE n < 5) SELECT n FROM t"
		w := withQueriesStmt(t, d, sql)
		assertNoCapabilityWarning(t, d, w)
		ws := capWarnings(sqlparser.NewValidatorChain().Validate(w, withoutCap(d.cfg, tokenizer.FeatureRecursiveCTE)))
		if len(ws) != 1 {
			t.Errorf("WITH RECURSIVE 移除能力位后告警数=%d 期望 1: %+v", len(ws), ws)
		}
	})

	t.Run("mssql-without-recursive-keyword", func(t *testing.T) {
		d := dialects["mssql"]
		st := mustParseMatrix(t, d, "WITH RECURSIVE t(n) AS (SELECT 1) SELECT n FROM t")
		ws := capWarnings(sqlparser.NewValidatorChain().Validate(st, d.cfg))
		if len(ws) != 1 {
			t.Errorf("mssql 未声明 WITH RECURSIVE，应产生 1 条能力告警: %+v", ws)
		}
	})
}

// TestSelectStarValidatorWithStmt WITH 结构化查询同样触发 SELECT * 性能警告
func TestSelectStarValidatorWithStmt(t *testing.T) {
	for _, d := range matrixDialects() {
		cteStar := withQueriesStmt(t, d, "WITH c AS (SELECT * FROM t) SELECT id FROM c")
		if ws := sqlparser.NewValidatorChain().Validate(cteStar, d.cfg); countWarnings(ws, sqlparser.WarningPerformance) != 1 {
			t.Errorf("[%s] CTE 内 SELECT * 应产生 1 条性能警告: %+v", d.name, ws)
		}
		mainStar := withQueriesStmt(t, d, "WITH c AS (SELECT id FROM t) SELECT * FROM c")
		if ws := sqlparser.NewValidatorChain().Validate(mainStar, d.cfg); countWarnings(ws, sqlparser.WarningPerformance) != 1 {
			t.Errorf("[%s] 主查询 SELECT * 应产生 1 条性能警告: %+v", d.name, ws)
		}
		clean := withQueriesStmt(t, d, "WITH c AS (SELECT id FROM t) SELECT id FROM c")
		if ws := sqlparser.NewValidatorChain().Validate(clean, d.cfg); countWarnings(ws, sqlparser.WarningPerformance) != 0 {
			t.Errorf("[%s] 无星号 WITH 不应产生性能警告: %+v", d.name, ws)
		}
	}
}

func countWarnings(ws []sqlparser.ParseWarning, kind sqlparser.WarningKind) int {
	n := 0
	for _, w := range ws {
		if w.Kind == kind {
			n++
		}
	}
	return n
}

// TestWithStmtQueriesNilSafety 手工构造/纯文本兜底的 WithStmt 不应导致校验 panic
func TestWithStmtQueriesNilSafety(t *testing.T) {
	chain := sqlparser.NewValidatorChain()
	w := &sqlstmt.WithStmt{Base: sqlstmt.Base{Text: "WITH c AS (SELECT 1) SELECT 1"}}
	_ = chain.Validate(w, pgsql.Config)
	_ = chain.Validate(w, mssql.Config)
	w2 := &sqlstmt.WithStmt{Queries: []*sqlstmt.SelectStmt{nil}}
	if ws := chain.Validate(w2, pgsql.Config); len(ws) != 0 {
		t.Errorf("nil 查询节点不应产生告警: %+v", ws)
	}
}
