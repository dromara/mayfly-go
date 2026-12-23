package sqlexec

// 文件导入入口拿到原 SQL 后自行执行，不消费行级谓词改写结果：
// 命中 db.row 策略必须拒绝（check-only），不能沿用执行版「改写局部副本后返回 nil」，
// 否则导入循环执行的仍是未过滤原语句，等于静默绕过行级隔离。

import (
	"context"
	"os"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"
	flowentity "mayfly-go/internal/flow/domain/entity"

	"github.com/stretchr/testify/require"
)

// importRowFilterGate 只覆写导入判定会用到的方法：第一次 HasRules 回答「配了保护面」，
// 之后返回 false 跳过视图展开（没有真实连接可供元数据查询）。
type importRowFilterGate struct {
	TableAclGate
	filters  map[string][]string
	hasRules int
}

func (g *importRowFilterGate) HasRules(context.Context, string) (bool, error) {
	g.hasRules++
	return g.hasRules == 1, nil
}

func (g *importRowFilterGate) AssertStatementAllowed(context.Context, string, []string, bool, []ColumnRef) error {
	return nil
}

func (g *importRowFilterGate) RowFilters(context.Context, string, []string) (map[string][]string, error) {
	return g.filters, nil
}

func (g *importRowFilterGate) HasRowRules(context.Context, string) (bool, error) {
	return true, nil
}

func importTestConn(t *testing.T) *dbi.DbConn {
	t.Helper()
	dt := dbi.ToDbType("mysql")
	backend := dbi.GetBackend(dt)
	require.NotNil(t, backend, "mysql backend 未注册")
	return &dbi.DbConn{Info: &dbi.DbInfo{InstanceCode: "inst_1", DbCode: "db_1", Type: dt, Backend: backend}}
}

func newImportRowFilterGate() *importRowFilterGate {
	return &importRowFilterGate{filters: map[string][]string{"t_user": {"tenant_id = 1"}}}
}

// TestCheckImportedSQLRejectsRowFilteredStatement 无流程定义与有流程定义两条分支都必须走 check-only：
// 命中行谓词的语句在导入里必须拒绝。
func TestCheckImportedSQLRejectsRowFilteredStatement(t *testing.T) {
	ctx := context.Background()
	conn := importTestConn(t)
	const sql = "SELECT * FROM t_user"

	app := &DbSQLExecAppImpl{tableAcl: newImportRowFilterGate()}
	require.Error(t, app.checkImportedSQL(ctx, nil, conn, sql),
		"导入执行原 SQL：命中行谓词必须拒绝，不能改写局部副本后放行")

	procdef := &flowentity.Procdef{TriggerPolicy: defaultDbPolicy()}
	governed := &DbSQLExecAppImpl{
		flowProcdefApp: fakeProcdefReader{governed: procdef},
		tableAcl:       newImportRowFilterGate(),
	}
	require.Error(t, governed.checkImportedSQL(ctx, procdef, conn, sql),
		"有流程定义时也必须走 check-only 行谓词判定")

	// 对照：没有行策略时两条分支都放行，证明拦截来自行谓词而不是误伤
	free := &DbSQLExecAppImpl{tableAcl: &importRowFilterGate{}}
	require.NoError(t, free.checkImportedSQL(ctx, nil, conn, sql))
	noRowGoverned := &DbSQLExecAppImpl{
		flowProcdefApp: fakeProcdefReader{governed: procdef},
		tableAcl:       &importRowFilterGate{},
	}
	require.NoError(t, noRowGoverned.checkImportedSQL(ctx, procdef, conn, sql))
}

// TestImportedSqlUsesCheckOnlyRowFilterGate 源码守卫：导入判定不得退回执行版表闸门或触发判定。
func TestImportedSqlUsesCheckOnlyRowFilterGate(t *testing.T) {
	content, err := os.ReadFile("db_sql_exec.go")
	require.NoError(t, err)
	source := string(content)

	fnStart := strings.Index(source, "func (d *DbSQLExecAppImpl) checkImportedSQL")
	require.Greater(t, fnStart, -1, "找不到导入判定实现")
	fnBody := source[fnStart : strings.Index(source[fnStart:], "\n}")+fnStart]
	require.Contains(t, fnBody, "assertTableAclCheckOnly(ctx, sqlExec)")
	require.Contains(t, fnBody, "checkSQLTriggerCheckOnly(ctx, sqlExec, stmtType)")
	require.NotContains(t, fnBody, "d.assertTableAcl(ctx, sqlExec)")
	require.NotContains(t, fnBody, "d.checkSQLTrigger(ctx, sqlExec, stmtType)")

	trigger, err := os.ReadFile("db_trigger.go")
	require.NoError(t, err)
	require.Contains(t, string(trigger), "func (d *DbSQLExecAppImpl) checkSQLTriggerCheckOnly(")
}
