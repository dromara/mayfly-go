package application

// 取执行计划入口的闸门接线守卫。
//
// 钉的是「只读分析走哪道闸门」这条接线本身：行为用例在 sqlexec 包（-tags it
// TestITExplainGate，真库上断言审批结论不拦分析、表级权限仍拦分析），但那里的替身闸门
// 证明不了本入口真的换了通道——本包无法构造 dbAppImpl 取连接所需的全套依赖（IOC 装配），
// 所以接线只能就地按源码断言。
//
// 缺陷现场（gitee issue IL0EJT）：本入口曾复用执行闸门 CheckSqlsWithoutTicket，于是被
// 「需审批」策略管住的语句在「发起流程」表单里取不到计划，界面还会反复弹
// 「该操作需要提交工单审批执行」——而用户正在提交的就是这张工单。
//
// 运行：cd server && go test -count=1 -run TestSqlExplainGateWiring ./internal/db/application/

import (
	"os"
	"strings"
	"testing"
)

func TestSqlExplainGateWiring(t *testing.T) {
	content, err := os.ReadFile("db_sql_explain.go")
	if err != nil {
		t.Fatalf("read db_sql_explain.go: %v", err)
	}
	source := string(content)

	if !strings.Contains(source, "d.dbSQLExecApp.AssertSqlsTableAcl(ctx, conn, statements)") {
		t.Fatal("取执行计划必须过表级/列级权限闸门：EXPLAIN 会读优化器统计与受保护表结构，去掉它等于给保护名单开旁路")
	}
	if strings.Contains(source, "CheckSqlsWithoutTicket") {
		t.Fatal("取执行计划不得复用执行闸门：该闸门把「需审批」判成拒绝，会让提单表单里的这条 SQL 既取不到计划、又被提示去提交工单")
	}
}
