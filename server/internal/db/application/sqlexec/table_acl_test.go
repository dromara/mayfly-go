package sqlexec

// 表级权限的判定语义与接线守卫。
//
// 这里的用例盯的是「配了能不能拦住」的两类失效：
//   1. 表名写法差异导致漏判（大小写、schema 前缀、DDL 文本里的引号）；
//   2. 判定点漏接某个入口，或接在「已经决定放行」之后。
//
// 运行：cd server && go test -count=1 -run 'TestTableAcl' ./internal/db/application/sqlexec/

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
)

func TestTableAclSnapshotDeniedBy(t *testing.T) {
	snap := &tableAclSnapshot{rules: map[string][]uint64{
		"t_account": {},  // 空角色集合 = 对所有账号生效
		"t_order":   {7}, // 仅角色 7
		"t_log":     {8, 9},
	}}
	cases := []struct {
		name   string
		roles  []uint64
		tables []string
		want   string
	}{
		{"everyone", nil, []string{"t_account"}, "t_account"},
		{"role hit", []uint64{7}, []string{"t_order"}, "t_order"},
		{"role miss", []uint64{1}, []string{"t_order"}, ""},
		{"no roles at all", nil, []string{"t_order"}, ""},
		{"case insensitive", []uint64{7}, []string{"T_ORDER"}, "T_ORDER"},
		{"schema qualified", []uint64{7}, []string{"public.t_order"}, "public.t_order"},
		{"backticked", []uint64{7}, []string{"`t_order`"}, "`t_order`"},
		{"other table", []uint64{7}, []string{"t_user"}, ""},
		{"one of many", []uint64{1, 9}, []string{"t_user", "t_log"}, "t_log"},
		{"empty table list", []uint64{7}, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := snap.deniedBy(tc.roles, false, tc.tables); got != tc.want {
				t.Fatalf("deniedBy = %q, want %q", got, tc.want)
			}
		})
	}

	// 账号身份未知（角色未解析）时，角色维度规则按命中处理；
	// 空角色集合的那条本来就对所有人生效，同样命中
	if got := snap.deniedBy(nil, true, []string{"t_order"}); got != "t_order" {
		t.Fatalf("unresolved roles must deny role-scoped rules, got %q", got)
	}
	if got := snap.deniedBy(nil, true, []string{"t_user"}); got != "" {
		t.Fatalf("unresolved roles must not deny unlisted tables, got %q", got)
	}

	// 没有规则时一律放行：这是「没配保护」的正常路径，不能变成全域封锁
	empty := &tableAclSnapshot{}
	if got := empty.deniedBy(nil, false, []string{"t_account"}); got != "" {
		t.Fatalf("an empty rule set must allow everything, got %q", got)
	}
}

// TestTableAclKeyNormalization 归一化是上面那些用例的底座：这里直接钉死它的规则。
func TestTableAclKeyNormalization(t *testing.T) {
	cases := map[string]string{
		"t_order":            "t_order",
		" T_ORDER ":          "t_order",
		"public.t_order":     "t_order",
		"`t_order`":          "t_order",
		`"t_order"`:          "t_order",
		"[t_order]":          "t_order",
		"`public`.`t_order`": "t_order",
	}
	for input, want := range cases {
		if got := aclTableKey(input); got != want {
			t.Fatalf("aclTableKey(%q) = %q, want %q", input, got, want)
		}
	}
}

