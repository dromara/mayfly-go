package sqlexec

// 视图作用域 ACL：视图定义解析、依赖展开结果的规则判定，以及执行链接线。
// 视图投影列与底层列的对应关系无法静态建立，涉及视图且命中列/行规则时必须保守拒绝。

import (
	"context"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/errorx"

	"github.com/stretchr/testify/require"
)

func TestViewDefinitionTablesLexicalAndShapes(t *testing.T) {
	parser := &mysql.MysqlParser{}
	cfg := mysql.Config
	cases := []struct {
		name string
		ddl  string
		want []string
		ok   bool
	}{
		{
			name: "quoted view name and definer prefix",
			ddl:  "CREATE ALGORITHM=UNDEFINED DEFINER=`root`@`%` SQL SECURITY DEFINER VIEW `v` AS select `id` from `orders`",
			want: []string{"orders"},
			ok:   true,
		},
		{
			name: "schema qualified table normalized",
			ddl:  "CREATE VIEW v AS SELECT id FROM shop.orders",
			want: []string{"orders"},
			ok:   true,
		},
		{
			name: "comma join",
			ddl:  "CREATE VIEW v AS SELECT a.id FROM orders a, users b WHERE a.id = b.id",
			want: []string{"orders", "users"},
			ok:   true,
		},
		{
			name: "union branches",
			ddl:  "CREATE VIEW v AS SELECT id FROM orders UNION SELECT id FROM users",
			want: []string{"orders", "users"},
			ok:   true,
		},
		{
			name: "string literal select and as ignored",
			ddl:  "CREATE VIEW v AS SELECT 'select as from secret' AS label FROM orders",
			want: []string{"orders"},
			ok:   true,
		},
		{
			name: "comments ignored when locating top-level as",
			ddl:  "/* AS SELECT * FROM secret */ CREATE VIEW v AS -- as select secret\nSELECT id FROM orders",
			want: []string{"orders"},
			ok:   true,
		},
		{
			name: "quoted as identifier before body",
			ddl:  "CREATE VIEW `as` AS SELECT id FROM orders",
			want: []string{"orders"},
			ok:   true,
		},
		{
			name: "derived table rejected",
			ddl:  "CREATE VIEW v AS SELECT id FROM (SELECT id FROM orders) x",
			ok:   false,
		},
		{
			name: "cte rejected",
			ddl:  "CREATE VIEW v AS WITH x AS (SELECT id FROM orders) SELECT id FROM x",
			ok:   false,
		},
		{
			name: "where subquery rejected",
			ddl:  "CREATE VIEW v AS SELECT id FROM orders WHERE id IN (SELECT id FROM users)",
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := viewDefinitionTables(tc.ddl, parser, cfg)
			require.Equal(t, tc.ok, ok)
			if tc.ok {
				require.Equal(t, tc.want, got)
			}
		})
	}
}

// viewScopeGateStub 同时实现闸门、视图展开与专用视图规则拒绝能力，用于验证接线顺序。
type viewScopeGateStub struct {
	TableAclGate
	hasRules        bool
	viewScope       ViewScope
	expandCalls     int
	viewAssertCalls int
	viewErr         error
	statementErr    error
}

func (g *viewScopeGateStub) HasRules(context.Context, string) (bool, error) {
	return g.hasRules, nil
}

func (g *viewScopeGateStub) ExpandViewScope(_ context.Context, _ *dbi.DbConn, _ []string) (ViewScope, error) {
	g.expandCalls++
	return g.viewScope, nil
}

func (g *viewScopeGateStub) AssertViewScopeAllowed(context.Context, string, []string) error {
	g.viewAssertCalls++
	return g.viewErr
}

func (g *viewScopeGateStub) AssertStatementAllowed(context.Context, string, []string, bool, []ColumnRef) error {
	return g.statementErr
}

func (g *viewScopeGateStub) RowFilters(context.Context, string, []string) (map[string][]string, error) {
	return nil, nil
}

func (g *viewScopeGateStub) HasRowRules(context.Context, string) (bool, error) {
	return false, nil
}

