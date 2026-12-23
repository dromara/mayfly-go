package application

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRowFilterGateWired 源码守卫：mongo 数据面每个入口都必须接行级过滤闸门，
// 漏一个入口就是一条绕过通道（单测只测得到被接线的那几条）。
//
//   - 只读查询 QueryDocuments 必须合并策略过滤条件（mergedFilter 进 find 与 count）；
//   - 聚合 Aggregate 必须拒绝跨集合/写/元数据阶段，并在命中策略时前置 $match；
//   - 命令控制台 RunCommand 必须调用行级闸门，闸门内改写 find 并拒绝其它命令形态；
//   - 所有写入入口必须走 assertNoRowFilteredWrite；
//   - 导出 ExportDocuments 命中行级策略必须拒绝（不能只导出过滤子集）。
func TestRowFilterGateWired(t *testing.T) {
	data, err := os.ReadFile("mongo_data.go")
	require.NoError(t, err)
	source := string(data)

	funcBody := func(name string) string {
		start := strings.Index(source, "func (m *mongoDataAppImpl) "+name+"(")
		require.GreaterOrEqual(t, start, 0, "未找到函数 %s", name)
		end := strings.Index(source[start+1:], "\nfunc ")
		if end < 0 {
			return source[start:]
		}
		return source[start : start+1+end]
	}

	queryBody := funcBody("QueryDocuments")
	assert.Contains(t, queryBody, "m.collectionRowFilters(ctx, conn, query.Database, query.Collection)")
	assert.Contains(t, queryBody, "mergeRowFilterDocs(query.Filter, rowFilters)")
	assert.Contains(t, queryBody, "mongodoc.Doc(mergedFilter)", "find 与 count 必须使用并入策略过滤后的条件")

	aggBody := funcBody("Aggregate")
	assert.Contains(t, aggBody, "pipelineHasRowFilterUnsafeStage(query.Pipeline)")
	assert.Contains(t, aggBody, "prependRowFilterMatch(query.Pipeline, rowFilters)")
	assert.Contains(t, aggBody, "m.assertNoRowFilterUnsafePayload(ctx, conn, query.Pipeline)")

	cmdBody := funcBody("RunCommand")
	assert.Contains(t, cmdBody, "m.rowFilterRunCommand(ctx, conn, database, command, targets)", "命令控制台必须平行级过滤闸门")
	assert.Contains(t, cmdBody, "RunCommand(ctx, cmd)", "改写后的命令必须被执行")

	for _, writeEntry := range []string{"InsertDocuments", "UpdateDocument", "DeleteDocuments", "UpdateByFilter", "DeleteByFilter"} {
		body := funcBody(writeEntry)
		assert.Contains(t, body, "assertNoRowFilteredWrite(ctx, conn,", "%s 写入口缺行级过滤闸门", writeEntry)
	}

	exportBody := funcBody("ExportDocuments")
	assert.Contains(t, exportBody, "m.collectionRowFilters(ctx, conn, export.Database, export.Collection)")

	// 改写纯函数集中在 row_filter.go：不得在业务入口里散落 $and 手拼
	rewriter, err := os.ReadFile("row_filter.go")
	require.NoError(t, err)
	rewriteSource := string(rewriter)
	// 闸门实现只有一处：改写与兜底都在 rowFilterRunCommand 内，RunCommand 侧不允许再各写一遍
	gateStart := strings.Index(rewriteSource, "func (m *mongoDataAppImpl) rowFilterRunCommand(")
	require.GreaterOrEqual(t, gateStart, 0, "未找到 rowFilterRunCommand 闸门实现")
	gateBody := rewriteSource[gateStart:]
	gateEnd := strings.Index(gateBody[1:], "\nfunc ")
	if gateEnd >= 0 {
		gateBody = gateBody[:gateEnd+1]
	}
	assert.Contains(t, gateBody, "rewriteRowFilteredFindCommand(cmd, rowFilters)")
	assert.Contains(t, gateBody, "m.assertNoRowFilterUnsafePayload(ctx, conn, command)")
	assert.Contains(t, rewriteSource, `bson.D{{Key: "$and", Value: parts}}`)
	assert.Contains(t, rewriteSource, `bson.D{{Key: "$match", Value: combined}}`)
}
