package sqlparser_test

import (
	"errors"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// TestParenthesizedUnionTailPreservationAllDialects 括号集合操作的分支尾部保真：
// 左操作数自带 ORDER BY/LIMIT（及右括号分支）必须留在所属分支内，不能错误上提为全局尾部
func TestParenthesizedUnionTailPreservationAllDialects(t *testing.T) {
	cases := []struct {
		name  string
		sql   string
		check func(t *testing.T, d matrixDialect, sel *sqlstmt.SelectStmt)
	}{
		{
			name: "left-only-tail",
			sql:  "(SELECT a FROM t ORDER BY a LIMIT 1) UNION ALL SELECT b FROM u",
			check: func(t *testing.T, d matrixDialect, sel *sqlstmt.SelectStmt) {
				if len(sel.LeftOrderBy) != 1 || sel.LeftOrderBy[0].Text != "a" {
					t.Errorf("[%s] 左分支 ORDER BY 丢失: %+v", d.name, sel.LeftOrderBy)
				}
				if sel.LeftLimit == nil || normalizeSQL(sel.LeftLimit.Text) != "LIMIT 1" {
					t.Errorf("[%s] 左分支 LIMIT 丢失: %+v", d.name, sel.LeftLimit)
				}
				if len(sel.OrderBy) != 0 || sel.Limit != nil {
					t.Errorf("[%s] 左分支尾部不应上提为全局: order=%+v limit=%+v", d.name, sel.OrderBy, sel.Limit)
				}
			},
		},
		{
			name: "left-and-global-tail",
			sql:  "(SELECT a FROM t ORDER BY a LIMIT 1) UNION ALL SELECT b FROM u ORDER BY b LIMIT 2",
			check: func(t *testing.T, d matrixDialect, sel *sqlstmt.SelectStmt) {
				if len(sel.LeftOrderBy) != 1 || sel.LeftOrderBy[0].Text != "a" || sel.LeftLimit == nil {
					t.Errorf("[%s] 左分支尾部丢失: order=%+v limit=%+v", d.name, sel.LeftOrderBy, sel.LeftLimit)
				}
				if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "b" {
					t.Errorf("[%s] 全局 ORDER BY 错误: %+v", d.name, sel.OrderBy)
				}
				if sel.Limit == nil || normalizeSQL(sel.Limit.Text) != "LIMIT 2" {
					t.Errorf("[%s] 全局 LIMIT 错误: %+v", d.name, sel.Limit)
				}
			},
		},
		{
			name: "both-branches-grouped",
			sql:  "(SELECT a FROM t LIMIT 1) UNION (SELECT b FROM u LIMIT 2)",
			check: func(t *testing.T, d matrixDialect, sel *sqlstmt.SelectStmt) {
				if sel.LeftLimit == nil || normalizeSQL(sel.LeftLimit.Text) != "LIMIT 1" {
					t.Errorf("[%s] 左分支 LIMIT 错误: %+v", d.name, sel.LeftLimit)
				}
				if sel.Limit != nil {
					t.Errorf("[%s] 右分支 LIMIT 不应上提为全局: %+v", d.name, sel.Limit)
				}
				if len(sel.Unions) != 1 || sel.Unions[0].Select == nil ||
					sel.Unions[0].Select.Limit == nil || normalizeSQL(sel.Unions[0].Select.Limit.Text) != "LIMIT 2" {
					t.Errorf("[%s] 右分支 LIMIT 丢失: %+v", d.name, sel.Unions)
				}
			},
		},
		{
			name: "single-parenthesized",
			sql:  "(SELECT a FROM t ORDER BY a LIMIT 1)",
			check: func(t *testing.T, d matrixDialect, sel *sqlstmt.SelectStmt) {
				if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "a" || sel.Limit == nil {
					t.Errorf("[%s] 单括号查询尾部应保留在全局字段: order=%+v limit=%+v", d.name, sel.OrderBy, sel.Limit)
				}
				if len(sel.LeftOrderBy) != 0 || sel.LeftLimit != nil {
					t.Errorf("[%s] 无集合操作不应回填 Left*: %+v %+v", d.name, sel.LeftOrderBy, sel.LeftLimit)
				}
			},
		},
	}
	for _, d := range matrixDialects() {
		for _, tc := range cases {
			t.Run(d.name+"/"+tc.name, func(t *testing.T) {
				st := mustParseMatrix(t, d, tc.sql)
				sel, ok := st.(*sqlstmt.SelectStmt)
				if !ok {
					t.Fatalf("[%s] 期望 SelectStmt: %T", d.name, st)
				}
				tc.check(t, d, sel)
				gen := sqlparser.NewSQLGenerator(d.cfg).GenerateStmt(sel)
				if normalizeSQL(gen) != normalizeSQL(tc.sql) {
					t.Errorf("[%s] 生成语义不一致:\n got=%q\nwant=%q", d.name, gen, tc.sql)
				}
				// 生成结果必须可被原方言重新解析且结构一致
				reparsed, err := d.parser.Parse(gen)
				if err != nil {
					t.Fatalf("[%s] 生成结果不可解析: %v (%q)", d.name, err, gen)
				}
				sel2, ok := reparsed.(*sqlstmt.SelectStmt)
				if !ok {
					t.Fatalf("[%s] 重解析非 SelectStmt: %T", d.name, reparsed)
				}
				tc.check(t, d, sel2)
			})
		}
	}
}

// TestWindowClauseConsumptionAllDialects WINDOW 子句必须被完整消费且不污染后续 ORDER BY
func TestWindowClauseConsumptionAllDialects(t *testing.T) {
	sql := "SELECT id FROM t WHERE id > 0 WINDOW w AS (PARTITION BY id ORDER BY id), w2 AS (ORDER BY id) ORDER BY id"
	for _, d := range matrixDialects() {
		st := mustParseMatrix(t, d, sql)
		sel, ok := st.(*sqlstmt.SelectStmt)
		if !ok {
			t.Fatalf("[%s] 期望 SelectStmt: %T", d.name, st)
		}
		if sel.Where == nil || normalizeSQL(sel.Where.Text) != "id > 0" {
			t.Errorf("[%s] WHERE 解析错误: %+v", d.name, sel.Where)
		}
		if len(sel.OrderBy) != 1 || sel.OrderBy[0].Text != "id" {
			t.Errorf("[%s] WINDOW 后 ORDER BY 解析错误: %+v", d.name, sel.OrderBy)
		}
		if !strings.Contains(sel.WindowText, "WINDOW w AS") || !strings.Contains(sel.WindowText, "w2 AS") {
			t.Errorf("[%s] WindowText 未保留命名窗口定义: %q", d.name, sel.WindowText)
		}
		gen := sqlparser.NewSQLGenerator(d.cfg).GenerateStmt(sel)
		if normalizeSQL(gen) != normalizeSQL(sql) {
			t.Errorf("[%s] WINDOW 生成失真:\n got=%q\nwant=%q", d.name, gen, sql)
		}
		if rs, err := d.parser.Parse(gen); err != nil {
			t.Errorf("[%s] WINDOW 生成结果不可解析: %v", d.name, err)
		} else if rsel, ok := rs.(*sqlstmt.SelectStmt); !ok || !strings.Contains(rsel.WindowText, "WINDOW w AS") {
			t.Errorf("[%s] WINDOW 重解析丢失: %#v", d.name, rs)
		}

		// 无 WHERE 形态：WINDOW 不能被 FROM 误吃成表别名
		st2 := mustParseMatrix(t, d, "SELECT id FROM t WINDOW w AS (ORDER BY id) ORDER BY id")
		sel2 := st2.(*sqlstmt.SelectStmt)
		if len(sel2.From) != 1 || sel2.From[0].Name != "t" || sel2.From[0].Alias != "" {
			t.Errorf("[%s] WINDOW 前 FROM 解析错误: %+v", d.name, sel2.From)
		}
		if len(sel2.OrderBy) != 1 || sel2.OrderBy[0].Text != "id" {
			t.Errorf("[%s] 无 WHERE WINDOW 后 ORDER BY 解析错误: %+v", d.name, sel2.OrderBy)
		}

		// 同名裸标识符隔离：window 作列名时不得被误当 WINDOW 子句头
		st3 := mustParseMatrix(t, d, "SELECT window FROM t WHERE window = 1")
		sel3 := st3.(*sqlstmt.SelectStmt)
		if len(sel3.Items) != 1 || sel3.Items[0].ColumnName != "window" || sel3.Items[0].Alias != "" {
			t.Errorf("[%s] window 列解析错误: %+v", d.name, sel3.Items)
		}
		if sel3.Where == nil || normalizeSQL(sel3.Where.Text) != "window = 1" {
			t.Errorf("[%s] WHERE window 解析错误: %+v", d.name, sel3.Where)
		}
	}
}

// TestLockClausePreservationAllDialects 行锁子句必须完整保留并可由生成器回放
func TestLockClausePreservationAllDialects(t *testing.T) {
	cases := []struct {
		sql      string
		wantLock string
	}{
		{"SELECT id FROM t WHERE id = 1 FOR UPDATE", "FOR UPDATE"},
		{"SELECT id FROM t WHERE id = 1 FOR UPDATE OF t NOWAIT", "FOR UPDATE OF t NOWAIT"},
		{"SELECT id FROM t WHERE id = 1 FOR NO KEY UPDATE SKIP LOCKED", "FOR NO KEY UPDATE SKIP LOCKED"},
		{"SELECT id FROM t WHERE id = 1 FOR SHARE SKIP LOCKED", "FOR SHARE SKIP LOCKED"},
		{"SELECT id FROM t WHERE id = 1 LOCK IN SHARE MODE", "LOCK IN SHARE MODE"},
		{"SELECT id FROM t ORDER BY id LIMIT 5 FOR UPDATE", "FOR UPDATE"},
	}
	for _, d := range matrixDialects() {
		for _, tc := range cases {
			st := mustParseMatrix(t, d, tc.sql)
			sel, ok := st.(*sqlstmt.SelectStmt)
			if !ok {
				t.Fatalf("[%s] 期望 SelectStmt: %T", d.name, st)
			}
			if normalizeSQL(sel.LockText) != tc.wantLock {
				t.Errorf("[%s] LockText=%q 期望 %q (%s)", d.name, sel.LockText, tc.wantLock, tc.sql)
			}
			gen := sqlparser.NewSQLGenerator(d.cfg).GenerateStmt(sel)
			if normalizeSQL(gen) != normalizeSQL(tc.sql) {
				t.Errorf("[%s] 锁子句生成失真:\n got=%q\nwant=%q", d.name, gen, tc.sql)
			}
			rs, err := d.parser.Parse(gen)
			if err != nil {
				t.Errorf("[%s] 锁子句生成结果不可解析: %v", d.name, err)
				continue
			}
			if rsel, ok := rs.(*sqlstmt.SelectStmt); !ok || normalizeSQL(rsel.LockText) != tc.wantLock {
				t.Errorf("[%s] 锁子句重解析丢失: %#v", d.name, rs)
			}
		}

		// 同名标识符隔离：lock 作列名且跟 IN 列表时不得被误当 LOCK IN SHARE MODE
		st := mustParseMatrix(t, d, "SELECT id FROM t WHERE lock IN (1, 2)")
		sel, ok := st.(*sqlstmt.SelectStmt)
		if !ok {
			t.Fatalf("[%s] 期望 SelectStmt: %T", d.name, st)
		}
		if sel.LockText != "" {
			t.Errorf("[%s] 列名 lock IN 列表误判为锁子句: %q", d.name, sel.LockText)
		}
		if sel.Where == nil || normalizeSQL(sel.Where.Text) != "lock IN (1, 2)" {
			t.Errorf("[%s] WHERE lock IN 解析错误: %+v", d.name, sel.Where)
		}
	}
}

// TestExprGenerationAndNodeString 表达式生成/规范化：
// 嵌套 CAST/EXTRACT 必须生成合法函数语法，字面量大小写保持原样，窗口排序保留 NULLS 修饰
func TestExprGenerationAndNodeString(t *testing.T) {
	d := matrixDialectMap()["pgsql"]
	st := mustParseMatrix(t, d, "SELECT CAST(a AS INT) + 1 AS v, EXTRACT(YEAR FROM d) AS y, "+
		"ROW_NUMBER() OVER (ORDER BY id DESC NULLS FIRST) AS rn FROM t WHERE label = 'AbC' AND amount > 10")
	sel := st.(*sqlstmt.SelectStmt)

	bin, ok := sel.Items[0].Expr.Root.(*sqlstmt.BinaryExpr)
	if !ok {
		t.Fatalf("第 1 项应为 BinaryExpr: %T", sel.Items[0].Expr.Root)
	}
	cast, ok := bin.Left.(*sqlstmt.CastExpr)
	if !ok {
		t.Fatalf("CAST 节点类型错误: %T", bin.Left)
	}
	if got := sqlparser.GenerateFromExpr(cast); got != "CAST(a AS INT)" {
		t.Errorf("CAST 生成错误: %q", got)
	}
	if got := cast.String(); got != "CAST(a AS INT)" {
		t.Errorf("CAST String 错误: %q", got)
	}

	extract, ok := sel.Items[1].Expr.Root.(*sqlstmt.ExtractExpr)
	if !ok {
		t.Fatalf("第 2 项应为 ExtractExpr: %T", sel.Items[1].Expr.Root)
	}
	if got := sqlparser.GenerateFromExpr(extract); got != "EXTRACT(YEAR FROM d)" {
		t.Errorf("EXTRACT 生成错误: %q", got)
	}
	if got := extract.String(); got != "EXTRACT(YEAR FROM d)" {
		t.Errorf("EXTRACT String 错误: %q", got)
	}

	win, ok := sel.Items[2].Expr.Root.(*sqlstmt.WindowExpr)
	if !ok {
		t.Fatalf("第 3 项应为 WindowExpr: %T", sel.Items[2].Expr.Root)
	}
	for _, out := range []string{sqlparser.GenerateFromExpr(win), win.String()} {
		if !strings.Contains(out, "ORDER BY id DESC NULLS FIRST") {
			t.Errorf("窗口 ORDER BY NULLS 丢失: %q", out)
		}
	}

	// 二元表达式生成优先回放原文：字符串字面量大小写不被规范化改写
	cond := sqlparser.GenerateFromExpr(sel.Where.Root)
	if !strings.Contains(cond, "'AbC'") || !strings.Contains(cond, "amount > 10") {
		t.Errorf("WHERE 表达式生成失真: %q", cond)
	}

	// 手工构造节点（无 Raw 原文）走 String 路径也应产出合法语法
	manual := &sqlstmt.CastExpr{FuncName: "CAST", Expr: &sqlstmt.ColumnRef{Parts: []string{"x"}}, TypeName: "VARCHAR(10)"}
	if got := sqlparser.GenerateFromExpr(manual); got != "CAST(x AS VARCHAR(10))" {
		t.Errorf("手工 CAST 生成错误: %q", got)
	}
	// 生成器空值安全
	g := sqlparser.NewSQLGenerator(tokenizer.StdConfig)
	if g.GenerateStmt(nil) != "" || g.GenerateExpr(nil) != "" {
		t.Errorf("生成器对 nil 应返回空串")
	}
}

// TestColumnRefNameQuoting ColumnRef.Name 覆盖三类引用符与双写转义
func TestColumnRefNameQuoting(t *testing.T) {
	cases := []struct {
		parts []string
		want  string
	}{
		{[]string{"plain"}, "plain"},
		{[]string{"u", "col"}, "col"},
		{[]string{"`col`"}, "col"},
		{[]string{"`a``b`"}, "a`b"},
		{[]string{`"col"`}, "col"},
		{[]string{`"a""b"`}, `a"b`},
		{[]string{"[col]"}, "col"},
		{[]string{"[a]]b]"}, "a]b"},
		{[]string{"t", "[phone]"}, "phone"},
		{[]string{"[a"}, "[a"},
		{nil, ""},
	}
	for _, tc := range cases {
		if got := (&sqlstmt.ColumnRef{Parts: tc.parts}).Name(); got != tc.want {
			t.Errorf("Name(%v)=%q 期望 %q", tc.parts, got, tc.want)
		}
	}

	// 方言解析路径：mssql 方括号列名可正确还原
	st := mustParseMatrix(t, matrixDialectMap()["mssql"], "SELECT [phone], u.[user name] FROM [users] u WHERE [id] > 0")
	sel := st.(*sqlstmt.SelectStmt)
	if sel.Items[0].Expr == nil {
		t.Fatalf("mssql 第 1 项无结构化表达式")
	}
	col, ok := sel.Items[0].Expr.Root.(*sqlstmt.ColumnRef)
	if !ok || col.Name() != "phone" {
		t.Errorf("mssql 方括号列名错误: %#v", sel.Items[0].Expr.Root)
	}
	col2, ok := sel.Items[1].Expr.Root.(*sqlstmt.ColumnRef)
	if !ok || col2.Name() != "user name" {
		t.Errorf("mssql 带空格方括号列名错误: %#v", sel.Items[1].Expr.Root)
	}
}

// TestPublicHelperContracts 对外公共辅助 API 契约：事务控制判定、关键字分类、诊断结构
func TestPublicHelperContracts(t *testing.T) {
	splitter := sqlparser.NewSplitter(mysql.Config)

	for _, sql := range []string{
		"BEGIN",
		"-- c\nCOMMIT;",
		"COMMIT WORK",
		"ROLLBACK WORK",
		"START TRANSACTION READ WRITE",
		"SET autocommit = 1",
		"SET @@session.autocommit=1",
	} {
		if !sqlparser.IsTxnControlStmt(splitter, sql) {
			t.Errorf("IsTxnControlStmt(%q) 应为 true", sql)
		}
	}
	for _, sql := range []string{
		"BEGIN SELECT 1; END",
		"SET @x = 'AUTOCOMMIT'",
		"SELECT 1",
		"",
	} {
		if sqlparser.IsTxnControlStmt(splitter, sql) {
			t.Errorf("IsTxnControlStmt(%q) 应为 false", sql)
		}
	}

	for _, sql := range []string{
		"LOCK TABLES t READ",
		"UNLOCK TABLES",
		"ANALYZE TABLE t",
		"OPTIMIZE TABLE t",
		"REPAIR TABLE t",
		"-- c\nLOCK TABLES t WRITE",
	} {
		if !sqlparser.IsImplicitCommitStmt(splitter, sql) {
			t.Errorf("IsImplicitCommitStmt(%q) 应为 true", sql)
		}
	}
	for _, sql := range []string{"SELECT lock FROM t", "INSERT INTO t (a) VALUES (1)"} {
		if sqlparser.IsImplicitCommitStmt(splitter, sql) {
			t.Errorf("IsImplicitCommitStmt(%q) 应为 false", sql)
		}
	}

	if got := sqlparser.NormalizeStmtText(splitter, "-- head\nBEGIN;"); got != "BEGIN" {
		t.Errorf("NormalizeStmtText 注释/分号处理错误: %q", got)
	}
	if got := sqlparser.NormalizeStmtText(splitter, "insert into t values ('AbC')"); got != "INSERT INTO T VALUES ('ABC')" {
		t.Errorf("NormalizeStmtText 形态变化: %q", got)
	}

	if got := sqlparser.StatementTypeByKeyword(nil, "SELECT 1"); got != "" {
		t.Errorf("nil splitter 应返回空串: %q", got)
	}
	kwCases := map[string]sqlstmt.StmtType{
		"  -- c\n SELECT 1":                    sqlstmt.StmtTypeSelect,
		"WITH c AS (SELECT 1) SELECT * FROM c": sqlstmt.StmtTypeSelect,
		"INSERT INTO t (a) VALUES (1)":         sqlstmt.StmtTypeInsert,
		"UPDATE t SET a = 1":                   sqlstmt.StmtTypeUpdate,
		"DELETE FROM t":                        sqlstmt.StmtTypeDelete,
		"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE": sqlstmt.StmtTypeMerge,
		"CREATE TABLE t (a INT)": sqlstmt.StmtTypeDDL,
		"VACUUM":                 sqlstmt.StmtTypeOtherRead,
	}
	for sql, want := range kwCases {
		if got := sqlparser.StatementTypeByKeyword(splitter, sql); got != want {
			t.Errorf("StatementTypeByKeyword(%q)=%q 期望 %q", sql, got, want)
		}
	}

	if w := (sqlparser.ParseWarning{Line: 2, Column: 3, Message: "m"}); w.String() != "[2:3] m" {
		t.Errorf("ParseWarning.String 错误: %q", w.String())
	}
	if (&sqlparser.ParseResult{}).HasErrors() {
		t.Errorf("空 ParseResult 不应有错误")
	}
	if !(&sqlparser.ParseResult{Err: errors.New("x")}).HasErrors() {
		t.Errorf("Err 非空应 HasErrors")
	}
	if !(&sqlparser.ParseResult{Warnings: []sqlparser.ParseWarning{{Severity: sqlparser.SeverityError}}}).HasErrors() {
		t.Errorf("SeverityError 警告应 HasErrors")
	}

	if len(sqlparser.PolicyStatementTypes()) == 0 || len(sqlparser.SharedStatementNames()) == 0 {
		t.Errorf("语句注册表公开视图不应为空")
	}

	// 带修饰符的存储过程定义仍应按 DDL 分类（不被多语句保护降级为 other-write）
	mysqlParser := new(mysql.MysqlParser)
	procSQL := "CREATE DEFINER=`root`@`localhost` PROCEDURE p() BEGIN SELECT 1; SELECT 2; END"
	procStmt, procErr := mysqlParser.Parse(procSQL)
	if procErr != nil {
		t.Fatalf("存储过程解析失败: %v", procErr)
	}
	if got := sqlparser.Classify(mysqlParser, splitter, procSQL, procStmt, procErr); got != sqlstmt.StmtTypeDDL {
		t.Errorf("DEFINER 存储过程分类=%q 期望 ddl", got)
	}

	// 降级窗口函数节点（RawExprWindow）仍需受窗口能力位管辖
	rawWin := &sqlstmt.SelectStmt{Where: &sqlstmt.Expr{Root: &sqlstmt.RawExpr{Kind: sqlstmt.RawExprWindow}}}
	if ws := capWarnings(sqlparser.NewValidatorChain().Validate(rawWin, withoutCap(matrixDialectMap()["pgsql"].cfg, tokenizer.FeatureWindowFunctions))); len(ws) != 1 {
		t.Errorf("RawExprWindow 移除能力位后应产生 1 条告警: %+v", ws)
	}

	// CollectColumns：仅收集列引用，不含字面量
	st := mustParseMatrix(t, matrixDialectMap()["pgsql"], "SELECT 1 FROM t WHERE a + b > 10 AND c = 'd'")
	sel := st.(*sqlstmt.SelectStmt)
	cols := strings.Join(sqlparser.CollectColumns(sel.Where.Root), ",")
	if cols != "a,b,c" {
		t.Errorf("CollectColumns=%q 期望 a,b,c", cols)
	}
}

// TestWalkExprAllNodeKindsAndString WalkExpr 应遍历全部结构化表达式节点类型，CollectColumns 穿透复合节点
func TestWalkExprAllNodeKindsAndString(t *testing.T) {
	d := matrixDialectMap()["pgsql"]
	sql := "SELECT CASE WHEN a > 1 THEN b ELSE c END, CAST(d AS INT), EXTRACT(YEAR FROM e), " +
		"SUM(f) OVER (PARTITION BY g ORDER BY h DESC NULLS LAST), INTERVAL '1' DAY, LOWER(name), (SELECT 1) AS s, ARRAY[1, 2] " +
		"FROM t WHERE x IN (1, 2) AND y BETWEEN 1 AND 2 AND z LIKE 'p%' ESCAPE '!' AND w IS NOT NULL " +
		"AND NOT q AND (r + 1) > 2 AND id > 0 AND EXISTS (SELECT 1 FROM u WHERE u.id = t.id)"
	st := mustParseMatrix(t, d, sql)
	sel := st.(*sqlstmt.SelectStmt)
	seen := map[string]bool{}
	visit := func(node sqlstmt.ExprNode) {
		sqlparser.WalkExpr(node, func(n sqlstmt.ExprNode) bool {
			switch n.(type) {
			case *sqlstmt.BinaryExpr:
				seen["binary"] = true
			case *sqlstmt.UnaryExpr:
				seen["unary"] = true
			case *sqlstmt.ParenExpr:
				seen["paren"] = true
			case *sqlstmt.FuncCall:
				seen["func"] = true
			case *sqlstmt.CastExpr:
				seen["cast"] = true
			case *sqlstmt.ExtractExpr:
				seen["extract"] = true
			case *sqlstmt.WindowExpr:
				seen["window"] = true
			case *sqlstmt.InExpr:
				seen["in"] = true
			case *sqlstmt.BetweenExpr:
				seen["between"] = true
			case *sqlstmt.LikeExpr:
				seen["like"] = true
			case *sqlstmt.IsNullExpr:
				seen["isnull"] = true
			case *sqlstmt.CaseExpr:
				seen["case"] = true
			case *sqlstmt.IntervalExpr:
				seen["interval"] = true
			case *sqlstmt.SubQueryExpr:
				seen["subquery"] = true
			case *sqlstmt.ExistsExpr:
				seen["exists"] = true
			case *sqlstmt.RawExpr:
				seen["raw"] = true
			case *sqlstmt.Literal:
				seen["literal"] = true
			case *sqlstmt.ColumnRef:
				seen["column"] = true
			}
			return true
		})
	}
	for _, it := range sel.Items {
		if it.Expr != nil {
			visit(it.Expr.Root)
		}
	}
	if sel.Where != nil {
		visit(sel.Where.Root)
	}
	visit(&sqlstmt.RawExpr{NodeBase: sqlstmt.NodeBase{Raw: "raw"}})
	for _, want := range []string{"binary", "unary", "paren", "func", "cast", "extract", "window", "in", "between", "like", "isnull", "case", "interval", "subquery", "exists", "raw", "literal", "column"} {
		if !seen[want] {
			t.Errorf("WalkExpr 未覆盖节点类型 %s (SQL=%q)", want, sql)
		}
	}

	colSet := map[string]bool{}
	for _, c := range sqlparser.CollectColumns(sel.Where.Root) {
		colSet[c] = true
	}
	for _, want := range []string{"x", "y", "z", "w", "q", "r", "id"} {
		if !colSet[want] {
			t.Errorf("CollectColumns 缺少列 %s: %v", want, colSet)
		}
	}

	// 无 AS 隐式别名不得误剥离表达式结构词（CASE END / INTERVAL DAY / a + b）
	for _, tc := range []struct {
		sql   string
		alias string
		root  interface{}
	}{
		{"SELECT a + b FROM t", "", (*sqlstmt.BinaryExpr)(nil)},
		{"SELECT CASE WHEN a > 1 THEN b ELSE c END FROM t", "", (*sqlstmt.CaseExpr)(nil)},
		{"SELECT INTERVAL '1' DAY FROM t", "", (*sqlstmt.IntervalExpr)(nil)},
		{"SELECT a + b total FROM t", "total", (*sqlstmt.BinaryExpr)(nil)},
	} {
		stOpt := mustParseMatrix(t, d, tc.sql)
		selOpt := stOpt.(*sqlstmt.SelectStmt)
		if len(selOpt.Items) != 1 || selOpt.Items[0].Alias != tc.alias {
			t.Errorf("%q 别名错误: got=%q want=%q", tc.sql, selOpt.Items[0].Alias, tc.alias)
		}
		if selOpt.Items[0].Expr == nil || selOpt.Items[0].Expr.Root == nil {
			t.Errorf("%q 表达式 AST 未构建", tc.sql)
		} else if tc.alias == "" {
			// 仅校验无别名场景下 Root 非 nil 且为预期节点类型
			switch tc.root.(type) {
			case *sqlstmt.BinaryExpr:
				if _, ok := selOpt.Items[0].Expr.Root.(*sqlstmt.BinaryExpr); !ok {
					t.Errorf("%q Root=%T 期望 BinaryExpr", tc.sql, selOpt.Items[0].Expr.Root)
				}
			case *sqlstmt.CaseExpr:
				if _, ok := selOpt.Items[0].Expr.Root.(*sqlstmt.CaseExpr); !ok {
					t.Errorf("%q Root=%T 期望 CaseExpr", tc.sql, selOpt.Items[0].Expr.Root)
				}
			case *sqlstmt.IntervalExpr:
				if _, ok := selOpt.Items[0].Expr.Root.(*sqlstmt.IntervalExpr); !ok {
					t.Errorf("%q Root=%T 期望 IntervalExpr", tc.sql, selOpt.Items[0].Expr.Root)
				}
			}
		}
	}

	// 手工构造节点 String 规范化
	if got := (&sqlstmt.IntervalExpr{Value: &sqlstmt.Literal{Value: "'1'"}, Unit: "DAY", EndUnit: "MONTH"}).String(); got != "(INTERVAL '1' DAY TO MONTH)" {
		t.Errorf("IntervalExpr.String=%q", got)
	}
	if got := (&sqlstmt.RawExpr{NodeBase: sqlstmt.NodeBase{Raw: "array[1, 2]"}}).String(); got != "ARRAY[1, 2]" {
		t.Errorf("RawExpr.String=%q", got)
	}
	caseStr := (&sqlstmt.CaseExpr{
		Whens:    []sqlstmt.CaseWhen{{When: &sqlstmt.ColumnRef{Parts: []string{"a"}}, Then: &sqlstmt.Literal{Value: "1"}}},
		ElseExpr: &sqlstmt.Literal{Value: "0"},
	}).String()
	if caseStr != "CASE WHEN a THEN 1 ELSE 0 END" {
		t.Errorf("CaseExpr.String=%q", caseStr)
	}
}

// TestExportedNodeAndTokenizerHelpers 导出模型辅助方法与词法流 API 契约
func TestExportedNodeAndTokenizerHelpers(t *testing.T) {
	if got := (sqlstmt.TableRef{Schema: "dbo", Name: "t"}).FullName(); got != "dbo.t" {
		t.Errorf("TableRef.FullName=%q", got)
	}
	if got := (sqlstmt.TableRef{Name: "t"}).FullName(); got != "t" {
		t.Errorf("TableRef.FullName=%q", got)
	}

	kindCases := map[sqlstmt.Kind]sqlstmt.StmtType{
		sqlstmt.KindSelect: sqlstmt.StmtTypeSelect,
		sqlstmt.KindInsert: sqlstmt.StmtTypeInsert,
		sqlstmt.KindUpdate: sqlstmt.StmtTypeUpdate,
		sqlstmt.KindDelete: sqlstmt.StmtTypeDelete,
		sqlstmt.KindMerge:  sqlstmt.StmtTypeMerge,
		sqlstmt.KindDdl:    sqlstmt.StmtTypeDDL,
		sqlstmt.KindShow:   sqlstmt.StmtTypeOtherRead,
		sqlstmt.KindWith:   sqlstmt.StmtTypeOtherWrite,
		sqlstmt.KindOther:  sqlstmt.StmtTypeOtherWrite,
	}
	for kind, want := range kindCases {
		if got := sqlstmt.DefaultClassifyStmt(kind); got != want {
			t.Errorf("DefaultClassifyStmt(%q)=%q 期望 %q", kind, got, want)
		}
	}

	d := matrixDialectMap()["pgsql"]
	plain, err := d.parser.Parse("EXPLAIN SELECT 1")
	if err != nil {
		t.Fatalf("EXPLAIN 解析失败: %v", err)
	}
	ex, ok := plain.(*sqlstmt.ExplainStmt)
	if !ok {
		t.Fatalf("期望 ExplainStmt: %T", plain)
	}
	if ex.IsWrite() || ex.Executes() {
		t.Errorf("普通 EXPLAIN 不应执行/判写: %+v", ex)
	}
	analyze, err := d.parser.Parse("EXPLAIN ANALYZE DELETE FROM t")
	if err != nil {
		t.Fatalf("EXPLAIN ANALYZE DELETE 解析失败: %v", err)
	}
	exW, ok := analyze.(*sqlstmt.ExplainStmt)
	if !ok || !exW.IsWrite() || !exW.Executes() {
		t.Errorf("EXPLAIN ANALYZE DELETE 应为执行写: %#v", analyze)
	}
	if typ, ok := sqlstmt.ClassifyStmt(exW); !ok || typ != sqlstmt.StmtTypeDelete {
		t.Errorf("EXPLAIN ANALYZE DELETE 分类错误: %q %v", typ, ok)
	}
	exRead, err := d.parser.Parse("EXPLAIN ANALYZE SELECT 1")
	if err != nil {
		t.Fatalf("EXPLAIN ANALYZE SELECT 解析失败: %v", err)
	}
	if typ, _ := sqlstmt.ClassifyStmt(exRead); typ != sqlstmt.StmtTypeOtherWrite {
		t.Errorf("EXPLAIN ANALYZE SELECT 应 fail-closed 为 other-write: %q", typ)
	}

	if got := (&tokenizer.UnterminatedError{Line: 3, Kind: "/* */"}).Error(); got != "line 3: unterminated /* */" {
		t.Errorf("UnterminatedError.Error()=%q", got)
	}

	tk := tokenizer.New("SELECT a FROM t", tokenizer.StdConfig)
	if tk.Length() < 2 || tk.Pos() != 0 {
		t.Fatalf("Tokenizer 初始状态异常: len=%d pos=%d", tk.Length(), tk.Pos())
	}
	if first := tk.Peek(); first.Value != "SELECT" {
		t.Errorf("Peek=%q", first.Value)
	}
	if next := tk.Next(); next.Value != "SELECT" || tk.Pos() != 1 {
		t.Errorf("Next=%q pos=%d", next.Value, tk.Pos())
	}
	tk.SetPos(0)
	if cons := tk.Consume(); cons.Value != "SELECT" {
		t.Errorf("Consume=%q", cons.Value)
	}
	if got := tk.TokenAt(0).Value; got != "SELECT" {
		t.Errorf("TokenAt(0)=%q", got)
	}
	if !tk.TokenAt(999).IsEOF() || !tk.TokenAt(-1).IsEOF() {
		t.Errorf("TokenAt 越界应返回 EOF")
	}
}
