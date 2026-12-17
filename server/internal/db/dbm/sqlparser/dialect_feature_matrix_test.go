package sqlparser_test

import (
	"sort"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/clickhouse"
	"mayfly-go/internal/db/dbm/sqlparser/dm"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// matrixDialect 全量方言自测入口：每个方言的解析器与词法/能力配置单一来源
type matrixDialect struct {
	name   string
	parser sqlparser.SQLParser
	cfg    tokenizer.DialectConfig
}

func matrixDialects() []matrixDialect {
	return []matrixDialect{
		{"mysql", new(mysql.MysqlParser), mysql.Config},
		{"pgsql", new(pgsql.PgsqlParser), pgsql.Config},
		{"oracle", new(oracle.OracleParser), oracle.Config},
		{"dm", new(dm.DmParser), dm.Config},
		{"mssql", new(mssql.MssqlParser), mssql.Config},
		{"sqlite", new(sqlite.SqliteParser), sqlite.Config},
		{"clickhouse", new(clickhouse.ClickhouseParser), clickhouse.Config},
	}
}

func matrixDialectMap() map[string]matrixDialect {
	m := make(map[string]matrixDialect, 7)
	for _, d := range matrixDialects() {
		m[d.name] = d
	}
	return m
}

func capWarnings(ws []sqlparser.ParseWarning) []sqlparser.ParseWarning {
	var out []sqlparser.ParseWarning
	for _, w := range ws {
		if w.Kind == sqlparser.WarningDialectCapability {
			out = append(out, w)
		}
	}
	return out
}

func mustParseMatrix(t *testing.T, d matrixDialect, sql string) sqlstmt.Stmt {
	t.Helper()
	stmt, err := d.parser.Parse(sql)
	if err != nil {
		t.Fatalf("[%s] 解析失败: %v (SQL=%q)", d.name, err, sql)
	}
	if stmt == nil {
		t.Fatalf("[%s] 解析结果为空: %q", d.name, sql)
	}
	if got, want := normalizeSQL(stmt.GetText()), strings.TrimSuffix(normalizeSQL(sql), ";"); got != want {
		t.Errorf("[%s] 语句未完整消费:\n got=%q\nwant=%q", d.name, got, want)
	}
	return stmt
}

func assertNoCapabilityWarning(t *testing.T, d matrixDialect, stmt sqlstmt.Stmt) {
	t.Helper()
	if ws := capWarnings(sqlparser.NewValidatorChain().Validate(stmt, d.cfg)); len(ws) != 0 {
		t.Errorf("[%s] 本方言已声明支持，不应有方言能力告警: %+v", d.name, ws)
	}
}

func assertCapabilityWarningWhenRemoved(t *testing.T, d matrixDialect, stmt sqlstmt.Stmt, feature string) {
	t.Helper()
	cfg := withoutCap(d.cfg, feature)
	ws := capWarnings(sqlparser.NewValidatorChain().Validate(stmt, cfg))
	if len(ws) == 0 {
		t.Errorf("[%s] 移除能力位 %s 后应产生方言能力告警, 实际无告警", d.name, feature)
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		if v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// TestDialectCapabilityDeclarationsContract 全量方言能力位声明契约：
// 精确钉住 7 个方言的 Capabilities 集合，并验证引用符词法能力与能力位声明一致。
// 这样能力表漂移（漏声明/错声明）会在单测层直接暴露，而不是线上产生误告警或漏告警。
func TestDialectCapabilityDeclarationsContract(t *testing.T) {
	want := map[string][]string{
		"mysql": {
			tokenizer.FeatureBacktickQuote,
			tokenizer.FeatureIndexHints,
			tokenizer.FeatureInsertInsertIgnore,
			tokenizer.FeatureInsertOnDuplicateKey,
			tokenizer.FeatureInsertReplaceInto,
			tokenizer.FeatureJSONOperators,
			tokenizer.FeatureLateralJoin,
			tokenizer.FeatureRecursiveCTE,
			tokenizer.FeatureStraightJoin,
			tokenizer.FeatureWindowFunctions,
		},
		"pgsql": {
			tokenizer.FeatureArrayOperators,
			tokenizer.FeatureDistinctOn,
			tokenizer.FeatureFetchFirst,
			tokenizer.FeatureInsertOnConflict,
			tokenizer.FeatureJSONOperators,
			tokenizer.FeatureLateralJoin,
			tokenizer.FeatureRecursiveCTE,
			tokenizer.FeatureReturning,
			tokenizer.FeatureSampleClause,
			tokenizer.FeatureWindowFunctions,
		},
		"oracle": {
			tokenizer.FeatureFetchFirst,
			tokenizer.FeatureFlashbackQuery,
			tokenizer.FeatureHierarchicQuery,
			tokenizer.FeatureLateralJoin,
			tokenizer.FeatureModelClause,
			tokenizer.FeaturePivotClause,
			tokenizer.FeatureRowNumPagination,
			tokenizer.FeatureWindowFunctions,
		},
		"dm": {
			tokenizer.FeatureFetchFirst,
			tokenizer.FeatureHierarchicQuery,
			tokenizer.FeatureLateralJoin,
			tokenizer.FeaturePivotClause,
			tokenizer.FeatureRowNumPagination,
			tokenizer.FeatureTopClause,
			tokenizer.FeatureWindowFunctions,
		},
		"mssql": {
			tokenizer.FeatureBracketQuote,
			tokenizer.FeatureCrossApply,
			tokenizer.FeatureFetchFirst,
			tokenizer.FeatureNoLockHint,
			tokenizer.FeatureOutputClause,
			tokenizer.FeaturePivotClause,
			tokenizer.FeatureSampleClause,
			tokenizer.FeatureTopClause,
			tokenizer.FeatureWindowFunctions,
		},
		"sqlite": {
			tokenizer.FeatureAutoincrement,
			tokenizer.FeatureBacktickQuote,
			tokenizer.FeatureBracketQuote,
			tokenizer.FeatureInsertOnConflict,
			tokenizer.FeatureInsertOr,
			tokenizer.FeatureInsertReplaceInto,
			tokenizer.FeaturePragma,
			tokenizer.FeatureRecursiveCTE,
			tokenizer.FeatureReturning,
			tokenizer.FeatureWindowFunctions,
			tokenizer.FeatureWithoutRowid,
		},
		"clickhouse": {
			tokenizer.FeatureArrayJoin,
			tokenizer.FeatureBacktickQuote,
			tokenizer.FeatureFinalClause,
			tokenizer.FeatureGlobalJoin,
			tokenizer.FeaturePrewhereClause,
			tokenizer.FeatureRecursiveCTE,
			tokenizer.FeatureSampleClause,
			tokenizer.FeatureSettingsClause,
			tokenizer.FeatureWindowFunctions,
		},
	}

	dialects := matrixDialectMap()
	for name, wantCaps := range want {
		d, ok := dialects[name]
		if !ok {
			t.Fatalf("缺少方言 %s", name)
		}
		got := sortedKeys(d.cfg.Capabilities)
		wantSorted := append([]string(nil), wantCaps...)
		sort.Strings(wantSorted)
		if strings.Join(got, ",") != strings.Join(wantSorted, ",") {
			t.Errorf("[%s] Capabilities 声明与契约不一致:\n got=%v\nwant=%v", name, got, wantSorted)
		}
		// 值表约定：只允许 true 项（NewCapabilities 生成），且空能力位不可为真
		for k, v := range d.cfg.Capabilities {
			if k == "" || !v {
				t.Errorf("[%s] Capabilities 存在非法项 %q=%v", name, k, v)
			}
		}
		if d.cfg.Supports("not.declared.feature") {
			t.Errorf("[%s] 未声明能力位不应返回 true", name)
		}
		// 引用符词法能力与能力位同源：启用了反引号/方括号引用就必须声明对应能力位
		if d.cfg.IdentQuoting.BacktickAsIdentifier && !d.cfg.Supports(tokenizer.FeatureBacktickQuote) {
			t.Errorf("[%s] 词法支持反引号引用但未声明 FeatureBacktickQuote", name)
		}
		if d.cfg.IdentQuoting.BracketQuote && !d.cfg.Supports(tokenizer.FeatureBracketQuote) {
			t.Errorf("[%s] 词法支持方括号引用但未声明 FeatureBracketQuote", name)
		}
		if !d.cfg.Supports(tokenizer.FeatureWindowFunctions) {
			t.Errorf("[%s] 应支持窗口函数", name)
		}
	}

	// NewCapabilities 语义：空入参返回 nil；nil map 查询恒 false；自定义键可开放登记
	if tokenizer.NewCapabilities() != nil {
		t.Errorf("空参数 NewCapabilities 应返回 nil")
	}
	custom := tokenizer.NewCapabilities("custom.feature")
	if !custom["custom.feature"] || len(custom) != 1 {
		t.Errorf("NewCapabilities 构造异常: %+v", custom)
	}
	var nilCfg tokenizer.DialectConfig
	if nilCfg.Supports("custom.feature") {
		t.Errorf("nil Capabilities 不应支持任何能力")
	}
}

// TestAllDialectsKeywordScoping 词法关键字作用域契约：方言专属关键字不得泄漏到其他方言，
// 否则会把其他方言的合法裸标识符误当子句边界。
func TestAllDialectsKeywordScoping(t *testing.T) {
	scope := map[string][]string{
		"PREWHERE":      {"clickhouse"},
		"SETTINGS":      {"clickhouse"},
		"FINAL":         {"clickhouse"},
		"ARRAY":         {"clickhouse"},
		"SAMPLE":        {"clickhouse"},
		"OUTPUT":        {"mssql"},
		"APPLY":         {"mssql"},
		"TABLESAMPLE":   {"mssql", "pgsql"},
		"STRAIGHT_JOIN": {"mysql"},
		"IGNORE":        {"mysql"},
		"USE":           {"mysql"},
		"FORCE":         {"mysql"},
		"LATERAL":       {"dm", "mysql", "oracle", "pgsql"},
		"MINUS":         {"dm", "oracle"},
		"USING":         {"dm", "mysql", "oracle", "pgsql", "sqlite"},
	}
	dialects := matrixDialects()
	for word, allowed := range scope {
		allowSet := make(map[string]bool, len(allowed))
		for _, n := range allowed {
			allowSet[n] = true
		}
		for _, d := range dialects {
			if got, want := d.cfg.IsKeyword(word), allowSet[d.name]; got != want {
				t.Errorf("[%s] 关键字 %s 作用域异常: got=%v want=%v", d.name, word, got, want)
			}
		}
	}
}

// TestAllDialectsFeatureMatrix 全量方言 × 全量结构化能力自测：
// 每项在适用方言上验证 解析成功 + 完整消费 + AST 结构化字段 + 本方言无能力告警 +
// 移除该能力位后校验器产生告警。
func TestAllDialectsFeatureMatrix(t *testing.T) {
	all := []string{"mysql", "pgsql", "oracle", "dm", "mssql", "sqlite", "clickhouse"}
	dialects := matrixDialectMap()

	type featureCase struct {
		name         string
		feature      string
		dialects     []string
		sql          string
		sqlByDialect map[string]string
		check        func(t *testing.T, d matrixDialect, st sqlstmt.Stmt)
	}

	windowCheck := func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
		sel, ok := st.(*sqlstmt.SelectStmt)
		if !ok || sel.Having == nil || sel.Having.Root == nil {
			t.Fatalf("[%s] HAVING 未建树: %T", d.name, st)
		}
		cmp, ok := sel.Having.Root.(*sqlstmt.BinaryExpr)
		if !ok || cmp.Op != ">" {
			t.Fatalf("[%s] HAVING 顶层应为 >: %T", d.name, sel.Having.Root)
		}
		w, ok := cmp.Left.(*sqlstmt.WindowExpr)
		if !ok {
			t.Fatalf("[%s] 左侧应为 WindowExpr: %T", d.name, cmp.Left)
		}
		if w.Function != "ROW_NUMBER" || len(w.PartitionBy) != 1 || len(w.OrderBy) != 1 || !w.OrderBy[0].Desc {
			t.Errorf("[%s] WindowExpr 字段异常: %+v", d.name, w)
		}
	}

	windowProjectionCheck := func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
		sel := st.(*sqlstmt.SelectStmt)
		if len(sel.Items) != 2 || sel.Items[0].Expr == nil || sel.Items[0].Expr.Root == nil {
			t.Fatalf("[%s] 投影项未结构化: %+v", d.name, sel.Items)
		}
		w, ok := sel.Items[0].Expr.Root.(*sqlstmt.WindowExpr)
		if !ok || w.Function != "ROW_NUMBER" {
			t.Errorf("[%s] 投影窗口函数应为 WindowExpr(%s): %T", d.name, w.Function, sel.Items[0].Expr.Root)
		}
		if sel.Items[1].Expr == nil || sel.Items[1].Expr.Root == nil {
			t.Fatalf("[%s] 第二投影项未结构化", d.name)
		}
		if w2, ok := sel.Items[1].Expr.Root.(*sqlstmt.WindowExpr); !ok || !w2.Star {
			t.Errorf("[%s] COUNT(*) OVER Star 丢失: %T", d.name, sel.Items[1].Expr.Root)
		}
	}

	cases := []featureCase{
		{
			name: "window-functions", feature: tokenizer.FeatureWindowFunctions, dialects: all,
			sql:   "SELECT id FROM t HAVING ROW_NUMBER() OVER (PARTITION BY dept ORDER BY salary DESC) > 1",
			check: windowCheck,
		},
		{
			name: "window-projection", feature: tokenizer.FeatureWindowFunctions, dialects: all,
			sql:   "SELECT ROW_NUMBER() OVER (PARTITION BY dept ORDER BY salary DESC) AS rn, COUNT(*) OVER () AS c FROM t",
			check: windowProjectionCheck,
		},
		{
			name: "json-operators", feature: tokenizer.FeatureJSONOperators, dialects: []string{"mysql", "pgsql"},
			sql: "SELECT id FROM t WHERE payload->>'name' = 'x'",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				eq, ok := sel.Where.Root.(*sqlstmt.BinaryExpr)
				if !ok || eq.Op != "=" {
					t.Fatalf("[%s] WHERE 顶层应为 =: %T", d.name, sel.Where.Root)
				}
				jsonOp, ok := eq.Left.(*sqlstmt.BinaryExpr)
				if !ok || jsonOp.Op != "->>" {
					t.Errorf("[%s] JSON 运算符未结构化: %T", d.name, eq.Left)
				}
			},
		},
		{
			name: "array-operators", feature: tokenizer.FeatureArrayOperators, dialects: []string{"pgsql"},
			sql: "SELECT id FROM t WHERE id = ANY(ARRAY[1, 2])",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				found := false
				sqlparser.WalkExpr(sel.Where.Root, func(n sqlstmt.ExprNode) bool {
					if raw, ok := n.(*sqlstmt.RawExpr); ok && raw.Kind == sqlstmt.RawExprArray {
						found = true
					}
					return true
				})
				if !found {
					t.Errorf("[%s] 数组谓词 RawExprArray 未建出: %+v", d.name, sel.Where)
				}
			},
		},
		{
			name: "distinct-on", feature: tokenizer.FeatureDistinctOn, dialects: []string{"pgsql"},
			sql: "SELECT DISTINCT ON (a, b) a, b, c FROM t ORDER BY a, b",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.DistinctOn != "a, b" || !sel.Distinct || len(sel.Items) != 3 {
					t.Errorf("[%s] DISTINCT ON 字段异常: %+v items=%+v", d.name, sel.DistinctOn, sel.Items)
				}
			},
		},
		{
			name: "prewhere", feature: tokenizer.FeaturePrewhereClause, dialects: []string{"clickhouse"},
			sql: "SELECT id FROM t PREWHERE a > 0",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.Prewhere == nil || strings.TrimSpace(sel.Prewhere.Text) != "a > 0" || sel.Where == nil {
					t.Errorf("[%s] PREWHERE 字段异常: pre=%+v where=%+v", d.name, sel.Prewhere, sel.Where)
				}
			},
		},
		{
			name: "settings", feature: tokenizer.FeatureSettingsClause, dialects: []string{"clickhouse"},
			sql: "SELECT id FROM t SETTINGS max_threads = 4",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if !strings.Contains(sel.Settings, "max_threads = 4") {
					t.Errorf("[%s] Settings 字段异常: %q", d.name, sel.Settings)
				}
			},
		},
		{
			name: "array-join", feature: tokenizer.FeatureArrayJoin, dialects: []string{"clickhouse"},
			sql: "SELECT id FROM t ARRAY JOIN arr AS x",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if !sel.ArrayJoin || !strings.Contains(sel.ArrayJoinText, "ARRAY JOIN arr AS x") {
					t.Errorf("[%s] ArrayJoin 字段异常: flag=%v text=%q", d.name, sel.ArrayJoin, sel.ArrayJoinText)
				}
			},
		},
		{
			name: "final", feature: tokenizer.FeatureFinalClause, dialects: []string{"clickhouse"},
			sql: "SELECT id FROM t FINAL",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Final || sel.From[0].HintsText != "FINAL" {
					t.Errorf("[%s] FINAL 字段异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "sample", feature: tokenizer.FeatureSampleClause, dialects: []string{"clickhouse"},
			sql: "SELECT id FROM t SAMPLE 0.1",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Sample || !strings.Contains(sel.From[0].HintsText, "SAMPLE") {
					t.Errorf("[%s] SAMPLE 字段异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "tablesample", feature: tokenizer.FeatureSampleClause, dialects: []string{"pgsql", "mssql"},
			sqlByDialect: map[string]string{
				"pgsql": "SELECT id FROM t TABLESAMPLE BERNOULLI (10)",
				"mssql": "SELECT id FROM t TABLESAMPLE (10 PERCENT)",
			},
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Sample || sel.From[0].Alias != "" || !strings.Contains(sel.From[0].HintsText, "TABLESAMPLE") {
					t.Errorf("[%s] TABLESAMPLE 建模异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "global-join", feature: tokenizer.FeatureGlobalJoin, dialects: []string{"clickhouse"},
			sql: "SELECT t1.id FROM t1 GLOBAL JOIN t2 ON t1.id = t2.id",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || sel.From[0].Alias != "" || len(sel.Joins) != 1 || !sel.Joins[0].Global {
					t.Errorf("[%s] GLOBAL JOIN 建模异常: from=%+v joins=%+v", d.name, sel.From, sel.Joins)
				}
			},
		},
		{
			name: "model", feature: tokenizer.FeatureModelClause, dialects: []string{"oracle"},
			sql: "SELECT id FROM t WHERE x = 1 MODEL DIMENSION BY (id) MEASURES (v)",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if !sel.Model || !strings.Contains(sel.ModelText, "MODEL DIMENSION BY") {
					t.Errorf("[%s] MODEL 字段异常: flag=%v text=%q", d.name, sel.Model, sel.ModelText)
				}
			},
		},
		{
			name: "hierarchic", feature: tokenizer.FeatureHierarchicQuery, dialects: []string{"oracle", "dm"},
			sql: "SELECT id FROM t START WITH pid IS NULL CONNECT BY NOCYCLE PRIOR id = pid",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.Hierarchic == nil || !sel.Hierarchic.NoCycle ||
					!strings.Contains(sel.Hierarchic.StartWith, "pid IS NULL") ||
					!strings.Contains(sel.Hierarchic.ConnectBy, "PRIOR") {
					t.Errorf("[%s] Hierarchic 建模异常: %+v", d.name, sel.Hierarchic)
				}
			},
		},
		{
			name: "pivot", feature: tokenizer.FeaturePivotClause, dialects: []string{"oracle", "dm", "mssql"},
			sqlByDialect: map[string]string{
				"oracle": "SELECT id FROM t PIVOT (SUM(x) FOR y IN ('a','b')) p",
				"dm":     "SELECT id FROM t PIVOT (SUM(x) FOR y IN ('a','b')) p",
				"mssql":  "SELECT id FROM t PIVOT (SUM(x) FOR y IN ([a],[b])) p",
			},
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Pivot || sel.From[0].PivotText == "" ||
					sel.From[0].Alias != "p" || sel.From[0].Name != "t" {
					t.Errorf("[%s] PIVOT 建模异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "flashback", feature: tokenizer.FeatureFlashbackQuery, dialects: []string{"oracle"},
			sql: "SELECT id FROM t AS OF TIMESTAMP '2024-01-01 00:00:00'",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].Flashback || !strings.Contains(sel.From[0].FlashbackText, "AS OF TIMESTAMP") || sel.From[0].Alias != "" {
					t.Errorf("[%s] Flashback 建模异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "rownum", feature: tokenizer.FeatureRowNumPagination, dialects: []string{"oracle", "dm"},
			sql: "SELECT id FROM t WHERE ROWNUM <= 10",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				found := false
				sqlparser.WalkExpr(sel.Where.Root, func(n sqlstmt.ExprNode) bool {
					if c, ok := n.(*sqlstmt.ColumnRef); ok && strings.EqualFold(c.Name(), "ROWNUM") {
						found = true
					}
					return true
				})
				if !found {
					t.Errorf("[%s] ROWNUM 列引用未建出: %+v", d.name, sel.Where)
				}
			},
		},
		{
			name: "top", feature: tokenizer.FeatureTopClause, dialects: []string{"dm", "mssql"},
			sql: "SELECT TOP 5 a FROM t",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.Limit == nil || sel.Limit.Count != 5 {
					t.Errorf("[%s] TOP 未结构化: %+v", d.name, sel.Limit)
				}
			},
		},
		{
			name: "fetch-first", feature: tokenizer.FeatureFetchFirst, dialects: []string{"pgsql", "oracle", "dm", "mssql"},
			sql: "SELECT id FROM t ORDER BY id OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if sel.Limit == nil || sel.Limit.Offset != 5 || sel.Limit.Count != 10 {
					t.Errorf("[%s] OFFSET/FETCH 未结构化: %+v", d.name, sel.Limit)
				}
			},
		},
		{
			name: "lateral", feature: tokenizer.FeatureLateralJoin, dialects: []string{"mysql", "pgsql", "oracle", "dm"},
			sql: "SELECT t1.id FROM t1 JOIN LATERAL (SELECT id FROM t2) s ON true",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || !sel.Joins[0].Table.Lateral || sel.Joins[0].Table.Subquery == nil {
					t.Errorf("[%s] LATERAL 建模异常: %+v", d.name, sel.Joins)
				}
			},
		},
		{
			name: "straight-join", feature: tokenizer.FeatureStraightJoin, dialects: []string{"mysql"},
			sql: "SELECT t1.id FROM t1 STRAIGHT_JOIN t2 ON t1.id = t2.id",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureStraightJoin || sel.Joins[0].Kind != sqlstmt.JoinKindInner {
					t.Errorf("[%s] STRAIGHT_JOIN 建模异常: %+v", d.name, sel.Joins)
				}
			},
		},
		{
			name: "index-hints", feature: tokenizer.FeatureIndexHints, dialects: []string{"mysql"},
			sql: "SELECT id FROM t USE INDEX (idx1) WHERE id > 1",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].IndexHint || !strings.Contains(sel.From[0].HintsText, "USE INDEX (idx1)") {
					t.Errorf("[%s] 索引提示建模异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "backtick-quote", feature: tokenizer.FeatureBacktickQuote, dialects: []string{"mysql", "sqlite", "clickhouse"},
			sql: "SELECT `id` FROM `t`",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].BacktickQuoted || sel.From[0].Name != "t" {
					t.Errorf("[%s] 反引号表名建模异常: %+v", d.name, sel.From)
				}
				if len(sel.Items) != 1 || sel.Items[0].ColumnName != "id" {
					t.Errorf("[%s] 反引号列名建模异常: %+v", d.name, sel.Items)
				}
			},
		},
		{
			name: "bracket-quote", feature: tokenizer.FeatureBracketQuote, dialects: []string{"mssql", "sqlite"},
			sql: "SELECT [id] FROM [t]",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].BracketQuoted || sel.From[0].Name != "t" {
					t.Errorf("[%s] 方括号表名建模异常: %+v", d.name, sel.From)
				}
			},
		},
		{
			name: "cross-apply", feature: tokenizer.FeatureCrossApply, dialects: []string{"mssql"},
			sql: "SELECT t1.id FROM t1 CROSS APPLY (SELECT id FROM t2 WHERE t2.id = t1.id) x",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureCrossApply ||
					sel.Joins[0].Kind != sqlstmt.JoinKindCross || sel.Joins[0].Table.Subquery == nil {
					t.Errorf("[%s] CROSS APPLY 建模异常: %+v", d.name, sel.Joins)
				}
			},
		},
		{
			name: "output-clause", feature: tokenizer.FeatureOutputClause, dialects: []string{"mssql"},
			sql: "INSERT INTO t (a) OUTPUT inserted.id VALUES (1)",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				ins, ok := st.(*sqlstmt.InsertStmt)
				if !ok || !strings.Contains(ins.OutputClause, "OUTPUT inserted.id") {
					t.Fatalf("[%s] OUTPUT 子句未建模: %T %+v", d.name, st, ins)
				}
				if len(ins.Columns) != 1 || ins.Columns[0] != "a" || len(ins.ValueRows) != 1 {
					t.Errorf("[%s] OUTPUT 后 VALUES 丢失: cols=%v rows=%v", d.name, ins.Columns, ins.ValueRows)
				}
			},
		},
		{
			name: "no-lock", feature: tokenizer.FeatureNoLockHint, dialects: []string{"mssql"},
			sql: "SELECT id FROM t WITH (NOLOCK) WHERE id > 1",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				sel := st.(*sqlstmt.SelectStmt)
				if len(sel.From) != 1 || !sel.From[0].NoLock || !strings.Contains(sel.From[0].HintsText, "WITH (NOLOCK)") {
					t.Errorf("[%s] NOLOCK 建模异常: %+v", d.name, sel.From)
				}
				if sel.Where == nil || strings.TrimSpace(sel.Where.Text) != "id > 1" {
					t.Errorf("[%s] NOLOCK 后 WHERE 丢失: %+v", d.name, sel.Where)
				}
			},
		},
		{
			name: "recursive-cte", feature: tokenizer.FeatureRecursiveCTE, dialects: []string{"mysql", "pgsql", "sqlite", "clickhouse"},
			sql: "WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM t WHERE n < 10) SELECT id FROM t",
			check: func(t *testing.T, d matrixDialect, st sqlstmt.Stmt) {
				w, ok := st.(*sqlstmt.WithStmt)
				if !ok || !w.Recursive {
					t.Errorf("[%s] WITH RECURSIVE 未回填: %T %+v", d.name, st, w)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, name := range tc.dialects {
				d, ok := dialects[name]
				if !ok {
					t.Fatalf("未知方言 %s", name)
				}
				sql := tc.sql
				if s, ok := tc.sqlByDialect[name]; ok {
					sql = s
				}
				if sql == "" {
					t.Fatalf("[%s] 用例缺少 SQL", name)
				}
				stmt := mustParseMatrix(t, d, sql)
				if tc.check != nil {
					tc.check(t, d, stmt)
				}
				assertNoCapabilityWarning(t, d, stmt)
				assertCapabilityWarningWhenRemoved(t, d, stmt, tc.feature)
			}
		})
	}
}

