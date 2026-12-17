package sqlparser_test

import (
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

type optDialect struct {
	name   string
	parser sqlparser.SQLParser
	split  sqlparser.SQLSplitter
}

func optAllDialects() []optDialect {
	return []optDialect{
		{"mysql", new(mysql.MysqlParser), sqlparser.NewSplitter(mysql.Config)},
		{"pgsql", new(pgsql.PgsqlParser), sqlparser.NewSplitter(pgsql.Config)},
		{"oracle", new(oracle.OracleParser), sqlparser.NewSplitter(oracle.Config)},
		{"dm", new(dm.DmParser), sqlparser.NewSplitter(dm.Config)},
		{"mssql", new(mssql.MssqlParser), sqlparser.NewSplitter(mssql.Config)},
		{"sqlite", new(sqlite.SqliteParser), sqlparser.NewSplitter(sqlite.Config)},
		{"clickhouse", new(clickhouse.ClickhouseParser), sqlparser.NewSplitter(clickhouse.Config)},
	}
}

// TestWindowExprStructured 窗口函数结构化解析：PARTITION BY / ORDER BY / 帧定义
// 覆盖大小写混合与全部 7 方言（OVER/PARTITION/ROWS 等为位置性非保留字，按词值匹配）
func TestWindowExprStructured(t *testing.T) {
	sqls := []string{
		"SELECT id FROM t HAVING ROW_NUMBER() OVER (PARTITION BY dept ORDER BY salary DESC ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) > 1",
		"select id from t having row_number() over (partition by dept order by salary desc rows between unbounded preceding and current row) > 1",
	}
	for _, d := range optAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			for _, sql := range sqls {
				stmt, err := d.parser.Parse(sql)
				if err != nil {
					t.Fatalf("parse err: %v", err)
				}
				sel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok || sel.Having == nil || sel.Having.Root == nil {
					t.Fatalf("HAVING 未建树: %T", stmt)
				}
				cmp, ok := sel.Having.Root.(*sqlstmt.BinaryExpr)
				if !ok || cmp.Op != ">" {
					t.Fatalf("顶层应为 > BinaryExpr: %T", sel.Having.Root)
				}
				w, ok := cmp.Left.(*sqlstmt.WindowExpr)
				if !ok {
					t.Fatalf("左侧应为 WindowExpr: %T", cmp.Left)
				}
				if w.Function != "ROW_NUMBER" {
					t.Errorf("Function=%s", w.Function)
				}
				if len(w.PartitionBy) != 1 {
					t.Errorf("PartitionBy len=%d", len(w.PartitionBy))
				}
				if len(w.OrderBy) != 1 || w.OrderBy[0].Text != "salary" || !w.OrderBy[0].Desc {
					t.Errorf("OrderBy=%+v", w.OrderBy)
				}
				if w.Frame == nil {
					t.Fatalf("Frame 未解析")
				}
				if w.Frame.Type != "ROWS" || w.Frame.Start != "UNBOUNDED PRECEDING" || w.Frame.End != "CURRENT ROW" {
					t.Errorf("Frame=%+v", w.Frame)
				}
				// 原始文本完整覆盖（保留原大小写）
				if !strings.Contains(strings.ToUpper(w.Text()), "OVER") {
					t.Errorf("WindowExpr Raw 不含 OVER: %q", w.Text())
				}
			}
		})
	}
}

// TestWindowExprStarDistinct COUNT(*) / COUNT(DISTINCT x) OVER 保真
func TestWindowExprStarDistinct(t *testing.T) {
	for _, d := range optAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			stmt, err := d.parser.Parse("SELECT id FROM t HAVING COUNT(*) OVER (PARTITION BY k) > 5")
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel := stmt.(*sqlstmt.SelectStmt)
			cmp, _ := sel.Having.Root.(*sqlstmt.BinaryExpr)
			w, ok := cmp.Left.(*sqlstmt.WindowExpr)
			if !ok {
				t.Fatalf("应为 WindowExpr: %T", cmp.Left)
			}
			if !w.Star {
				t.Error("Star 丢失")
			}
			if !strings.Contains(w.String(), "COUNT(*)") {
				t.Errorf("String 丢 Star: %s", w.String())
			}
			if !strings.Contains(sqlparser.GenerateFromExpr(w), "COUNT(*)") {
				t.Errorf("GenerateFromExpr 丢 Star: %s", sqlparser.GenerateFromExpr(w))
			}

			stmt2, err := d.parser.Parse("SELECT id FROM t HAVING COUNT(DISTINCT x) OVER (PARTITION BY k) > 5")
			if err != nil {
				t.Fatalf("parse err2: %v", err)
			}
			sel2 := stmt2.(*sqlstmt.SelectStmt)
			cmp2, _ := sel2.Having.Root.(*sqlstmt.BinaryExpr)
			w2, ok := cmp2.Left.(*sqlstmt.WindowExpr)
			if !ok {
				t.Fatalf("应为 WindowExpr: %T", cmp2.Left)
			}
			if !w2.Distinct {
				t.Error("Distinct 丢失")
			}
			if !strings.Contains(sqlparser.GenerateFromExpr(w2), "COUNT(DISTINCT x)") {
				t.Errorf("生成丢 Distinct: %s", sqlparser.GenerateFromExpr(w2))
			}
		})
	}
}

// TestCastExtractFallback CAST/EXTRACT 畸形形态降级：不丢括号、不吞后续子句、
// 降级节点保留 RawExprKind 与完整原文
func TestCastExtractFallback(t *testing.T) {
	sqls := []struct {
		sql  string
		kind sqlstmt.RawExprKind
		raw  string
	}{
		{"SELECT id FROM t WHERE CAST(a INT) = 1 ORDER BY id", sqlstmt.RawExprCast, "CAST(a INT)"},
		{"SELECT id FROM t WHERE EXTRACT(YEAR d) = 2024 ORDER BY id", sqlstmt.RawExprExtract, "EXTRACT(YEAR d)"},
	}
	for _, d := range optAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			for _, tt := range sqls {
				stmt, err := d.parser.Parse(tt.sql)
				if err != nil {
					t.Fatalf("parse err: %v", err)
				}
				sel, ok := stmt.(*sqlstmt.SelectStmt)
				if !ok || sel.Where == nil || sel.Where.Root == nil {
					t.Fatalf("WHERE 未建树: %T", stmt)
				}
				eq, ok := sel.Where.Root.(*sqlstmt.BinaryExpr)
				if !ok || eq.Op != "=" {
					t.Fatalf("WHERE 顶层应为 = BinaryExpr: %T", sel.Where.Root)
				}
				raw, ok := eq.Left.(*sqlstmt.RawExpr)
				if !ok {
					t.Fatalf("左侧应降级为 RawExpr: %T", eq.Left)
				}
				if raw.Kind != tt.kind {
					t.Errorf("Kind=%d want %d", raw.Kind, tt.kind)
				}
				if raw.Raw != tt.raw {
					t.Errorf("Raw=%q want %q", raw.Raw, tt.raw)
				}
				// 后续 ORDER BY 必须完好（降级不得丢括号/吞子句）
				if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "id" {
					t.Errorf("OrderBy=%+v", sel.OrderBy)
				}
			}
		})
	}
}