// TestTableAclGuardPlacement 判定点必须接在「决定放行之前」。
//
// checkSQLTrigger 是编辑器 / 数据网格 / 脚本执行共用的闸门，assertTableAcl 必须早于
// 策略求值——策略求值在未绑定流程定义时直接返回 nil（放行），接在其后就等于漏判。
func TestTableAclGuardPlacement(t *testing.T) {
	source, err := os.ReadFile("db_trigger.go")
	if err != nil {
		t.Fatalf("read db_trigger.go: %v", err)
	}
	body := string(source)

	// 1) 交互执行闸门
	start := strings.Index(body, "func (d *DbSQLExecAppImpl) checkSQLTrigger(")
	if start == -1 {
		t.Fatal("checkSQLTrigger 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}
	aclPos := strings.Index(fn, "d.assertTableAcl(ctx, sqlExecParam)")
	evalPos := strings.Index(fn, "d.evaluateSQLTrigger(ctx, sqlExecParam, stmtType)")
	if aclPos == -1 || evalPos == -1 {
		t.Fatalf("checkSQLTrigger 必须同时含表级权限判定与策略求值 (acl=%d eval=%d)", aclPos, evalPos)
	}
	if aclPos > evalPos {
		t.Fatal("表级权限必须在策略求值之前：策略在未绑定流程定义时直接放行")
	}

	// 2) 无工单通道的入口（导出 / 导入 / AI）：判定必须早于「procdef == nil 就返回」
	start = strings.Index(body, "func (d *DbSQLExecAppImpl) checkSqlsWithoutTicket(")
	if start == -1 {
		t.Fatal("checkSqlsWithoutTicket 应存在")
	}
	fn = body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}
	enabledPos := strings.Index(fn, "d.tableAclEnabled(")
	earlyReturnPos := strings.Index(fn, "if procdef == nil && !aclEnabled")
	loopAclPos := strings.Index(fn, "d.assertTableAcl(ctx, sqlExec)")
	if enabledPos == -1 || earlyReturnPos == -1 || loopAclPos == -1 {
		t.Fatalf("checkSqlsWithoutTicket 必须载入表级权限并在循环内判定 (enabled=%d early=%d loop=%d)",
			enabledPos, earlyReturnPos, loopAclPos)
	}
	if enabledPos > earlyReturnPos {
		t.Fatal("必须在提前返回之前确认是否配了保护名单")
	}
	loopStart := strings.Index(fn, "for i, sql := range sqls")
	if loopStart == -1 {
		t.Fatal("应存在逐条语句的循环")
	}
	loopBody := fn[loopStart:]
	loopAcl := strings.Index(loopBody, "d.assertTableAcl(ctx, sqlExec)")
	loopEval := strings.Index(loopBody, "d.evaluateSQLTrigger(")
	if loopAcl == -1 || loopEval == -1 {
		t.Fatalf("循环内必须同时含表级权限与策略求值 (acl=%d eval=%d)", loopAcl, loopEval)
	}
	if loopAcl > loopEval {
		t.Fatal("表级权限判定必须在策略求值之前")
	}
}

// TestTableAclWhitelistMode 白名单语义：库内出现 allow 规则后，
// 未列出的表对所有人拒绝，列出的表按角色放行，deny 规则始终优先。
func TestTableAclWhitelistMode(t *testing.T) {
	snap := &tableAclSnapshot{
		rules:  map[string][]uint64{"t_secret": {}},
		allows: map[string][]uint64{"t_order": {}, "t_user": {7}},
	}
	if !snap.whitelistMode() {
		t.Fatal("a snapshot with allow rules must be in whitelist mode")
	}

	// 列出的表：无角色限制的那条对所有人放行
	if !snap.allowedBy(nil, false, "t_order") {
		t.Fatal("an allow rule without roles must apply to every account")
	}
	// 列出的表：角色不匹配时不算放行
	if snap.allowedBy([]uint64{1}, false, "t_user") {
		t.Fatal("an allow rule scoped to another role must not admit this account")
	}
	if !snap.allowedBy([]uint64{7}, false, "t_user") {
		t.Fatal("the matching role must be admitted")
	}
	// 身份未解析：与表级一致按命中处理（证明不了有权就放行会等于摘掉白名单）
	if !snap.allowedBy(nil, true, "t_user") {
		t.Fatal("unresolved roles must be treated as matching (fail-closed for the deny direction)")
	}
	// 未列出的表一律不在允许清单
	if snap.allowedBy(nil, false, "t_other") {
		t.Fatal("a table outside the allow list must not be admitted")
	}

	// deny 规则优先于白名单
	if got := snap.deniedBy(nil, false, []string{"t_secret"}); got != "t_secret" {
		t.Fatalf("deny rules must win over the allow list, got %q", got)
	}
	// 只有 deny 规则时不是白名单模式（否则一配就把全库挡住）
	denyOnly := &tableAclSnapshot{rules: map[string][]uint64{"t_secret": {}}}
	if denyOnly.whitelistMode() {
		t.Fatal("deny-only snapshots must keep blacklist semantics")
	}
}

// TestAclTableScopeMarksUntrustworthyRefs 语句级 ACL 的「表引用可信度」判定。
//
// 这组断言的动机是一个真实绕过：派生表在 AST 里只是一个名为 "(SELECT ...)" 的
// 表引用，INSERT…SELECT 只有写入目标，条件子查询根本不进清单——三条路的 tables
// 都"合法且为空"，只按表清单判就等于放行。
func TestAclTableScopeMarksUntrustworthyRefs(t *testing.T) {
	selectStmt := &sqlstmt.SelectStmt{From: []sqlstmt.TableRef{{Name: "t_secret"}}}
	derivedStmt := &sqlstmt.SelectStmt{From: []sqlstmt.TableRef{{Name: "(SELECT * FROM t_secret)"}}}
	emptySelect := &sqlstmt.SelectStmt{}
	insertStmt := &sqlstmt.InsertStmt{Table: sqlstmt.TableRef{Name: "t_public"}}

	cases := []struct {
		name       string
		sql        string
		stmt       sqlstmt.Stmt
		resolvable bool
	}{
		{"普通查询", "select * from t_secret", selectStmt, true},
		{"派生表内层不可见", "select * from (select * from t_secret) x", derivedStmt, false},
		{"无表查询可放行", "select 1", emptySelect, true},
		{"INSERT…SELECT 来源不可见", "insert into t_public select * from t_secret", insertStmt, false},
		{"INSERT…VALUES 可信", "insert into t_public(a) values (1)", insertStmt, true},
		{"解析失败一律不可信", "call some_proc()", nil, false},
	}
	for _, c := range cases {
		if _, resolvable := aclTableScope(c.sql, c.stmt, dbi.GetDialect("mysql").GetSQLParser()); resolvable != c.resolvable {
			t.Fatalf("%s: resolvable = %v, want %v", c.name, resolvable, c.resolvable)
		}
	}
}

// TestAssertStatementAllowedAllowsUnresolvable 产品决策：表引用不可静态确定就放行执行。
//
// 此前这里是「配了规则就拒绝」，代价是 Oracle 的 PL/SQL 块、CTE、表函数等日常形态
// 把整库查询挡死——解析不出来等于没法用。改成盲区放行后，判定只承诺一件事：
// 清单里**看得见**的保护表/无权列照常拦（防误触），看不见的部分由出口按列名遮盖兜值。
func TestAssertStatementAllowedAllowsUnresolvable(t *testing.T) {
	newApp := func(rules map[string][]uint64, allows map[string][]uint64, columns map[string]map[string][]uint64) *tableAclAppImpl {
		app := &tableAclAppImpl{cache: map[uint64]*tableAclSnapshot{}, expires: map[uint64]time.Time{}}
		app.cache[9] = &tableAclSnapshot{rules: rules, allows: allows, columns: columns}
		app.expires[9] = time.Now().Add(time.Minute)
		return app
	}
	denyOnly := newApp(map[string][]uint64{"t_secret": nil}, map[string][]uint64{}, map[string]map[string][]uint64{})
	whitelist := newApp(map[string][]uint64{}, map[string][]uint64{"t_order": nil}, map[string]map[string][]uint64{})
	columnsOnly := newApp(map[string][]uint64{}, map[string][]uint64{}, map[string]map[string][]uint64{"t_user": {"phone": nil}})

	// 盲区放行：清单为空的不可判定语句（派生表/过程体/解析失败），配了规则也不再拒绝——
	// 含白名单模式的库（决策：全部放行）
	for name, app := range map[string]*tableAclAppImpl{"deny-only": denyOnly, "whitelist": whitelist, "columns-only": columnsOnly} {
		if err := app.AssertStatementAllowed(context.Background(), 9, nil, false, nil); err != nil {
			t.Fatalf("%s: an unresolvable statement must be allowed (blind-spot policy), got %v", name, err)
		}
	}
	// 可见部分照判：清单里看得见的保护表仍被拦（直白访问不是盲区）
	if err := denyOnly.AssertStatementAllowed(context.Background(), 9, []string{"t_secret"}, false, nil); err == nil {
		t.Fatal("a visible denied table must still be rejected")
	}
	// 白名单模式下可见但未允许的表同样照判
	if err := whitelist.AssertStatementAllowed(context.Background(), 9, []string{"t_other"}, false, nil); err == nil {
		t.Fatal("a visible table outside the allow list must still be rejected")
	}
	// 显式引用无权列照常拒
	if err := columnsOnly.AssertStatementAllowed(context.Background(), 9, []string{"t_user"}, false, []ColumnRef{{Column: "phone"}}); err == nil {
		t.Fatal("an explicit denied column must still be rejected")
	}
	// 没配规则的库一切照旧
	if err := newApp(nil, nil, nil).AssertStatementAllowed(context.Background(), 9, nil, false, nil); err != nil {
		t.Fatalf("database without rules must not deny anything, got %v", err)
	}
}

// TestAclOtherStatementClassification OTHER 类语句的两难必须用白名单解：
// SHOW/SET 不读业务表，挡了就没法用；CALL/EXECUTE 的过程体在客户端看不见，
// 只能标成「不可判定」交给出口兜底（放行执行 + 列值遮盖）。新增形态默认「不可判定」。
//
// 元数据类语句（DESC/DESCRIBE、SHOW CREATE TABLE）单独一档：它们确实会读指定表的结构，
// 必须把表名提出来交给表级 ACL 判定，而不是按「无表清单」整体放行。
// EXPLAIN 则按内层语句的作用域判定（含 ANALYZE：它会真正执行内层语句）。
func TestAclOtherStatementClassification(t *testing.T) {
	other := func() sqlstmt.Stmt { return &sqlstmt.OtherStmt{} }
	parser := dbi.GetDialect("mysql").GetSQLParser()
	safe := []string{
		"SHOW TABLES",
		"show processlist",
		"SET @x = 1",
		"-- 注释\nSHOW VARIABLES LIKE 'log_bin'",
		"/* 块注释 */ SHOW STATUS",
	}
	for _, sql := range safe {
		if _, resolvable := aclTableScope(sql, other(), parser); !resolvable {
			t.Fatalf("%q must be treated as table-free", sql)
		}
	}
	unsafe := []string{"CALL some_proc()", "EXECUTE stmt1", "DO SLEEP(1)", "PREPARE s FROM 'select 1'"}
	for _, sql := range unsafe {
		if _, resolvable := aclTableScope(sql, other(), parser); resolvable {
			t.Fatalf("%q must be treated as unresolvable", sql)
		}
	}
}

// TestAclMetadataStatementNamesTable 元数据类语句必须把目标表提出来（而不是当成无表语句）
func TestAclMetadataStatementNamesTable(t *testing.T) {
	parser := dbi.GetDialect("mysql").GetSQLParser()
	for _, sql := range []string{"DESC t_secret", "describe `t_secret`", "SHOW CREATE TABLE t_secret"} {
		tables, resolvable := aclTableScope(sql, &sqlstmt.OtherStmt{}, parser)
		if !resolvable {
			t.Fatalf("%q must be resolvable (the table is known)", sql)
		}
		if len(tables) != 1 || tables[0] != "t_secret" {
			t.Fatalf("%q tables = %v, want [t_secret]", sql, tables)
		}
	}
}

// TestAclExplainUsesInnerScope EXPLAIN 按内层语句的作用域判定，两种形态都是：
// 内层引用被保护表时必须能被表级 ACL 挡住。
//
// EXPLAIN ANALYZE 会真正执行内层语句，作用域同样取内层——早前按「一律不可判定」处理，
// 在「不可判定即放行」的策略下反而退化成不判表的盲区：
// `EXPLAIN ANALYZE DELETE FROM t_secret` 会直接放行。
func TestAclExplainUsesInnerScope(t *testing.T) {
	parser := dbi.GetDialect("mysql").GetSQLParser()

	stmt, err := parser.Parse("EXPLAIN SELECT * FROM t_secret")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	tables, resolvable := aclTableScope("EXPLAIN SELECT * FROM t_secret", stmt, parser)
	if !resolvable || len(tables) != 1 || tables[0] != "t_secret" {
		t.Fatalf("explain scope = (%v, %v), want ([t_secret], true)", tables, resolvable)
	}

	stmt, err = parser.Parse("EXPLAIN ANALYZE DELETE FROM t_secret")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	tables, resolvable = aclTableScope("EXPLAIN ANALYZE DELETE FROM t_secret", stmt, parser)
	if !resolvable || len(tables) != 1 || tables[0] != "t_secret" {
		t.Fatalf("explain analyze scope = (%v, %v), want ([t_secret], true)", tables, resolvable)
	}
}

// unreadableAclRepo 规则读取失败的仓储替身：模拟「规则快照取不出来」这一档
// （接口嵌入只为编译期满足，判定链路只会触达 ListByDb）
type unreadableAclRepo struct {
	repository.DbTableAcl
}

func (unreadableAclRepo) ListByDb(uint64) ([]*entity.DbTableAcl, error) {
	return nil, errors.New("rules unreadable")
}

// TestAssertStatementAllowedFailsClosedWhenRulesUnreadable 规则快照读不出来时必须拒绝：
// 读失败不能当成「没有规则」，那正是权限被摘掉的路径。
//
// 空表清单/空引用的语句同样要过这一关：AssertTablesAllowed 对空清单直接早退、不触达
// 快照，此前这条路径在快照故障时会静默放行——结果集出口的兜底也拿不到规则可遮。
func TestAssertStatementAllowedFailsClosedWhenRulesUnreadable(t *testing.T) {
	app := &tableAclAppImpl{cache: map[uint64]*tableAclSnapshot{}, expires: map[uint64]time.Time{}}
	app.Repo = unreadableAclRepo{}

	for name, call := range map[string]func() error{
		"unresolvable": func() error {
			return app.AssertStatementAllowed(context.Background(), 9, nil, false, nil)
		},
		"no tables": func() error {
			return app.AssertStatementAllowed(context.Background(), 9, nil, true, nil)
		},
		"visible tables": func() error {
			return app.AssertStatementAllowed(context.Background(), 9, []string{"t_order"}, true, nil)
		},
	} {
		if call() == nil {
			t.Fatalf("%s: unreadable rules must deny the statement instead of allowing it", name)
		}
	}
}

// TestTrimDeniedColumnsSkipsWhenNoTables 空表清单不裁剪：否则会按列名与任意保护表
// 撞名而静默删列，用户得到一份「成功但少了列」的结果集。
func TestTrimDeniedColumnsSkipsWhenNoTables(t *testing.T) {
	app := &tableAclAppImpl{cache: map[uint64]*tableAclSnapshot{}, expires: map[uint64]time.Time{}}
	app.cache[9] = &tableAclSnapshot{
		rules:   map[string][]uint64{},
		allows:  map[string][]uint64{},
		columns: map[string]map[string][]uint64{"t_secret": {"secret": nil}},
	}
	app.expires[9] = time.Now().Add(time.Minute)

	cols := []*dbi.QueryColumn{{Name: "secret"}}
	rows := []map[string]any{{"secret": "x"}}
	trimmedCols, trimmedRows, err := app.TrimDeniedColumns(context.Background(), 9, nil, cols, rows)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(trimmedCols) != 1 || len(trimmedRows) != 1 {
		t.Fatalf("columns must not be trimmed without table context, got %d cols / %d rows", len(trimmedCols), len(trimmedRows))
	}
}

// TestViewDefinitionTables 视图定义里的表引用提取。
//
// 视图是解析盲区：语句里只有视图名，真正被读的基表在定义里。提取不到就必须判「不可解析」，
// 让 ACL 层按有规则即拒绝处理——宁拒不放。
func TestViewDefinitionTables(t *testing.T) {
	parser := dbi.GetDialect("mysql").GetSQLParser()
	ddl := "CREATE ALGORITHM=UNDEFINED VIEW `v_acl_probe` AS select `id`,`name` from `t_ai_skill`"
	refs, resolvable := viewDefinitionTables(ddl, parser)
	if !resolvable || len(refs) != 1 || refs[0] != "t_ai_skill" {
		t.Fatalf("refs = %v, resolvable=%v, want [t_ai_skill]", refs, resolvable)
	}

	// JOIN 多表 + schema 限定 + 去重
	ddl = "CREATE VIEW v AS SELECT * FROM mayfly_go.t_a a JOIN `t_b` b ON a.id=b.id JOIN t_a c ON 1=1"
	refs, resolvable = viewDefinitionTables(ddl, parser)
	joined := strings.Join(refs, ",")
	if !resolvable || joined != "t_a,t_b" {
		t.Fatalf("refs = %v, resolvable=%v", refs, resolvable)
	}

	// 逗号连接不能再漏掉第二张表（旧正则会漏扫 secret_table）
	ddl = "CREATE VIEW v AS SELECT * FROM allowed_table, secret_table"
	refs, resolvable = viewDefinitionTables(ddl, parser)
	if !resolvable || !slices.Contains(refs, "secret_table") {
		t.Fatalf("comma join refs = %v, resolvable=%v, want secret_table", refs, resolvable)
	}

	// UNION 各分支都必须收齐
	ddl = "CREATE VIEW v AS SELECT id FROM t_a UNION ALL SELECT id FROM t_b"
	refs, resolvable = viewDefinitionTables(ddl, parser)
	if !resolvable || !slices.Contains(refs, "t_a") || !slices.Contains(refs, "t_b") {
		t.Fatalf("union refs = %v, resolvable=%v", refs, resolvable)
	}

	// 视图定义里套子查询时无法给出完整可信清单，必须 fail-closed
	if refs, resolvable := viewDefinitionTables("CREATE VIEW v AS SELECT * FROM (SELECT * FROM t_secret) x", parser); resolvable {
		t.Fatalf("nested view refs must be unresolvable, got %v", refs)
	}
}

// TestVisibleTables 表清单/补全的可见性过滤：被保护的表名不应再下发。
func TestVisibleTables(t *testing.T) {
	newApp := func(rules, allows map[string][]uint64) *tableAclAppImpl {
		app := &tableAclAppImpl{cache: map[uint64]*tableAclSnapshot{}, expires: map[uint64]time.Time{}}
		if rules == nil {
			rules = map[string][]uint64{}
		}
		if allows == nil {
			allows = map[string][]uint64{}
		}
		app.cache[9] = &tableAclSnapshot{rules: rules, allows: allows, columns: map[string]map[string][]uint64{}}
		app.expires[9] = time.Now().Add(time.Minute)
		return app
	}

	// 黑名单：命中的被过滤，其余保留
	app := newApp(map[string][]uint64{"t_secret": nil}, nil)
	visible, err := app.VisibleTables(context.Background(), 9, []string{"t_a", "t_secret", "t_b"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(visible) != 2 || visible[0] != "t_a" || visible[1] != "t_b" {
		t.Fatalf("visible = %v, want [t_a t_b]", visible)
	}

	// 白名单模式：只保留命中 allow 的表
	app = newApp(nil, map[string][]uint64{"t_keep": nil})
	visible, err = app.VisibleTables(context.Background(), 9, []string{"t_keep", "t_other"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(visible) != 1 || visible[0] != "t_keep" {
		t.Fatalf("visible = %v, want [t_keep]", visible)
	}

	// 无规则：全部保留（不能因为配了别的库的规则就隐藏）
	app = newApp(nil, nil)
	visible, _ = app.VisibleTables(context.Background(), 9, []string{"t_a", "t_b"})
	if len(visible) != 2 {
		t.Fatalf("visible = %v, want both", visible)
	}
}

// --- 同 key 多条规则合并的回归锁 ---
//
// 真源里「RoleIds 为空 = 对所有账号生效」。同一张表/列出现多条规则时
// （历史数据、并发写入、带 schema 前缀的写法绕过保存去重、编辑改名撞车），
// 快照合并若用 append 把空清单稀释成另一条的角色清单，「全员禁止」就被悄悄
// 降级成「仅某角色禁止」——这是权限放大，方向与 fail-closed 相反。

type dupTableAclRepo struct {
	repository.DbTableAcl
	rules    []*entity.DbTableAcl
	updated  []*entity.DbTableAcl
	inserted []*entity.DbTableAcl
}

func (r *dupTableAclRepo) ListByDb(uint64) ([]*entity.DbTableAcl, error) { return r.rules, nil }
func (r *dupTableAclRepo) UpdateById(_ context.Context, e *entity.DbTableAcl, _ ...string) error {
	r.updated = append(r.updated, e)
	return nil
}
func (r *dupTableAclRepo) Insert(_ context.Context, e *entity.DbTableAcl) error {
	r.inserted = append(r.inserted, e)
	return nil
}

type dupColumnAclRepo struct {
	repository.DbColumnAcl
	rules []*entity.DbColumnAcl
}

func (r *dupColumnAclRepo) ListByDb(uint64) ([]*entity.DbColumnAcl, error) { return r.rules, nil }

func TestSnapshotMergeKeepsEveryoneRule(t *testing.T) {
	newApp := func(tableRules []*entity.DbTableAcl, columnRules []*entity.DbColumnAcl) *tableAclAppImpl {
		app := &tableAclAppImpl{cache: map[uint64]*tableAclSnapshot{}, expires: map[uint64]time.Time{}}
		app.Repo = &dupTableAclRepo{rules: tableRules}
		app.columnAclRepo = &dupColumnAclRepo{rules: columnRules}
		return app
	}
	denyAll := &entity.DbTableAcl{Table: "t_order", Effect: entity.DbTableAclEffectDeny}
	denyRole := &entity.DbTableAcl{Table: "public.t_order", Effect: entity.DbTableAclEffectDeny, RoleIds: []uint64{999}}

	// 两种入库顺序都要保住「全员禁止」：账号只有角色 1（不在 999 里）仍必须被拒
	for _, rules := range [][]*entity.DbTableAcl{{denyAll, denyRole}, {denyRole, denyAll}} {
		snap, err := newApp(rules, nil).snapshot(context.Background(), 1)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		if snap.deniedBy([]uint64{1}, false, []string{"t_order"}) == "" {
			t.Fatal("同表多条规则合并不得把「全员禁止」稀释成角色维度规则")
		}
	}

	// 列级同理：空角色的列规则撞上角色维度规则，无权列仍须对角色 1 生效
	colAll := &entity.DbColumnAcl{Table: "t_user", Column: "phone"}
	colRole := &entity.DbColumnAcl{Table: "t_user", Column: "phone", RoleIds: []uint64{999}}
	snap, err := newApp(nil, []*entity.DbColumnAcl{colAll, colRole}).snapshot(context.Background(), 1)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, ok := snap.columnsFor([]uint64{1}, false, []string{"t_user"})["phone"]; !ok {
		t.Fatal("同列多条规则合并不得把「全员禁止」稀释成角色维度规则")
	}

	// 白名单同理：对全员开放的 allow 撞上角色维度 allow，角色 1 仍须可见
	allowAll := &entity.DbTableAcl{Table: "t_keep", Effect: entity.DbTableAclEffectAllow}
	allowRole := &entity.DbTableAcl{Table: "t_keep", Effect: entity.DbTableAclEffectAllow, RoleIds: []uint64{999}}
	snap, err = newApp([]*entity.DbTableAcl{allowAll, allowRole}, nil).snapshot(context.Background(), 1)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if !snap.allowedBy([]uint64{1}, false, "t_keep") {
		t.Fatal("同表多条 allow 合并不得把「全员允许」收窄成角色维度允许")
	}
}

// TestSaveAclDedupNormalisesTableName 保存去重必须与判定同口径（aclTableKey）：
// 判定把 public.t_order 与 t_order 视为同一张表，保存却按原始文本 EqualFold 去重，
// 带 schema 前缀再存一次就会插出第二行——同 key 多条正是合并稀释的入口。
func TestSaveAclDedupNormalisesTableName(t *testing.T) {
	repo := &dupTableAclRepo{rules: []*entity.DbTableAcl{{Table: "t_order", Effect: entity.DbTableAclEffectDeny}}}
	repo.rules[0].Id = 5
	app := &tableAclAppImpl{}
	app.Repo = repo

	err := app.SaveAcl(context.Background(), &entity.DbTableAcl{DbId: 1, Table: "public.t_order", Effect: entity.DbTableAclEffectDeny, RoleIds: []uint64{999}})
	if err != nil {
		t.Fatalf("SaveAcl: %v", err)
	}
	if len(repo.inserted) != 0 {
		t.Fatalf("归一后同名的表不得再插一行: inserted=%d", len(repo.inserted))
	}
	if len(repo.updated) != 1 || repo.updated[0].Id != 5 {
		t.Fatalf("应更新既有规则行: updated=%+v", repo.updated)
	}
}