// TestAllDialectsConflictClauses 冲突处理子句（方言无关 ConflictClause）全量方言覆盖
func TestAllDialectsConflictClauses(t *testing.T) {
	dialects := matrixDialectMap()
	cases := []struct {
		name    string
		dialect string
		sql     string
		feature string
		textSub string
	}{
		{"mysql-insert-ignore", "mysql", "INSERT IGNORE INTO t (a) VALUES (1)", tokenizer.FeatureInsertInsertIgnore, "IGNORE"},
		{"mysql-replace-into", "mysql", "REPLACE INTO t (a) VALUES (1)", tokenizer.FeatureInsertReplaceInto, "REPLACE"},
		{"mysql-on-duplicate", "mysql", "INSERT INTO t (a) VALUES (1) ON DUPLICATE KEY UPDATE a = 2", tokenizer.FeatureInsertOnDuplicateKey, "ON DUPLICATE KEY UPDATE"},
		{"pgsql-on-conflict", "pgsql", "INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO NOTHING", tokenizer.FeatureInsertOnConflict, "ON CONFLICT"},
		{"sqlite-on-conflict", "sqlite", "INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO NOTHING", tokenizer.FeatureInsertOnConflict, "ON CONFLICT"},
		{"sqlite-insert-or", "sqlite", "INSERT OR REPLACE INTO t (a) VALUES (1)", tokenizer.FeatureInsertOr, "OR REPLACE"},
		{"sqlite-replace-into", "sqlite", "REPLACE INTO t (a) VALUES (1)", tokenizer.FeatureInsertReplaceInto, "REPLACE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := dialects[tc.dialect]
			st := mustParseMatrix(t, d, tc.sql)
			ins, ok := st.(*sqlstmt.InsertStmt)
			if !ok {
				t.Fatalf("[%s] REPLACE/INSERT 应解析为 InsertStmt: %T", tc.dialect, st)
			}
			if !ins.HasConflictClause || ins.Conflict == nil {
				t.Fatalf("[%s] 冲突形态未标记: %+v", tc.dialect, ins)
			}
			if ins.Conflict.Feature != tc.feature {
				t.Errorf("[%s] Conflict.Feature=%q want=%q", tc.dialect, ins.Conflict.Feature, tc.feature)
			}
			if !strings.Contains(strings.ToUpper(ins.Conflict.Text), tc.textSub) {
				t.Errorf("[%s] Conflict.Text=%q 应包含 %q", tc.dialect, ins.Conflict.Text, tc.textSub)
			}
			if !ins.HasReturning && strings.Contains(strings.ToUpper(tc.sql), "RETURNING") {
				t.Errorf("[%s] HasReturning 未回填", tc.dialect)
			}
			if len(ins.ValueRows) == 0 {
				t.Errorf("[%s] VALUES 行未解析", tc.dialect)
			}
			assertNoCapabilityWarning(t, d, st)
			assertCapabilityWarningWhenRemoved(t, d, st, tc.feature)
			// 分类必须是 insert（SQLite REPLACE INTO 曾落入 OtherStmt）
			if typ, err := d.parser.ClassifyStmt(tc.sql); err != nil || typ != sqlstmt.StmtTypeInsert {
				t.Errorf("[%s] 分类异常: type=%q err=%v（期望 insert）", tc.dialect, typ, err)
			}
		})
	}
}