// TestLowercaseOrderByGroupBy 小写关键字子句解析（ExpectValue 大小写不敏感）
func TestLowercaseOrderByGroupBy(t *testing.T) {
	p := new(mysql.MysqlParser)
	stmt, err := p.Parse("select id from t group by a order by a desc")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel := stmt.(*sqlstmt.SelectStmt)
	if len(sel.GroupBy) != 1 || strings.TrimSpace(sel.GroupBy[0]) != "a" {
		t.Errorf("GroupBy=%q", sel.GroupBy)
	}
	if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "a" || !sel.OrderBy[0].Desc {
		t.Errorf("OrderBy=%+v", sel.OrderBy)
	}
}

// TestGeneratorSqlGeneration SQL 生成器：UNION 顺序、LIMIT 原文保留、TOP、标识符按需引用
func TestGeneratorSqlGeneration(t *testing.T) {
	// UNION 之后才是全局 ORDER BY / LIMIT
	pg := new(pgsql.PgsqlParser)
	pgGen := sqlparser.NewSQLGenerator(pgsql.Config)
	stmt, err := pg.Parse("SELECT a FROM t1 UNION SELECT b FROM t2 ORDER BY 1 LIMIT 10")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	out := pgGen.GenerateStmt(stmt)
	if iu, io := strings.Index(out, "UNION"), strings.Index(out, "ORDER BY"); iu < 0 || io < 0 || iu > io {
		t.Errorf("UNION 应在 ORDER BY 前: %q", out)
	}
	if !strings.HasSuffix(out, "LIMIT 10") {
		t.Errorf("LIMIT 应在最后: %q", out)
	}

	// LIMIT 原文保留（含 OFFSET 形态）
	stmt2, err := pg.Parse("SELECT * FROM t LIMIT 10 OFFSET 5")
	if err != nil {
		t.Fatalf("parse err2: %v", err)
	}
	out2 := pgGen.GenerateStmt(stmt2)
	if !strings.HasSuffix(out2, "LIMIT 10 OFFSET 5") {
		t.Errorf("LIMIT 原文未保留: %q", out2)
	}

	// MSSQL TOP 位于 SELECT 与投影之间
	ms := new(mssql.MssqlParser)
	msGen := sqlparser.NewSQLGenerator(mssql.Config)
	stmt3, err := ms.Parse("SELECT TOP 10 a FROM t")
	if err != nil {
		t.Fatalf("parse err3: %v", err)
	}
	out3 := msGen.GenerateStmt(stmt3)
	if out3 != "SELECT TOP 10 a FROM t" {
		t.Errorf("MSSQL TOP 生成异常: %q", out3)
	}

	// 简单标识符不加引号（避免 PG 大小写折叠语义漂移）
	stmt4, err := pg.Parse("SELECT id FROM Users WHERE x = 1 ORDER BY a DESC LIMIT 5")
	if err != nil {
		t.Fatalf("parse err4: %v", err)
	}
	out4 := pgGen.GenerateStmt(stmt4)
	if strings.Contains(out4, `"Users"`) {
		t.Errorf("简单标识符不应被引号包裹: %q", out4)
	}
	if !strings.Contains(out4, "FROM Users") {
		t.Errorf("表名异常: %q", out4)
	}
}

// TestParseWithWarningsAndValidators 诊断警告：nil splitter 不 panic、括号/行列、SELECT *、方言能力位
func TestParseWithWarningsAndValidators(t *testing.T) {
	p := new(mysql.MysqlParser)

	// nil splitter 不 panic，仍能给出 SELECT * 警告
	res := sqlparser.ParseWithWarnings(p, nil, "SELECT * FROM t")
	if res.Err != nil {
		t.Fatalf("parse err: %v", res.Err)
	}
	hasStar := false
	for _, w := range res.Warnings {
		if w.Kind == sqlparser.WarningPerformance {
			hasStar = true
		}
	}
	if !hasStar {
		t.Errorf("缺少 SELECT * 性能警告: %+v", res.Warnings)
	}

	// 括号不配对：行/列为 1-based 且定位准确
	split := sqlparser.NewSplitter(mysql.Config)
	res2 := sqlparser.ParseWithWarnings(p, split, "SELECT a\nFROM (t")
	foundParen := false
	for _, w := range res2.Warnings {
		if w.Kind == sqlparser.WarningUnmatchedParen {
			foundParen = true
			if w.Line != 2 || w.Column != 6 {
				t.Errorf("行列定位错误: line=%d col=%d", w.Line, w.Column)
			}
		}
	}
	if !foundParen {
		t.Errorf("缺少括号不配对警告: %+v", res2.Warnings)
	}

	// 方言能力位：StdConfig(无 WindowFunctions) 对窗口函数给出 Info 警告；
	// pgsql 已声明支持则不告警
	windowSQL := "SELECT id FROM t HAVING ROW_NUMBER() OVER (PARTITION BY d) > 1"
	pgp := new(pgsql.PgsqlParser)
	resStd := sqlparser.ParseWithWarnings(pgp, nil, windowSQL)
	hasCap := false
	for _, w := range resStd.Warnings {
		if w.Kind == sqlparser.WarningDialectCapability {
			hasCap = true
		}
	}
	if !hasCap {
		t.Errorf("StdConfig 下缺少方言能力位警告: %+v", resStd.Warnings)
	}
	resPg := sqlparser.ParseWithWarnings(pgp, sqlparser.NewSplitter(pgsql.Config), windowSQL)
	for _, w := range resPg.Warnings {
		if w.Kind == sqlparser.WarningDialectCapability {
			t.Errorf("pgsql 已声明支持窗口函数，不应有该警告: %+v", w)
		}
	}
}

// withoutCap 返回删除了指定能力键的 DialectConfig 副本（测试用，不改动原配置）
func withoutCap(cfg tokenizer.DialectConfig, features ...string) tokenizer.DialectConfig {
	copied := make(map[string]bool, len(cfg.Capabilities))
	for k, v := range cfg.Capabilities {
		if v {
			copied[k] = true
		}
	}
	for _, f := range features {
		delete(copied, f)
	}
	cfg.Capabilities = copied
	return cfg
}

