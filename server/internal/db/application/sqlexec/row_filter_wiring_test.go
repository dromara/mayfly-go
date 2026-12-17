package sqlexec

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRowFilterGateWired 源码守卫：
//  1. 执行入口必须在表/列判定后接行谓词改写；
//  2. 只拿到原 SQL 的预检入口必须用 check-only 版本（不能改写局部副本后放行）；
//  3. 改写只允许 WHERE 注入（原 WHERE 整体括起，禁止直接尾部拼接）。
func TestRowFilterGateWired(t *testing.T) {
	trigger, err := os.ReadFile("db_trigger.go")
	require.NoError(t, err)
	source := string(trigger)

	start := strings.Index(source, "func (d *DbSQLExecAppImpl) assertTableAclMode(")
	require.GreaterOrEqual(t, start, 0)
	end := strings.Index(source[start+1:], "\nfunc ")
	require.Greater(t, end, 0)
	body := source[start : start+1+end]
	assert.Contains(t, body, "applyRowFilters(ctx, sqlExecParam, tables, resolvable)")
	assert.Contains(t, body, "applyRowFiltersForCheck(ctx, sqlExecParam, tables, resolvable)")

	checkStart := strings.Index(source, "func (d *DbSQLExecAppImpl) checkSqlsWithoutTicket(")
	require.GreaterOrEqual(t, checkStart, 0)
	checkEnd := strings.Index(source[checkStart+1:], "\nfunc ")
	require.Greater(t, checkEnd, 0)
	checkBody := source[checkStart : checkStart+1+checkEnd]
	assert.Contains(t, checkBody, "assertTableAclCheckOnly(ctx, sqlExec)",
		"AI/导入/同步预检拿的是原 SQL：命中行谓词必须拒绝，不能用改写了局部副本的执行版")

	rewriter, err := os.ReadFile("row_filter.go")
	require.NoError(t, err)
	rewriteSource := string(rewriter)
	assert.Contains(t, rewriteSource, `hasTrailingKeyword(prefix, "WHERE")`)
	assert.Contains(t, rewriteSource, `") AND " + filtersExpr`)
	assert.NotContains(t, rewriteSource, "SELECT * FROM (", "不得回退到先分页后过滤的子查询包装")

	forStart := strings.Index(rewriteSource, "func (d *DbSQLExecAppImpl) applyRowFiltersForCheck(")
	require.GreaterOrEqual(t, forStart, 0)
	forEnd := strings.Index(rewriteSource[forStart+1:], "\nfunc ")
	require.Greater(t, forEnd, 0)
	assert.NotContains(t, rewriteSource[forStart:forStart+1+forEnd], "param.SQL =",
		"check-only 版本不得改写 SQL：改写结果无人消费，等于假隔离")
}