// TestReturningAllDMLDialects INSERT/UPDATE/DELETE RETURNING 在声明支持的方言上全量结构化
func TestReturningAllDMLDialects(t *testing.T) {
	dialects := matrixDialectMap()
	sqls := []string{
		"INSERT INTO t (a) VALUES (1) RETURNING id",
		"UPDATE t SET a = 1 WHERE id = 1 RETURNING a",
		"DELETE FROM t WHERE id = 1 RETURNING id",
	}
	for _, name := range []string{"pgsql", "sqlite"} {
		d := dialects[name]
		for _, sql := range sqls {
			st := mustParseMatrix(t, d, sql)
			var hasReturning bool
			switch v := st.(type) {
			case *sqlstmt.InsertStmt:
				hasReturning = v.HasReturning
			case *sqlstmt.UpdateStmt:
				hasReturning = v.HasReturning
			case *sqlstmt.DeleteStmt:
				hasReturning = v.HasReturning
			default:
				t.Fatalf("[%s] 意外类型: %T", name, st)
			}
			if !hasReturning {
				t.Errorf("[%s] HasReturning 未回填: %q", name, sql)
			}
			assertNoCapabilityWarning(t, d, st)
			assertCapabilityWarningWhenRemoved(t, d, st, tokenizer.FeatureReturning)
		}
	}
}