// TestCapabilitiesWired 方言能力位已接线（防止声明了结构但配置全零的假能力表）
func TestCapabilitiesWired(t *testing.T) {
	if !mysql.Config.Supports(tokenizer.FeatureBacktickQuote) || !mysql.Config.Supports(tokenizer.FeatureInsertOnDuplicateKey) ||
		!mysql.Config.Supports(tokenizer.FeatureWindowFunctions) || mysql.Config.Supports(tokenizer.FeatureInsertOnConflict) {
		t.Errorf("mysql Capabilities 接线异常: %+v", mysql.Config.Capabilities)
	}
	if !pgsql.Config.Supports(tokenizer.FeatureInsertOnConflict) || !pgsql.Config.Supports(tokenizer.FeatureReturning) ||
		!pgsql.Config.Supports(tokenizer.FeatureJSONOperators) || pgsql.Config.Supports(tokenizer.FeatureInsertOnDuplicateKey) {
		t.Errorf("pgsql Capabilities 接线异常: %+v", pgsql.Config.Capabilities)
	}
	if !oracle.Config.Supports(tokenizer.FeatureHierarchicQuery) || !oracle.Config.Supports(tokenizer.FeatureRowNumPagination) ||
		oracle.Config.Supports(tokenizer.FeatureInsertOnConflict) {
		t.Errorf("oracle Capabilities 接线异常: %+v", oracle.Config.Capabilities)
	}
	if !dm.Config.Supports(tokenizer.FeatureHierarchicQuery) || !dm.Config.Supports(tokenizer.FeatureRowNumPagination) {
		t.Errorf("dm Capabilities 接线异常: %+v", dm.Config.Capabilities)
	}
	if !mssql.Config.Supports(tokenizer.FeatureTopClause) || !mssql.Config.Supports(tokenizer.FeatureBracketQuote) ||
		!mssql.Config.Supports(tokenizer.FeatureCrossApply) || mssql.Config.Supports(tokenizer.FeatureInsertOnDuplicateKey) {
		t.Errorf("mssql Capabilities 接线异常: %+v", mssql.Config.Capabilities)
	}
	if !sqlite.Config.Supports(tokenizer.FeatureInsertOr) || !sqlite.Config.Supports(tokenizer.FeaturePragma) ||
		sqlite.Config.Supports(tokenizer.FeatureTopClause) {
		t.Errorf("sqlite Capabilities 接线异常: %+v", sqlite.Config.Capabilities)
	}
	if !clickhouse.Config.Supports(tokenizer.FeatureFinalClause) || !clickhouse.Config.Supports(tokenizer.FeaturePrewhereClause) ||
		clickhouse.Config.Supports(tokenizer.FeatureTopClause) {
		t.Errorf("clickhouse Capabilities 接线异常: %+v", clickhouse.Config.Capabilities)
	}
}

// TestCollectTablesRecursive 表收集：含 UNION 分支与 WHERE 子查询、去重、派生表不展开
func TestCollectTablesRecursive(t *testing.T) {
	p := new(pgsql.PgsqlParser)
	stmt, err := p.Parse("SELECT * FROM users u JOIN orders o ON u.id = o.uid WHERE u.id IN (SELECT uid FROM admins) UNION SELECT * FROM archive")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel := stmt.(*sqlstmt.SelectStmt)
	tables := sqlparser.CollectTables(sel)
	got := strings.Join(tables, ",")
	for _, want := range []string{"users", "orders", "admins", "archive"} {
		if !strings.Contains(got, want) {
			t.Errorf("CollectTables 缺 %s: %s", want, got)
		}
	}
}

// TestSelectItemExprAST 投影项结构化表达式（含窗口函数/CAST/算术/列/降级）
func TestSelectItemExprAST(t *testing.T) {
	sql := "SELECT CAST(a AS INT) AS x, ROW_NUMBER() OVER (PARTITION BY d ORDER BY s DESC) AS rn, id + 1 AS y, id, u.phone FROM t u"
	for _, d := range optAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			stmt, err := d.parser.Parse(sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel := stmt.(*sqlstmt.SelectStmt)
			if len(sel.Items) != 5 {
				t.Fatalf("items len=%d", len(sel.Items))
			}
			it0 := sel.Items[0]
			if it0.Expr == nil || it0.Expr.Root == nil {
				t.Fatalf("item0 Expr 未建树: %+v", it0)
			}
			if _, ok := it0.Expr.Root.(*sqlstmt.CastExpr); !ok {
				t.Errorf("item0 应为 CastExpr: %T", it0.Expr.Root)
			}
			if it0.Alias != "x" {
				t.Errorf("item0 alias=%q", it0.Alias)
			}
			it1 := sel.Items[1]
			if it1.Expr == nil {
				t.Fatalf("item1 Expr nil")
			}
			if _, ok := it1.Expr.Root.(*sqlstmt.WindowExpr); !ok {
				t.Errorf("item1 应为 WindowExpr: %T", it1.Expr.Root)
			}
			if it1.Alias != "rn" {
				t.Errorf("item1 alias=%q", it1.Alias)
			}
			it2 := sel.Items[2]
			if it2.Expr == nil {
				t.Fatalf("item2 Expr nil")
			}
			if b, ok := it2.Expr.Root.(*sqlstmt.BinaryExpr); !ok || b.Op != "+" {
				t.Errorf("item2 应为 + BinaryExpr: %T", it2.Expr.Root)
			}
			it3 := sel.Items[3]
			if it3.Expr == nil {
				t.Fatalf("item3 Expr nil")
			}
			if _, ok := it3.Expr.Root.(*sqlstmt.ColumnRef); !ok {
				t.Errorf("item3 应为 ColumnRef: %T", it3.Expr.Root)
			}
			it4 := sel.Items[4]
			if it4.Expr == nil {
				t.Fatalf("item4 Expr nil")
			}
			if c, ok := it4.Expr.Root.(*sqlstmt.ColumnRef); !ok || len(c.Parts) != 2 {
				t.Errorf("item4 应为限定 ColumnRef: %T", it4.Expr.Root)
			}

			// 星号项 Expr 保持 nil
			stmtStar, err := d.parser.Parse("SELECT * FROM t")
			if err != nil {
				t.Fatalf("star parse err: %v", err)
			}
			selStar := stmtStar.(*sqlstmt.SelectStmt)
			if selStar.Items[0].Kind != sqlstmt.SelectItemStar || selStar.Items[0].Expr != nil {
				t.Errorf("星号项 Expr 应为 nil: %+v", selStar.Items[0])
			}
			stmtTStar, err := d.parser.Parse("SELECT u.* FROM users u")
			if err != nil {
				t.Fatalf("t.* parse err: %v", err)
			}
			selTStar := stmtTStar.(*sqlstmt.SelectStmt)
			if selTStar.Items[0].Kind != sqlstmt.SelectItemStar || selTStar.Items[0].Expr != nil {
				t.Errorf("t.* Expr 应为 nil: %+v", selTStar.Items[0])
			}
		})
	}

	// 降级项：表达式无法完整建模时保留 Text、Root 为 nil
	p := new(mysql.MysqlParser)
	stmt, err := p.Parse("SELECT a COLLATE utf8mb4_bin FROM t")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel := stmt.(*sqlstmt.SelectStmt)
	if sel.Items[0].Expr == nil {
		t.Fatalf("降级项 Expr 应为非 nil（含 Text）")
	}
	if sel.Items[0].Expr.Root != nil {
		t.Errorf("COLLATE 项应降级 Root=nil: %T", sel.Items[0].Expr.Root)
	}
	if !strings.Contains(strings.ToUpper(sel.Items[0].Expr.Text), "COLLATE") {
		t.Errorf("降级项 Text 丢失: %q", sel.Items[0].Expr.Text)
	}
}

