package sqlparser_test

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// TestAllDialectsClassifyStmtAgreement 方言 ClassifyStmt 与统一入口 sqlparser.Classify 全量一致性：
// 两个入口必须给出同一分类（历史缺陷：方言 ClassifyStmt 只看 Kind，把 EXPLAIN/WITH/只读 Other 误判 other-write）
func TestAllDialectsClassifyStmtAgreement(t *testing.T) {
	cases := []struct {
		sql  string
		want sqlstmt.StmtType
	}{
		{"SELECT id FROM t", sqlstmt.StmtTypeSelect},
		{"SELECT id INTO bak FROM t", sqlstmt.StmtTypeInsert},
		{"INSERT INTO t (a) VALUES (1)", sqlstmt.StmtTypeInsert},
		{"UPDATE t SET a = 1 WHERE id = 1", sqlstmt.StmtTypeUpdate},
		{"DELETE FROM t WHERE id = 1", sqlstmt.StmtTypeDelete},
		{"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.v = s.v", sqlstmt.StmtTypeMerge},
		{"CREATE TABLE t (a INT)", sqlstmt.StmtTypeDDL},
		{"DROP TABLE IF EXISTS t", sqlstmt.StmtTypeDDL},
		{"EXPLAIN SELECT id FROM t", sqlstmt.StmtTypeOtherRead},
		{"EXPLAIN ANALYZE SELECT id FROM t", sqlstmt.StmtTypeOtherWrite},
		{"WITH c AS (SELECT 1) SELECT id FROM c", sqlstmt.StmtTypeSelect},
		{"WITH c AS (SELECT 1) DELETE FROM t WHERE id = 1", sqlstmt.StmtTypeDelete},
		{"VACUUM", sqlstmt.StmtTypeOtherRead},
		{"KILL 123", sqlstmt.StmtTypeOtherWrite},
		{"CALL proc_write()", sqlstmt.StmtTypeOtherWrite},
		{"LOAD DATA INFILE 'x' INTO TABLE t", sqlstmt.StmtTypeOtherWrite},
	}
	for _, d := range matrixDialects() {
		for _, tc := range cases {
			st := mustParseMatrix(t, d, tc.sql)
			gotDialect, err := d.parser.ClassifyStmt(tc.sql)
			if err != nil {
				t.Errorf("[%s] ClassifyStmt(%q) err: %v", d.name, tc.sql, err)
				continue
			}
			gotUnified := sqlparser.Classify(d.parser, sqlparser.NewSplitter(d.cfg), tc.sql, st, nil)
			if gotDialect != tc.want || gotUnified != tc.want {
				t.Errorf("[%s] 分类不一致 %q: dialect=%q unified=%q want=%q",
					d.name, tc.sql, gotDialect, gotUnified, tc.want)
			}
		}
	}
}

// TestAllDialectsWalkAndCollectRecursive 7 方言递归结构遍历一致：
// CollectTables / WalkSelects 展开派生表、投影子查询、WHERE 子查询与 UNION 分支
func TestAllDialectsWalkAndCollectRecursive(t *testing.T) {
	sql := "SELECT (SELECT COUNT(*) FROM cnt_t) AS c, id FROM (SELECT id FROM deep_t) b WHERE id IN (SELECT id FROM third_t) UNION SELECT id FROM archive_t"
	for _, d := range matrixDialects() {
		st := mustParseMatrix(t, d, sql)
		sel, ok := st.(*sqlstmt.SelectStmt)
		if !ok {
			t.Fatalf("[%s] 期望 SelectStmt: %T", d.name, st)
		}
		count := 0
		sqlparser.WalkSelects(sel, func(s *sqlstmt.SelectStmt) {
			if s != nil {
				count++
			}
		})
		if count != 5 {
			t.Errorf("[%s] WalkSelects 递归节点数=%d 期望 5", d.name, count)
		}
		got := strings.Join(sqlparser.CollectTables(sel), ",")
		for _, want := range []string{"deep_t", "third_t", "archive_t", "cnt_t"} {
			if !strings.Contains(got, want) {
				t.Errorf("[%s] CollectTables 缺 %s: %s", d.name, want, got)
			}
		}
		if strings.Contains(got, "(SELECT") {
			t.Errorf("[%s] CollectTables 不应包含派生表括号原文: %s", d.name, got)
		}
	}
}