// TestJoinHintAndClauseIsolation 结构标记不受标识符同名/近似词误触发（校验器不靠文本子串猜测）
func TestJoinHintAndClauseIsolation(t *testing.T) {
	dialects := matrixDialectMap()

	// 非 T-SQL 方言中 apply / straight_join 作为列名/别名不得触发 APPLY/STRAIGHT_JOIN 能力告警
	for _, tc := range []struct {
		dialect string
		sql     string
	}{
		{"pgsql", "SELECT t1.id FROM t1 JOIN t2 apply ON t1.id = t2.id"},
		{"pgsql", "SELECT t1.id FROM t1 JOIN t2 ON t1.straight_join = t2.id"},
		{"mysql", "SELECT t1.id FROM t1 JOIN t2 ON t1.apply = t2.id"},
		{"oracle", "SELECT t1.id FROM t1 JOIN t2 ON t1.straight_join = t2.id"},
		{"clickhouse", "SELECT t1.id FROM t1 JOIN t2 ON t1.global = t2.id"},
	} {
		d := dialects[tc.dialect]
		st := mustParseMatrix(t, d, tc.sql)
		assertNoCapabilityWarning(t, d, st)
	}

	// T-SQL WITH (INDEX(nolock_idx)) 不能因包含 NOLOCK 子串被误判为 WITH (NOLOCK)
	ms := dialects["mssql"]
	st := mustParseMatrix(t, ms, "SELECT id FROM t WITH (INDEX(nolock_idx)) WHERE id > 1")
	sel := st.(*sqlstmt.SelectStmt)
	if len(sel.From) != 1 || sel.From[0].NoLock {
		t.Errorf("INDEX(nolock_idx) 误触发 NoLock: %+v", sel.From)
	}
	if got := capWarnings(sqlparser.NewValidatorChain().Validate(st, withoutCap(ms.cfg, tokenizer.FeatureNoLockHint))); len(got) != 0 {
		t.Errorf("未使用 NOLOCK 时移除 NoLockHint 不应告警: %+v", got)
	}

	// Oracle MERGE 的列名 output 不能误触发 OUTPUT 能力
	ora := dialects["oracle"]
	mergeSQL := "MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.output = s.v"
	st = mustParseMatrix(t, ora, mergeSQL)
	m, ok := st.(*sqlstmt.MergeStmt)
	if !ok || m.HasOutput {
		t.Fatalf("MERGE 列名 output 误触发 HasOutput: %T %+v", st, m)
	}
	if got := capWarnings(sqlparser.NewValidatorChain().Validate(st, ora.cfg)); len(got) != 0 {
		t.Errorf("oracle 下 MERGE 列名 output 不应告警: %+v", got)
	}

	// ClickHouse 专属子句词在其余 6 个方言中必须按普通列名解析，不截断 WHERE/投影
	for _, d := range matrixDialects() {
		if d.name == "clickhouse" {
			continue
		}
		sql := "SELECT settings, prewhere, final, sample, array FROM t WHERE settings = 1 AND prewhere = 2 AND final = 3"
		st := mustParseMatrix(t, d, sql)
		sel, ok := st.(*sqlstmt.SelectStmt)
		if !ok || len(sel.Items) != 5 {
			t.Errorf("[%s] 列名被方言关键字误伤: %+v", d.name, st)
			continue
		}
		if sel.Where == nil || !strings.Contains(sel.Where.Text, "final = 3") {
			t.Errorf("[%s] WHERE 被方言关键字截断: %+v", d.name, sel.Where)
		}
		assertNoCapabilityWarning(t, d, st)
	}
}

