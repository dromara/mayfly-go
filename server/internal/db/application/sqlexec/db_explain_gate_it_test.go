//go:build it

package sqlexec

// 只读分析入口（取执行计划）的闸门边界，钉两件事：
//  1. 被触发策略要求「需审批」的语句，照样能过只读分析闸门——它不执行语句。
//     缺陷现场（gitee issue IL0EJT）：「发起流程」表单会为正在提单的这条 SQL 自动取执行计划，
//     而计划取数曾复用执行闸门，于是用户正在提交工单、界面却反复弹「该操作需要提交工单审批执行」，
//     且需要审批的语句永远拿不到预估影响快照——那恰是审批人最需要看计划的那条语句；
//  2. 权限（这张表能不能碰）不随之放宽：命中表级保护名单的分析请求仍然必须被拒。
//
// 反向对照（同一条语句在执行闸门下确实被拦）是必须的：少了它，上面的「放行」可能只是策略没生效。
//
// 运行：cd server && go test -tags it -count=1 -run TestITExplainGate ./internal/db/application/sqlexec/

import (
	"context"
	"testing"
	"time"

	"github.com/spf13/cast"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
	flowentity "mayfly-go/internal/flow/domain/entity"
)

// 本文件里的表名/列名全部是常量并走方言 Quoter，不接受任何外部输入，拼字符串不引入注入面。

const (
	// explainGateTable 未被保护的分析对象表
	explainGateTable = "it_explain_gate"
	// explainGateSecretTable 配了表级保护名单的表：分析请求同样要拒
	explainGateSecretTable = "it_explain_gate_secret"
	// explainGateDbId IT 里给连接赋的库 id，用于把规则快照钉到本用例独占的键上
	explainGateDbId = 990077
)

// explainGatePrepare 建两张本用例自有表并各灌一行，用完即删（IT 自有资源自清）
func explainGatePrepare(t *testing.T, conn *dbi.DbConn) {
	t.Helper()
	quote := conn.GetDialect().Quoter().QuoteIdent
	for _, table := range []string{explainGateTable, explainGateSecretTable} {
		if _, err := conn.Exec("DROP TABLE IF EXISTS " + quote(table)); err != nil {
			t.Fatalf("drop %s failed: %s", table, err.Error())
		}
		_, err := conn.Exec("CREATE TABLE " + quote(table) + " (id INT PRIMARY KEY, val VARCHAR(64))")
		require.NoError(t, err, "create %s failed", table)
		_, err = conn.Exec("INSERT INTO " + quote(table) + " (id, val) VALUES (1, 'keepme')")
		require.NoError(t, err, "insert into %s failed", table)
		t.Cleanup(func() {
			_, _ = conn.Exec("DROP TABLE IF EXISTS " + quote(table))
		})
	}
}

// explainGateDelete 一条会被「需审批」策略命中的写语句
func explainGateDelete(table string) string {
	return "DELETE FROM " + table + " WHERE id = 1"
}

// explainGateApp 策略要求 DML 走工单的执行应用：只注入判定用得到的依赖
func explainGateApp(acl TableAcl) *DbSQLExecAppImpl {
	governed := &flowentity.Procdef{TriggerPolicy: &flowentity.TriggerPolicy{
		Version:         flowentity.TriggerPolicyVersion,
		DefaultSeverity: flowentity.SeverityWarning,
		Checks: []*flowentity.CheckConfig{{
			Key: dbCheckDmlRequiresApproval, BizType: DbSQLExecFlowBizType, Severity: flowentity.SeverityRequired,
			Params: map[string]any{"stmtTypes": []any{"insert", "update", "delete"}},
		}},
	}}
	return &DbSQLExecAppImpl{flowProcdefApp: fakeProcdefReader{governed: governed}, tableAcl: acl}
}

// TestITExplainGateIgnoresApprovalVerdict 策略要求审批的语句必须能通过只读分析闸门
func TestITExplainGateIgnoresApprovalVerdict(t *testing.T) {
	conn := appMysqlConn(t)
	defer conn.Close()
	explainGatePrepare(t, conn)
	ctx := context.Background()
	app := explainGateApp(nil)
	sql := explainGateDelete(explainGateTable)

	// 对照：同一条语句走执行闸门确实被拦，且给的是「去提交工单」的结论（证明策略真生效）
	_, err := app.CheckSqlsWithoutTicket(ctx, conn, []string{sql})
	require.Error(t, err, "该语句必须被策略要求审批，否则下面的放行断言是恒假")
	assert.Contains(t, err.Error(), "工单审批", "执行闸门的结论应是「需提交工单」")

	// 修复点：只读分析不判审批，同一条语句直接过
	require.NoError(t, app.AssertSqlsTableAcl(ctx, conn, []string{sql}), "取执行计划不得被审批结论挡住")

	// 并且计划真拿得到、数据一字未改：这条链路存在的全部理由是给提单/审批看影响，而不是顺手执行
	plan, err := conn.Metadata().Explain(ctx, sql)
	require.NoError(t, err, "mysql 应能给出该 DELETE 的计划")
	require.NotNil(t, plan)
	assert.Equal(t, int64(1), explainGateRowCount(t, conn, explainGateTable), "取计划不得真的删掉数据")
}

// explainGateRowCount 数某张用例表的行数（只读回查，用于证明分析没执行语句）
func explainGateRowCount(t *testing.T, conn *dbi.DbConn, table string) int64 {
	t.Helper()
	quote := conn.GetDialect().Quoter().QuoteIdent
	_, rows, err := conn.Query("SELECT COUNT(*) AS cnt FROM " + quote(table))
	require.NoError(t, err, "用例表 %s 不可读", table)
	require.Len(t, rows, 1)
	return cast.ToInt64(rows[0]["cnt"])
}

// TestITExplainGateKeepsTableAcl 表级权限仍然拦住分析请求：放宽的是治理结论，不是权限
func TestITExplainGateKeepsTableAcl(t *testing.T) {
	conn := appMysqlConn(t)
	defer conn.Close()
	explainGatePrepare(t, conn)
	conn.Info.Id = explainGateDbId
	ctx := context.Background()

	// 只给 explainGateSecretTable 配保护规则（空角色集合 = 对所有账号生效）
	acl := &tableAclAppImpl{cache: map[uint64]*tableAclSnapshot{}, expires: map[uint64]time.Time{}}
	acl.cache[explainGateDbId] = &tableAclSnapshot{
		rules:   map[string][]uint64{explainGateSecretTable: {}},
		allows:  map[string][]uint64{},
		columns: map[string]map[string][]uint64{},
	}
	acl.expires[explainGateDbId] = time.Now().Add(time.Minute)
	app := explainGateApp(acl)

	err := app.AssertSqlsTableAcl(ctx, conn, []string{explainGateDelete(explainGateSecretTable)})
	require.Error(t, err, "受保护表的分析请求必须被拒：EXPLAIN 也会读优化器统计与表结构")
	assert.Contains(t, err.Error(), explainGateSecretTable, "拒绝要说出是哪张表挡的")

	// 未配保护的表照常通过（证明上一条不是「配了规则就全拒」）
	require.NoError(t, app.AssertSqlsTableAcl(ctx, conn, []string{explainGateDelete(explainGateTable)}))

	// 一批语句里任一条命中即整批拒绝：不能只判第一条就返回
	err = app.AssertSqlsTableAcl(ctx, conn, []string{
		"SELECT id FROM " + explainGateTable, explainGateDelete(explainGateSecretTable),
	})
	require.Error(t, err, "整批判定不得漏掉后面的语句")
}