// TestAllDialectsParseWithWarnings 7 方言诊断入口：nil splitter 不 panic、括号行列定位一致
func TestAllDialectsParseWithWarnings(t *testing.T) {
	for _, d := range matrixDialects() {
		res := sqlparser.ParseWithWarnings(d.parser, nil, "SELECT * FROM t")
		if res.Err != nil {
			t.Errorf("[%s] ParseWithWarnings 解析失败: %v", d.name, res.Err)
			continue
		}
		hasPerf := false
		for _, w := range res.Warnings {
			if w.Kind == sqlparser.WarningPerformance {
				hasPerf = true
			}
		}
		if !hasPerf {
			t.Errorf("[%s] 缺少 SELECT * 性能告警: %+v", d.name, res.Warnings)
		}

		res2 := sqlparser.ParseWithWarnings(d.parser, sqlparser.NewSplitter(d.cfg), "SELECT a\nFROM (t")
		foundParen := false
		for _, w := range res2.Warnings {
			if w.Kind == sqlparser.WarningUnmatchedParen {
				foundParen = true
				if w.Line != 2 || w.Column != 6 {
					t.Errorf("[%s] 括号告警行列错误: line=%d col=%d", d.name, w.Line, w.Column)
				}
			}
		}
		if !foundParen {
			t.Errorf("[%s] 缺少括号不配对告警: %+v", d.name, res2.Warnings)
		}
	}
}

// TestAllDialectsPaginationRewriteSmoke 7 方言分页改写入口冒烟：各自产出符合方言语法的分页子句
func TestAllDialectsPaginationRewriteSmoke(t *testing.T) {
	baseSQL := "SELECT id FROM t ORDER BY id"
	cases := map[string]struct {
		wantAll    string
		wantOffset string
		offsetOnly string
	}{
		"mysql":      {"LIMIT 10 OFFSET 5", "LIMIT 10", "LIMIT 18446744073709551615 OFFSET 5"},
		"pgsql":      {"LIMIT 10 OFFSET 5", "LIMIT 10", "OFFSET 5"},
		"sqlite":     {"LIMIT 10 OFFSET 5", "LIMIT 10", "LIMIT -1 OFFSET 5"},
		"clickhouse": {"LIMIT 10 OFFSET 5", "LIMIT 10", "OFFSET 5"},
		"oracle":     {"OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY", "FETCH NEXT 10 ROWS ONLY", "OFFSET 5 ROWS"},
		"dm":         {"OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY", "FETCH NEXT 10 ROWS ONLY", "OFFSET 5 ROWS"},
		"mssql":      {"OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY", "FETCH NEXT 10 ROWS ONLY", "OFFSET 5 ROWS"},
	}
	for _, d := range matrixDialects() {
		want, ok := cases[d.name]
		if !ok {
			t.Fatalf("分页契约缺少方言 %s", d.name)
		}
		out, err := d.parser.RewritePagination(baseSQL, 5, 10)
		if err != nil || !strings.Contains(out, want.wantAll) || !strings.HasPrefix(out, baseSQL) {
			t.Errorf("[%s] 分页改写(offset=5,limit=10) 异常: out=%q err=%v", d.name, out, err)
		}
		out, err = d.parser.RewritePagination(baseSQL, 0, 10)
		if err != nil || !strings.Contains(out, want.wantOffset) {
			t.Errorf("[%s] 分页改写(limit-only) 异常: out=%q err=%v", d.name, out, err)
		}
		out, err = d.parser.RewritePagination(baseSQL, 5, 0)
		if err != nil || !strings.Contains(out, want.offsetOnly) {
			t.Errorf("[%s] 分页改写(offset-only) 异常: out=%q err=%v", d.name, out, err)
		}
		// 改写结果应能被原方言重新完整解析
		if _, err := d.parser.Parse(out); err != nil {
			t.Errorf("[%s] 分页改写结果解析失败: %q err=%v", d.name, out, err)
		}
	}
}