// TestAllDialectsCoreStatementMatrix 7 个方言的基础语句解析/完整消费/分类一致性
func TestAllDialectsCoreStatementMatrix(t *testing.T) {
	dialects := matrixDialects()
	cases := []struct {
		sql  string
		want sqlstmt.StmtType
	}{
		{"SELECT id FROM t WHERE a = 1", sqlstmt.StmtTypeSelect},
		{"SELECT id FROM t GROUP BY id HAVING COUNT(*) > 1 ORDER BY id DESC LIMIT 5", sqlstmt.StmtTypeSelect},
		{"select id from t where a = 1 group by id order by id desc", sqlstmt.StmtTypeSelect},
		{"INSERT INTO t (a, b) VALUES (1, 'x')", sqlstmt.StmtTypeInsert},
		{"UPDATE t SET a = 1, b = 2 WHERE id = 1", sqlstmt.StmtTypeUpdate},
		{"DELETE FROM t WHERE id = 1", sqlstmt.StmtTypeDelete},
		{"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.v = s.v", sqlstmt.StmtTypeMerge},
		{"CREATE TABLE t (id INT PRIMARY KEY, name VARCHAR(32))", sqlstmt.StmtTypeDDL},
		{"ALTER TABLE t ADD COLUMN c INT", sqlstmt.StmtTypeDDL},
		{"DROP TABLE IF EXISTS t", sqlstmt.StmtTypeDDL},
		{"TRUNCATE TABLE t", sqlstmt.StmtTypeDDL},
		{"EXPLAIN SELECT id FROM t", sqlstmt.StmtTypeOtherRead},
		{"WITH c AS (SELECT 1) SELECT * FROM c", sqlstmt.StmtTypeSelect},
		{"VACUUM", sqlstmt.StmtTypeOtherRead},
		{"CALL proc_write()", sqlstmt.StmtTypeOtherWrite},
		{"LOAD DATA INFILE 'x' INTO TABLE t", sqlstmt.StmtTypeOtherWrite},
	}
	for _, d := range dialects {
		for _, tc := range cases {
			st := mustParseMatrix(t, d, tc.sql)
			if st == nil {
				continue
			}
			typ, err := d.parser.ClassifyStmt(tc.sql)
			if err != nil {
				t.Errorf("[%s] 分类失败 %q: %v", d.name, tc.sql, err)
				continue
			}
			if typ != tc.want {
				t.Errorf("[%s] 分类异常 %q: got=%q want=%q", d.name, tc.sql, typ, tc.want)
			}
		}
	}
}