// TestDerivedTableSubqueryAST 派生表结构化 + 表收集递归到派生表/投影子查询
func TestDerivedTableSubqueryAST(t *testing.T) {
	for _, d := range optAllDialects() {
		t.Run(d.name, func(t *testing.T) {
			stmt, err := d.parser.Parse("SELECT * FROM (SELECT id FROM inner_t WHERE x = 1) d")
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			sel := stmt.(*sqlstmt.SelectStmt)
			if len(sel.From) != 1 || sel.From[0].Subquery == nil {
				t.Fatalf("派生表 Subquery 缺失: %+v", sel.From)
			}
			if !strings.HasPrefix(sel.From[0].Name, "(") {
				t.Errorf("派生表 Name 应保留括号原文: %q", sel.From[0].Name)
			}
			inner := sel.From[0].Subquery
			if len(inner.From) != 1 || inner.From[0].Name != "inner_t" {
				t.Errorf("派生表内部表解析异常: %+v", inner.From)
			}
			if inner.Where == nil || inner.Where.Root == nil {
				t.Errorf("派生表内部 WHERE 未建树")
			}
			tables := strings.Join(sqlparser.CollectTables(sel), ",")
			if !strings.Contains(tables, "inner_t") {
				t.Errorf("CollectTables 未展开派生表: %s", tables)
			}
		})
	}

	pg := new(pgsql.PgsqlParser)
	// JOIN 派生表 + WHERE 子查询 + 投影子查询 + 多层嵌套派生表
	stmt, err := pg.Parse("SELECT (SELECT COUNT(*) FROM cnt_t) AS c, id FROM (SELECT * FROM (SELECT id FROM deep_t) a) b JOIN (SELECT uid FROM other_t) o ON b.id = o.uid WHERE id IN (SELECT kid FROM third_t)")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	sel := stmt.(*sqlstmt.SelectStmt)
	tables := strings.Join(sqlparser.CollectTables(sel), ",")
	for _, want := range []string{"deep_t", "other_t", "third_t", "cnt_t"} {
		if !strings.Contains(tables, want) {
			t.Errorf("CollectTables 缺 %s: %s", want, tables)
		}
	}
	for _, bad := range []string{"(SELECT"} {
		if strings.Contains(tables, bad) {
			t.Errorf("CollectTables 不应包含括号原文项: %s", tables)
		}
	}
}