func viewScopeTestStmt(t *testing.T, sql string) sqlstmt.Stmt {
	t.Helper()
	stmt, err := (&mysql.MysqlParser{}).Parse(sql)
	require.NoError(t, err)
	require.NotNil(t, stmt)
	return stmt
}

func TestAssertTableAclModeRejectsViewScopeWhenRulesExist(t *testing.T) {
	conn := importTestConn(t)
	gate := &viewScopeGateStub{
		hasRules:  true,
		viewScope: ViewScope{Tables: []string{"v_orders", "orders"}, Resolvable: true, HasView: true},
		viewErr:   errorx.NewBizI(context.Background(), imsg.ErrViewReadDeniedByRule),
	}
	app := &DbSQLExecAppImpl{tableAcl: gate}
	stmt := viewScopeTestStmt(t, "SELECT id FROM v_orders")

	err := app.assertTableAclCheckOnly(context.Background(), &sqlExecParam{DbConn: conn, SQL: "SELECT id FROM v_orders", Stmt: stmt})
	require.Error(t, err)
	require.Equal(t, 1, gate.expandCalls, "配置了规则时必须展开视图依赖")
	require.Equal(t, 1, gate.viewAssertCalls, "涉视图时必须走视图专用规则判定")
}

func TestAssertTableAclModeRejectsUnresolvableViewScope(t *testing.T) {
	conn := importTestConn(t)
	gate := &viewScopeGateStub{
		hasRules:  true,
		viewScope: ViewScope{Tables: []string{"v_orders"}, Resolvable: false, HasView: true},
	}
	app := &DbSQLExecAppImpl{tableAcl: gate}
	stmt := viewScopeTestStmt(t, "SELECT id FROM v_orders")

	err := app.assertTableAclCheckOnly(context.Background(), &sqlExecParam{DbConn: conn, SQL: "SELECT id FROM v_orders", Stmt: stmt})
	require.Error(t, err)
	require.Equal(t, 0, gate.viewAssertCalls, "视图定义不可解析时直接拒绝，不再进入规则判定")
}

func TestAssertTableAclModeSkipsViewExpansionWithoutRules(t *testing.T) {
	conn := importTestConn(t)
	gate := &viewScopeGateStub{hasRules: false}
	app := &DbSQLExecAppImpl{tableAcl: gate}
	stmt := viewScopeTestStmt(t, "SELECT id FROM v_orders")

	require.NoError(t, app.assertTableAclCheckOnly(context.Background(), &sqlExecParam{DbConn: conn, SQL: "SELECT id FROM v_orders", Stmt: stmt}))
	require.Equal(t, 0, gate.expandCalls, "未配置规则时不得为视图展开付系统表往返")
}

// viewScopeFallbackGate 不实现视图专用拒绝能力，验证回退到 AssertWholeTableAllowed。
type viewScopeFallbackGate struct {
	TableAclGate
	wholeCalls int
	wholeErr   error
}

func (g *viewScopeFallbackGate) AssertWholeTableAllowed(context.Context, string, []string) error {
	g.wholeCalls++
	return g.wholeErr
}

func TestAssertViewScopeRulesAllowedFallbacksToWholeTable(t *testing.T) {
	ctx := context.Background()
	gate := &viewScopeFallbackGate{wholeErr: errorx.NewBiz("whole denied")}

	require.NoError(t, AssertViewScopeRulesAllowed(ctx, gate, "db_1", ViewScope{Tables: []string{"orders"}, Resolvable: true}),
		"作用域内没有视图时不触发视图规则判定")
	require.Equal(t, 0, gate.wholeCalls)

	require.Error(t, AssertViewScopeRulesAllowed(ctx, gate, "db_1", ViewScope{Tables: []string{"v"}, Resolvable: false, HasView: true}),
		"视图展开不可解析必须拒绝")
	require.Equal(t, 0, gate.wholeCalls)

	err := AssertViewScopeRulesAllowed(ctx, gate, "db_1", ViewScope{Tables: []string{"v", "orders"}, Resolvable: true, HasView: true})
	require.Error(t, err)
	require.Equal(t, 1, gate.wholeCalls)
}