// TestMssqlOuterApplyAndTVF CROSS/OUTER APPLY 子查询与表值函数两种形态
func TestMssqlOuterApplyAndTVF(t *testing.T) {
	d := matrixDialectMap()["mssql"]

	st := mustParseMatrix(t, d, "SELECT t1.id FROM t1 OUTER APPLY (SELECT TOP 1 id FROM t2 WHERE t2.id = t1.id) x")
	sel := st.(*sqlstmt.SelectStmt)
	if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureCrossApply ||
		sel.Joins[0].Kind != sqlstmt.JoinKindLeft || sel.Joins[0].Table.Subquery == nil {
		t.Errorf("OUTER APPLY 建模异常: %+v", sel.Joins)
	}
	assertNoCapabilityWarning(t, d, st)
	assertCapabilityWarningWhenRemoved(t, d, st, tokenizer.FeatureCrossApply)

	// 表值函数形态：函数名不得进入表清单，但原文须完整保留且带能力位
	sql := "SELECT t1.id FROM t1 CROSS APPLY fn_split(t1.id) x"
	st = mustParseMatrix(t, d, sql)
	sel = st.(*sqlstmt.SelectStmt)
	if len(sel.Joins) != 1 || sel.Joins[0].Feature != tokenizer.FeatureCrossApply || sel.Joins[0].Table.Name != "" {
		t.Errorf("APPLY 表值函数建模异常: %+v", sel.Joins)
	}
	if !strings.Contains(sel.Joins[0].Text, "fn_split") {
		t.Errorf("APPLY 表值函数原文未保留: %q", sel.Joins[0].Text)
	}
	assertNoCapabilityWarning(t, d, st)

	// 非 mssql 配置下同一 AST 必须触发 CrossApply 告警
	cfg := withoutCap(d.cfg, tokenizer.FeatureCrossApply)
	if got := capWarnings(sqlparser.NewValidatorChain().Validate(st, cfg)); len(got) == 0 {
		t.Errorf("CrossApply 能力关闭后应告警")
	}
}