// TestRemainingCapabilitiesStructured 所有剩余扩展位的结构化字段与能力位校验
func TestRemainingCapabilitiesStructured(t *testing.T) {
	chain := sqlparser.NewValidatorChain()
	capCount := func(ws []sqlparser.ParseWarning, sub string) int {
		n := 0
		for _, w := range ws {
			if w.Kind == sqlparser.WarningDialectCapability && strings.Contains(strings.ToLower(w.Message), strings.ToLower(sub)) {
				n++
			}
		}
		return n
	}
	// ---------- MSSQL: OUTPUT 子句 ----------
	ms := new(mssql.MssqlParser)
	insStmt, err := ms.Parse("INSERT INTO users (name) OUTPUT inserted.id VALUES ('John')")
	if err != nil {
		t.Fatalf("insert output parse err: %v", err)
	}
	ins := insStmt.(*sqlstmt.InsertStmt)
	if !strings.Contains(ins.OutputClause, "OUTPUT inserted.id") {
		t.Errorf("INSERT OutputClause=%q", ins.OutputClause)
	}
	if !strings.Contains(ins.GetText(), "VALUES") {
		t.Errorf("INSERT OUTPUT 后的 VALUES 丢失: %q", ins.GetText())
	}
	if len(ins.Columns) != 1 || ins.Columns[0] != "name" {
		t.Errorf("INSERT columns=%v", ins.Columns)
	}
	if capCount(chain.Validate(insStmt, mssql.Config), "output") != 0 {
		t.Errorf("mssql 声明 OUTPUT 不应告警")
	}
	cfgOut := withoutCap(mssql.Config, tokenizer.FeatureOutputClause)
	if capCount(chain.Validate(insStmt, cfgOut), "output") != 1 {
		t.Errorf("OutputClause=false 应告警(insert)")
	}

	updStmt, err := ms.Parse("UPDATE users SET status = 0 OUTPUT deleted.status, inserted.status WHERE id = 1")
	if err != nil {
		t.Fatalf("update output parse err: %v", err)
	}
	upd := updStmt.(*sqlstmt.UpdateStmt)
	if !strings.Contains(upd.OutputClause, "OUTPUT deleted.status") {
		t.Errorf("UPDATE OutputClause=%q", upd.OutputClause)
	}
	if len(upd.Set) != 1 || strings.TrimSpace(upd.Set[0].Value.Text) != "0" {
		t.Errorf("UPDATE SET 赋值被 OUTPUT 污染: %+v", upd.Set)
	}
	if upd.Where == nil || upd.Where.Root == nil {
		t.Errorf("UPDATE WHERE 未建树: %+v", upd.Where)
	}

	delStmt, err := ms.Parse("DELETE FROM users OUTPUT deleted.* WHERE status = 0")
	if err != nil {
		t.Fatalf("delete output parse err: %v", err)
	}
	del := delStmt.(*sqlstmt.DeleteStmt)
	if !strings.Contains(del.OutputClause, "OUTPUT deleted.*") {
		t.Errorf("DELETE OutputClause=%q", del.OutputClause)
	}
	if len(del.Tables) != 1 || del.Tables[0].Name != "users" || del.Tables[0].Alias != "" {
		t.Errorf("DELETE OUTPUT 污染表清单: %+v", del.Tables)
	}
	if del.Where == nil || del.Where.Root == nil {
		t.Errorf("DELETE WHERE 未建树")
	}

	mergeStmt, err := ms.Parse("MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.v = s.v OUTPUT inserted.id")
	if err != nil {
		t.Fatalf("merge parse err: %v", err)
	}
	if m, ok := mergeStmt.(*sqlstmt.MergeStmt); !ok || !m.HasOutput {
		t.Errorf("MergeStmt.HasOutput 未标记: %#v", mergeStmt)
	}
	if capCount(chain.Validate(mergeStmt, cfgOut), "output") != 1 {
		t.Errorf("Merge OUTPUT 在 OutputClause=false 下应告警")
	}

	// ---------- MSSQL: 方括号引用 + WITH (NOLOCK) ----------
	nolockStmt, err := ms.Parse("SELECT * FROM [dbo].[users] WITH (NOLOCK)")
	if err != nil {
		t.Fatalf("nolock parse err: %v", err)
	}
	nlSel := nolockStmt.(*sqlstmt.SelectStmt)
	if len(nlSel.From) != 1 || !nlSel.From[0].BracketQuoted || !nlSel.From[0].NoLock {
		t.Errorf("NOLOCK/Bracket 标志缺失: %+v", nlSel.From)
	}
	if capCount(chain.Validate(nolockStmt, mssql.Config), "nolock") != 0 || capCount(chain.Validate(nolockStmt, mssql.Config), "bracket") != 0 {
		t.Errorf("mssql 声明 NOLOCK/方括号不应告警")
	}
	if capCount(chain.Validate(nolockStmt, withoutCap(mssql.Config, tokenizer.FeatureNoLockHint)), "nolock") != 1 {
		t.Errorf("NoLockHint=false 应告警")
	}
	if capCount(chain.Validate(nolockStmt, withoutCap(mssql.Config, tokenizer.FeatureBracketQuote)), "bracket") != 1 {
		t.Errorf("BracketQuote=false 应告警")
	}

	// ---------- MySQL: 索引提示 + 反引号引用 ----------
	my := new(mysql.MysqlParser)
	myStmt, err := my.Parse("SELECT * FROM `t` `a` USE INDEX (idx1)")
	if err != nil {
		t.Fatalf("mysql hint parse err: %v", err)
	}
	mySel := myStmt.(*sqlstmt.SelectStmt)
	if len(mySel.From) != 1 || !mySel.From[0].IndexHint || !mySel.From[0].BacktickQuoted {
		t.Errorf("mysql IndexHint/Backtick 标志缺失: %+v", mySel.From)
	}
	if capCount(chain.Validate(myStmt, mysql.Config), "index") != 0 || capCount(chain.Validate(myStmt, mysql.Config), "backtick") != 0 {
		t.Errorf("mysql 声明索引提示/反引号不应告警")
	}
	if capCount(chain.Validate(myStmt, withoutCap(mysql.Config, tokenizer.FeatureIndexHints)), "index") != 1 {
		t.Errorf("IndexHints=false 应告警")
	}
	if capCount(chain.Validate(myStmt, withoutCap(mysql.Config, tokenizer.FeatureBacktickQuote)), "backtick") != 1 {
		t.Errorf("BacktickQuote=false 应告警")
	}
	// ColumnRef 反引号引用
	myCol, err := my.Parse("SELECT `id` FROM t")
	if err != nil {
		t.Fatalf("mysql quoted col parse err: %v", err)
	}
	if capCount(chain.Validate(myCol, withoutCap(mysql.Config, tokenizer.FeatureBacktickQuote)), "backtick") != 1 {
		t.Errorf("ColumnRef 反引号应告警")
	}

	// ---------- ClickHouse: FINAL/PREWHERE/ARRAY JOIN/SETTINGS/GLOBAL JOIN/SAMPLE ----------
	ch := new(clickhouse.ClickhouseParser)
	chStmt, err := ch.Parse("SELECT * FROM t FINAL PREWHERE a > 0 WHERE b = 1 ARRAY JOIN arr AS x SETTINGS max_threads=4 LIMIT 10")
	if err != nil {
		t.Fatalf("clickhouse parse err: %v", err)
	}
	chSel := chStmt.(*sqlstmt.SelectStmt)
	if len(chSel.From) != 1 || !chSel.From[0].Final {
		t.Errorf("FINAL 标志缺失: %+v", chSel.From)
	}
	if chSel.Prewhere == nil || strings.TrimSpace(chSel.Prewhere.Text) != "a > 0" {
		t.Errorf("Prewhere 字段异常: %+v", chSel.Prewhere)
	}
	if chSel.Where == nil || !strings.Contains(chSel.Where.Text, "a > 0") || !strings.Contains(chSel.Where.Text, "b = 1") {
		t.Errorf("Where 合并文本异常: %+v", chSel.Where)
	}
	if !chSel.ArrayJoin {
		t.Errorf("ArrayJoin 标志缺失")
	}
	if !strings.Contains(chSel.Settings, "SETTINGS") {
		t.Errorf("Settings 字段异常: %q", chSel.Settings)
	}
	if chSel.Limit == nil || chSel.Limit.Count != 10 {
		t.Errorf("Limit 丢失: %+v", chSel.Limit)
	}
	if capCount(chain.Validate(chStmt, clickhouse.Config), "final") != 0 ||
		capCount(chain.Validate(chStmt, clickhouse.Config), "prewhere") != 0 ||
		capCount(chain.Validate(chStmt, clickhouse.Config), "settings") != 0 ||
		capCount(chain.Validate(chStmt, clickhouse.Config), "array join") != 0 {
		t.Errorf("clickhouse 声明能力不应告警")
	}
	chNoFinal := withoutCap(clickhouse.Config, tokenizer.FeatureFinalClause)
	chNoPre := withoutCap(clickhouse.Config, tokenizer.FeaturePrewhereClause)
	chNoSet := withoutCap(clickhouse.Config, tokenizer.FeatureSettingsClause)
	chNoAJ := withoutCap(clickhouse.Config, tokenizer.FeatureArrayJoin)
	if capCount(chain.Validate(chStmt, chNoFinal), "final") != 1 ||
		capCount(chain.Validate(chStmt, chNoPre), "prewhere") != 1 ||
		capCount(chain.Validate(chStmt, chNoSet), "settings") != 1 ||
		capCount(chain.Validate(chStmt, chNoAJ), "array join") != 1 {
		t.Errorf("clickhouse 能力位关闭应告警")
	}

	// GLOBAL JOIN / LEFT GLOBAL JOIN
	for _, sql := range []string{
		"SELECT * FROM t1 GLOBAL JOIN t2 ON t1.id = t2.id",
		"SELECT * FROM t1 LEFT GLOBAL JOIN t2 ON t1.id = t2.id",
	} {
		gs, err := ch.Parse(sql)
		if err != nil {
			t.Fatalf("global join parse err: %v", err)
		}
		gSel := gs.(*sqlstmt.SelectStmt)
		if len(gSel.From) != 1 || gSel.From[0].Alias != "" {
			t.Errorf("GLOBAL 污染表别名: %+v", gSel.From)
		}
		if len(gSel.Joins) != 1 || !gSel.Joins[0].Global {
			t.Errorf("GLOBAL JOIN 未建模: %+v", gSel.Joins)
		}
		if capCount(chain.Validate(gs, clickhouse.Config), "global join") != 0 {
			t.Errorf("clickhouse 声明 GLOBAL JOIN 不应告警")
		}
		if capCount(chain.Validate(gs, withoutCap(clickhouse.Config, tokenizer.FeatureGlobalJoin)), "global join") != 1 {
			t.Errorf("GlobalJoin=false 应告警")
		}
	}
	// SAMPLE
	sampleStmt, err := ch.Parse("SELECT * FROM t SAMPLE 0.1")
	if err != nil {
		t.Fatalf("sample parse err: %v", err)
	}
	if s := sampleStmt.(*sqlstmt.SelectStmt); len(s.From) == 0 || !s.From[0].Sample {
		t.Errorf("Sample 标志缺失")
	}
	if capCount(chain.Validate(sampleStmt, withoutCap(clickhouse.Config, tokenizer.FeatureSampleClause)), "sample") != 1 {
		t.Errorf("SampleClause=false 应告警")
	}

	// ---------- Oracle: 层次查询 / PIVOT / 闪回 / MODEL / ROWNUM ----------
	ora := new(oracle.OracleParser)
	horStmt, err := ora.Parse("SELECT id FROM t START WITH pid IS NULL CONNECT BY NOCYCLE PRIOR id = pid")
	if err != nil {
		t.Fatalf("hierarchic parse err: %v", err)
	}
	horSel := horStmt.(*sqlstmt.SelectStmt)
	if horSel.Hierarchic == nil {
		t.Fatalf("Hierarchic 未建模")
	}
	if !horSel.Hierarchic.NoCycle || !strings.Contains(horSel.Hierarchic.StartWith, "pid IS NULL") || !strings.Contains(horSel.Hierarchic.ConnectBy, "PRIOR") {
		t.Errorf("Hierarchic 内容异常: %+v", horSel.Hierarchic)
	}
	if capCount(chain.Validate(horStmt, oracle.Config), "hierarch") != 0 {
		t.Errorf("oracle 声明层次查询不应告警")
	}
	if capCount(chain.Validate(horStmt, withoutCap(oracle.Config, tokenizer.FeatureHierarchicQuery)), "hierarch") != 1 {
		t.Errorf("HierarchicQuery=false 应告警")
	}

	pivotStmt, err := ora.Parse("SELECT * FROM t PIVOT (SUM(x) FOR y IN ('a','b')) p")
	if err != nil {
		t.Fatalf("pivot parse err: %v", err)
	}
	pSel := pivotStmt.(*sqlstmt.SelectStmt)
	if len(pSel.From) != 1 || !pSel.From[0].Pivot || pSel.From[0].Alias != "p" || pSel.From[0].Name != "t" {
		t.Errorf("PIVOT 建模异常: %+v", pSel.From)
	}
	if capCount(chain.Validate(pivotStmt, oracle.Config), "pivot") != 0 {
		t.Errorf("oracle 声明 PIVOT 不应告警")
	}
	if capCount(chain.Validate(pivotStmt, withoutCap(oracle.Config, tokenizer.FeaturePivotClause)), "pivot") != 1 {
		t.Errorf("PivotClause=false 应告警")
	}

	flashStmt, err := ora.Parse("SELECT * FROM t AS OF TIMESTAMP '2024-01-01 00:00:00'")
	if err != nil {
		t.Fatalf("flashback parse err: %v", err)
	}
	if fs := flashStmt.(*sqlstmt.SelectStmt); len(fs.From) != 1 || !fs.From[0].Flashback {
		t.Errorf("Flashback 标志缺失: %+v", flashStmt.(*sqlstmt.SelectStmt).From)
	}
	if capCount(chain.Validate(flashStmt, oracle.Config), "flashback") != 0 {
		t.Errorf("oracle 声明闪回不应告警")
	}
	if capCount(chain.Validate(flashStmt, withoutCap(oracle.Config, tokenizer.FeatureFlashbackQuery)), "flashback") != 1 {
		t.Errorf("FlashbackQuery=false 应告警")
	}

	modelStmt, err := ora.Parse("SELECT * FROM t WHERE x = 1 MODEL DIMENSION BY (id) MEASURES (v)")
	if err != nil {
		t.Fatalf("model parse err: %v", err)
	}
	if ms := modelStmt.(*sqlstmt.SelectStmt); !ms.Model {
		t.Errorf("Model 标志缺失")
	}
	if capCount(chain.Validate(modelStmt, withoutCap(oracle.Config, tokenizer.FeatureModelClause)), "model") != 1 {
		t.Errorf("ModelClause=false 应告警")
	}

	rownumStmt, err := ora.Parse("SELECT id FROM t WHERE ROWNUM <= 10")
	if err != nil {
		t.Fatalf("rownum parse err: %v", err)
	}
	if capCount(chain.Validate(rownumStmt, oracle.Config), "rownum") != 0 {
		t.Errorf("oracle 声明 ROWNUM 不应告警")
	}
	myRownum, err := my.Parse("SELECT id FROM t WHERE ROWNUM <= 10")
	if err != nil {
		t.Fatalf("mysql rownum parse err: %v", err)
	}
	if capCount(chain.Validate(myRownum, mysql.Config), "rownum") != 1 {
		t.Errorf("mysql 未声明 ROWNUM 分页应告警")
	}

	// ---------- PostgreSQL: DISTINCT ON ----------
	pg := new(pgsql.PgsqlParser)
	distStmt, err := pg.Parse("SELECT DISTINCT ON (a, b) a, b, c FROM t ORDER BY a, b")
	if err != nil {
		t.Fatalf("distinct on parse err: %v", err)
	}
	dSel := distStmt.(*sqlstmt.SelectStmt)
	if dSel.DistinctOn != "a, b" {
		t.Errorf("DistinctOn=%q", dSel.DistinctOn)
	}
	if len(dSel.Items) != 3 || strings.TrimSpace(dSel.Items[0].Text) != "a" {
		t.Errorf("DISTINCT ON 后投影项污染: %+v", dSel.Items)
	}
	if capCount(chain.Validate(distStmt, pgsql.Config), "distinct on") != 0 {
		t.Errorf("pgsql 声明 DISTINCT ON 不应告警")
	}
	if capCount(chain.Validate(distStmt, withoutCap(pgsql.Config, tokenizer.FeatureDistinctOn)), "distinct on") != 1 {
		t.Errorf("DistinctOn=false 应告警")
	}

	// ---------- 冲突处理子句：方言无关 Conflict{Feature,Text} + 能力位校验 ----------
	cases := []struct {
		name    string
		parser  sqlparser.SQLParser
		sql     string
		feature string
		cfg     tokenizer.DialectConfig
	}{
		{"insert-ignore", my, "INSERT IGNORE INTO t (a) VALUES (1)", tokenizer.FeatureInsertInsertIgnore, mysql.Config},
		{"replace-into", my, "REPLACE INTO t (a) VALUES (1)", tokenizer.FeatureInsertReplaceInto, mysql.Config},
		{"on-duplicate", my, "INSERT INTO t (a) VALUES (1) ON DUPLICATE KEY UPDATE a = 2", tokenizer.FeatureInsertOnDuplicateKey, mysql.Config},
		{"on-conflict", pg, "INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO NOTHING", tokenizer.FeatureInsertOnConflict, pgsql.Config},
		{"insert-or", new(sqlite.SqliteParser), "INSERT OR REPLACE INTO t (id) VALUES (1)", tokenizer.FeatureInsertOr, sqlite.Config},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, err := tc.parser.Parse(tc.sql)
			if err != nil {
				t.Fatalf("parse err: %v", err)
			}
			is, ok := st.(*sqlstmt.InsertStmt)
			if !ok || is.Conflict == nil || is.Conflict.Feature != tc.feature {
				t.Fatalf("Conflict 描述异常: %+v", is.Conflict)
			}
			if is.Conflict.Text == "" {
				t.Errorf("Conflict.Text 为空")
			}
			if !is.HasConflictClause {
				t.Errorf("HasConflictClause 应为 true")
			}
			if capCount(chain.Validate(st, tc.cfg), tc.feature) != 0 {
				t.Errorf("本方言声明支持不应告警: %+v", chain.Validate(st, tc.cfg))
			}
			bad := withoutCap(tc.cfg, tc.feature)
			if capCount(chain.Validate(st, bad), tc.feature) != 1 {
				t.Errorf("能力位关闭应告警: %+v", chain.Validate(st, bad))
			}
		})
	}
}

// TestCapabilitiesOpenExtensible 开放能力位：新增方言/语法只需自定义 key 并登记到
// DialectConfig.Capabilities，公共校验器无需修改（开闭原则验证）
func TestCapabilitiesOpenExtensible(t *testing.T) {
	const customFeature = "some_new_dialect.custom_conflict_style"
	cfg := tokenizer.DialectConfig{Capabilities: tokenizer.NewCapabilities(customFeature)}
	if !cfg.Supports(customFeature) || cfg.Supports("not.declared") {
		t.Fatalf("Capabilities/Supports 行为异常")
	}

	stmt := &sqlstmt.InsertStmt{
		HasConflictClause: true,
		Conflict:          &sqlstmt.ConflictClause{Feature: customFeature, Text: "CUSTOM CONFLICT"},
	}
	chain := sqlparser.NewValidatorChain()
	count := 0
	for _, w := range chain.Validate(stmt, cfg) {
		if w.Kind == sqlparser.WarningDialectCapability && strings.Contains(w.Message, customFeature) {
			count++
		}
	}
	if count != 0 {
		t.Errorf("已声明自定义能力位不应告警")
	}
	cfg2 := withoutCap(cfg, customFeature)
	foundWarn := false
	for _, w := range chain.Validate(stmt, cfg2) {
		if w.Kind == sqlparser.WarningDialectCapability && strings.Contains(w.Message, customFeature) {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Errorf("未声明自定义能力位应告警")
	}
}

// TestStraightJoinCapability STRAIGHT_JOIN 能力位消费
func TestStraightJoinCapability(t *testing.T) {
	my := new(mysql.MysqlParser)
	chain := sqlparser.NewValidatorChain()
	stmt, err := my.Parse("SELECT * FROM t1 STRAIGHT_JOIN t2 ON t1.id = t2.id")
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	countCap := func(ws []sqlparser.ParseWarning, sub string) int {
		n := 0
		for _, w := range ws {
			if w.Kind == sqlparser.WarningDialectCapability && strings.Contains(strings.ToLower(w.Message), sub) {
				n++
			}
		}
		return n
	}
	if countCap(chain.Validate(stmt, mysql.Config), "straight_join") != 0 {
		t.Errorf("mysql 声明 STRAIGHT_JOIN 不应告警")
	}
	cfg := withoutCap(mysql.Config, tokenizer.FeatureStraightJoin)
	if countCap(chain.Validate(stmt, cfg), "straight_join") != 1 {
		t.Errorf("StraightJoin=false 应告警: %+v", chain.Validate(stmt, cfg))
	}
}

// TestCapabilityValidatorExpanded 方言能力校验器多能力位消费与去重
func TestCapabilityValidatorExpanded(t *testing.T) {
	chain := sqlparser.NewValidatorChain()
	hasCap := func(ws []sqlparser.ParseWarning, msgSub string) int {
		n := 0
		for _, w := range ws {
			if w.Kind == sqlparser.WarningDialectCapability && strings.Contains(strings.ToLower(w.Message), msgSub) {
				n++
			}
		}
		return n
	}
	pg := new(pgsql.PgsqlParser)
	ms := new(mssql.MssqlParser)
	ora := new(oracle.OracleParser)
	my := new(mysql.MysqlParser)

	// JSON 运算符
	stmt, err := pg.Parse("SELECT * FROM j WHERE payload->>'name' = 'x'")
	if err != nil {
		t.Fatalf("json parse err: %v", err)
	}
	if hasCap(chain.Validate(stmt, pgsql.Config), "json") != 0 {
		t.Errorf("pgsql 声明 JSON 支持不应告警: %+v", chain.Validate(stmt, pgsql.Config))
	}
	cfg := withoutCap(pgsql.Config, tokenizer.FeatureJSONOperators)
	if hasCap(chain.Validate(stmt, cfg), "json") != 1 {
		t.Errorf("JSONOperators=false 应告警一次: %+v", chain.Validate(stmt, cfg))
	}

	// 数组谓词
	stmt, err = pg.Parse("SELECT * FROM t WHERE x = ANY(ARRAY[1, 2])")
	if err != nil {
		t.Fatalf("array parse err: %v", err)
	}
	if hasCap(chain.Validate(stmt, pgsql.Config), "array") != 0 {
		t.Errorf("pgsql 声明数组支持不应告警")
	}
	if hasCap(chain.Validate(stmt, oracle.Config), "array") != 1 {
		t.Errorf("oracle 未声明数组支持应告警: %+v", chain.Validate(stmt, oracle.Config))
	}

	// TOP
	stmt, err = ms.Parse("SELECT TOP 5 a FROM t")
	if err != nil {
		t.Fatalf("top parse err: %v", err)
	}
	if hasCap(chain.Validate(stmt, mssql.Config), "top") != 0 {
		t.Errorf("mssql 声明 TOP 支持不应告警")
	}
	cfg = withoutCap(mssql.Config, tokenizer.FeatureTopClause)
	if hasCap(chain.Validate(stmt, cfg), "top") != 1 {
		t.Errorf("TopClause=false 应告警: %+v", chain.Validate(stmt, cfg))
	}

	// FETCH
	stmt, err = ora.Parse("SELECT * FROM t OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY")
	if err != nil {
		t.Fatalf("fetch parse err: %v", err)
	}
	if hasCap(chain.Validate(stmt, oracle.Config), "fetch") != 0 {
		t.Errorf("oracle 声明 FETCH 支持不应告警")
	}
	cfg = withoutCap(oracle.Config, tokenizer.FeatureFetchFirst)
	if hasCap(chain.Validate(stmt, cfg), "fetch") != 1 {
		t.Errorf("FetchFirst=false 应告警: %+v", chain.Validate(stmt, cfg))
	}

	// LATERAL
	stmt, err = pg.Parse("SELECT * FROM t1 JOIN LATERAL (SELECT * FROM t2) s ON true")
	if err != nil {
		t.Fatalf("lateral parse err: %v", err)
	}
	sel := stmt.(*sqlstmt.SelectStmt)
	if len(sel.Joins) != 1 || !sel.Joins[0].Table.Lateral {
		t.Errorf("LATERAL 标志未回填: %+v", sel.Joins)
	}
	if hasCap(chain.Validate(stmt, pgsql.Config), "lateral") != 0 {
		t.Errorf("pgsql 声明 LATERAL 不应告警")
	}
	cfg = withoutCap(pgsql.Config, tokenizer.FeatureLateralJoin)
	if hasCap(chain.Validate(stmt, cfg), "lateral") != 1 {
		t.Errorf("LateralJoin=false 应告警: %+v", chain.Validate(stmt, cfg))
	}

	// CROSS APPLY
	stmt, err = ms.Parse("SELECT * FROM t1 CROSS APPLY (SELECT TOP 1 * FROM t2 WHERE t2.id = t1.id) x")
	if err != nil {
		t.Fatalf("apply parse err: %v", err)
	}
	if hasCap(chain.Validate(stmt, mssql.Config), "apply") != 0 {
		t.Errorf("mssql 声明 APPLY 不应告警")
	}
	cfg = withoutCap(mssql.Config, tokenizer.FeatureCrossApply)
	if hasCap(chain.Validate(stmt, cfg), "apply") != 1 {
		t.Errorf("CrossApply=false 应告警: %+v", chain.Validate(stmt, cfg))
	}

	// WITH RECURSIVE
	stmt, err = pg.Parse("WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM t WHERE n < 10) SELECT * FROM t")
	if err != nil {
		t.Fatalf("recursive parse err: %v", err)
	}
	if w, ok := stmt.(*sqlstmt.WithStmt); !ok || !w.Recursive {
		t.Errorf("WithStmt.Recursive 未回填: %#v", stmt)
	}
	if hasCap(chain.Validate(stmt, pgsql.Config), "recursive") != 0 {
		t.Errorf("pgsql 声明 RECURSIVE 不应告警")
	}
	cfg = withoutCap(pgsql.Config, tokenizer.FeatureRecursiveCTE)
	if hasCap(chain.Validate(stmt, cfg), "recursive") != 1 {
		t.Errorf("RecursiveCTE=false 应告警: %+v", chain.Validate(stmt, cfg))
	}

	// RETURNING (INSERT/UPDATE/DELETE)
	ins, err := pg.Parse("INSERT INTO t (a) VALUES (1) RETURNING id")
	if err != nil {
		t.Fatalf("insert returning parse err: %v", err)
	}
	if is, ok := ins.(*sqlstmt.InsertStmt); !ok || !is.HasReturning {
		t.Errorf("INSERT HasReturning 未回填")
	}
	upd, err := pg.Parse("UPDATE t SET a = 1 WHERE id = 1 RETURNING a")
	if err != nil {
		t.Fatalf("update returning parse err: %v", err)
	}
	if us, ok := upd.(*sqlstmt.UpdateStmt); !ok || !us.HasReturning {
		t.Errorf("UPDATE HasReturning 未回填")
	}
	del, err := pg.Parse("DELETE FROM t WHERE id = 1 RETURNING id")
	if err != nil {
		t.Fatalf("delete returning parse err: %v", err)
	}
	if ds, ok := del.(*sqlstmt.DeleteStmt); !ok || !ds.HasReturning {
		t.Errorf("DELETE HasReturning 未回填")
	}
	if hasCap(chain.Validate(ins, pgsql.Config), "returning") != 0 {
		t.Errorf("pgsql 声明 RETURNING 不应告警")
	}
	cfg = withoutCap(pgsql.Config, tokenizer.FeatureReturning)
	if hasCap(chain.Validate(ins, cfg), "returning") != 1 {
		t.Errorf("Returning=false 应告警(insert): %+v", chain.Validate(ins, cfg))
	}
	if hasCap(chain.Validate(upd, cfg), "returning") != 1 || hasCap(chain.Validate(del, cfg), "returning") != 1 {
		t.Errorf("Returning=false 应告警(update/delete)")
	}
	// MySQL 不支持 RETURNING：用真实 mysql 配置校验
	myIns, err := my.Parse("INSERT INTO t (a) VALUES (1) RETURNING id")
	if err != nil {
		t.Fatalf("mysql insert returning parse err: %v", err)
	}
	if hasCap(chain.Validate(myIns, mysql.Config), "returning") != 1 {
		t.Errorf("mysql 不支持 RETURNING 应告警: %+v", chain.Validate(myIns, mysql.Config))
	}

	// 去重：同一能力位多个节点只告警一次
	stmt, err = pg.Parse("SELECT id FROM t HAVING ROW_NUMBER() OVER () > 1 AND COUNT(*) OVER () > 2")
	if err != nil {
		t.Fatalf("dup parse err: %v", err)
	}
	cfg = withoutCap(pgsql.Config, tokenizer.FeatureWindowFunctions)
	if n := hasCap(chain.Validate(stmt, cfg), "window"); n != 1 {
		t.Errorf("窗口能力告警应去重为 1 条，得到 %d", n)
	}
}