// TestSqliteReplaceIntoSemantics SQLite REPLACE INTO 作为 upsert 必须标记冲突形态并分类为 insert
func TestSqliteReplaceIntoSemantics(t *testing.T) {
	d := matrixDialectMap()["sqlite"]
	for _, sql := range []string{
		"REPLACE INTO t (id, name) VALUES (1, 'a')",
		"replace into t (id, name) values (1, 'a')",
	} {
		st := mustParseMatrix(t, d, sql)
		ins, ok := st.(*sqlstmt.InsertStmt)
		if !ok {
			t.Fatalf("REPLACE INTO 应解析为 InsertStmt: %T", st)
		}
		if !ins.HasConflictClause || ins.Conflict == nil ||
			ins.Conflict.Feature != tokenizer.FeatureInsertReplaceInto || ins.Conflict.Text != "REPLACE" {
			t.Errorf("REPLACE INTO 冲突描述异常: %+v", ins.Conflict)
		}
		if ins.Table.Name != "t" || len(ins.Columns) != 2 || len(ins.ValueRows) != 1 {
			t.Errorf("REPLACE INTO 结构异常: %+v", ins)
		}
		if typ, err := d.parser.ClassifyStmt(sql); err != nil || typ != sqlstmt.StmtTypeInsert {
			t.Errorf("REPLACE INTO 分类异常: type=%q err=%v", typ, err)
		}
	}
}
