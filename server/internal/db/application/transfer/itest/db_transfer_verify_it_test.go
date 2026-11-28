package itest

// 数据校验真实链路集成测试：VerifyTable对真实库做count比对与头/尾抽样内容比对。
//
// 运行方式：cd server && go test -tags it -count=1 -v ./internal/db/application/
//
// 注意：dbm.Conn对相同连接信息复用同一连接池，故制造"目标与源存在差异"的场景
// 必须使用两个不同数据库（mysql源 + pg目标）。

import (
	"bytes"
	"context"
	"fmt"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/transfer"
	"mayfly-go/internal/db/dbm/export"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func TestITVerifyNameCase(t *testing.T) {
	conn := verifyPgConn(t)
	defer conn.Close()
	const source = "IT_Verify_Case"
	_, err := conn.Exec(`CREATE TABLE "IT_Verify_Case" ("ID" int PRIMARY KEY, "Amount" numeric(20,6))`)
	require.NoError(t, err)
	_, err = conn.Exec(`INSERT INTO "IT_Verify_Case" VALUES (1,1.500000),(2,900719925474.100000)`)
	require.NoError(t, err)
	var script bytes.Buffer
	require.NoError(t, transfer.DumpDbScript(context.Background(), conn, &dto.DumpDb{
		Tables: []string{source}, DumpDDL: true, DumpData: true, NameCase: export.NameCaseLower, Writer: &script,
	}))
	app := &transfer.DbTransferAppImpl{}
	require.NoError(t, app.ImportDumpStream(context.Background(), 0, conn, &script))
	res := app.VerifyTableWithNameCase(context.Background(), conn, conn, source, export.NameCaseLower)
	require.Empty(t, res.Err)
	require.Empty(t, res.SampleErr)
	assert.True(t, res.CountMatch)
	assert.Equal(t, 2, res.Sampled)
	assert.Empty(t, res.MismatchPk)

	_, err = conn.Exec(`CREATE TABLE "IT_Generated_Case" ("Amount" int, "Total" int GENERATED ALWAYS AS ("Amount" * 2) STORED)`)
	require.NoError(t, err)
	script.Reset()
	err = transfer.DumpDbScript(context.Background(), conn, &dto.DumpDb{
		Tables: []string{"IT_Generated_Case"}, DumpDDL: true, NameCase: export.NameCaseUpper, Writer: &script,
	})
	require.ErrorContains(t, err, "generated column")
	assert.NotContains(t, script.String(), "DROP TABLE", "不支持的组合必须在输出破坏性 DDL 前失败")
}

const verifyItTable = "it_verify_src"

func verifyMysqlConn(t *testing.T) *dbi.DbConn {
	return transferTestConn(t, &dbi.DbInfo{Type: "mysql", Host: "127.0.0.1", Port: 3306, Username: "root", Password: "111049", Database: "mayfly_dbm_it"})
}

func verifyPgConn(t *testing.T) *dbi.DbConn {
	return transferTestConn(t, &dbi.DbInfo{Type: "postgres", Host: "127.0.0.1", Port: 5432, Username: "postgres", Password: "postgres", Database: "mayfly_pg_it"})
}

// setupVerifyPair 在mysql源与pg目标建同名表并各插入n行
func setupVerifyPair(t *testing.T, n int) (srcConn, tgtConn *dbi.DbConn) {
	t.Helper()
	srcConn = verifyMysqlConn(t)
	tgtConn = verifyPgConn(t)

	require.NoError(t, (&transfer.DbTransferAppImpl{}).ImportDumpStream(context.Background(), 0, srcConn,
		strings.NewReader(buildDumpScript(srcConn.GetDialect().Quoter().Quote, verifyItTable, n))))
	require.NoError(t, (&transfer.DbTransferAppImpl{}).ImportDumpStream(context.Background(), 0, tgtConn,
		strings.NewReader(buildDumpScript(tgtConn.GetDialect().Quoter().Quote, verifyItTable, n))))
	return srcConn, tgtConn
}

// TestITVerifyTable_AllMatch 数据一致 → count匹配且抽样无差异（mysql→pg跨方言）
func TestITVerifyTable_AllMatch(t *testing.T) {
	srcConn, tgtConn := setupVerifyPair(t, 600)
	defer srcConn.Close()
	defer tgtConn.Close()

	res := (&transfer.DbTransferAppImpl{}).VerifyTable(context.Background(), srcConn, tgtConn, verifyItTable)
	require.Empty(t, res.Err)
	assert.True(t, res.CountMatch)
	assert.Equal(t, int64(600), res.SrcCount)
	assert.Equal(t, int64(600), res.TargetCount)
	assert.Greater(t, res.Sampled, 0)
	assert.Empty(t, res.MismatchPk, "跨方言等值行经规范化后不应误报差异")
}

// TestITVerifyTable_CountMismatch 目标删一行+改一个值 → count不一致且mismatchPk命中
func TestITVerifyTable_CountMismatch(t *testing.T) {
	srcConn, tgtConn := setupVerifyPair(t, 600)
	defer srcConn.Close()
	defer tgtConn.Close()

	quote := tgtConn.GetDialect().Quoter().Quote
	// 删除id=1行（头部抽样覆盖）+ 篡改id=599的val（尾部抽样覆盖，头部300行不含）
	_, err := tgtConn.Exec(fmt.Sprintf("DELETE FROM %s WHERE id = 1", quote(verifyItTable)))
	require.NoError(t, err)
	_, err = tgtConn.Exec(fmt.Sprintf("UPDATE %s SET val = 'tampered' WHERE id = 599", quote(verifyItTable)))
	require.NoError(t, err)

	res := (&transfer.DbTransferAppImpl{}).VerifyTable(context.Background(), srcConn, tgtConn, verifyItTable)
	require.Empty(t, res.Err)
	assert.False(t, res.CountMatch, "删除一行后count应不一致")
	assert.Equal(t, int64(600), res.SrcCount)
	assert.Equal(t, int64(599), res.TargetCount)
	assert.Contains(t, res.MismatchPk, "1", "被删行应被头部抽样检出")
	assert.Contains(t, res.MismatchPk, "599", "被篡改行应被尾部抽样检出")
}

// TestITVerifyTable_NoPkTable 无主键表 → count比对照常、内容抽样跳过并记录原因
func TestITVerifyTable_NoPkTable(t *testing.T) {
	conn := verifyPgConn(t)
	defer conn.Close()
	quote := conn.GetDialect().Quoter().Quote

	table := "it_verify_nopk"
	_, err := conn.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s", quote(table)))
	require.NoError(t, err)
	_, err = conn.Exec(fmt.Sprintf("CREATE TABLE %s (code varchar(32), val varchar(32))", quote(table)))
	require.NoError(t, err)
	_, err = conn.Exec(fmt.Sprintf("INSERT INTO %s VALUES ('c1', 'v1'), ('c2', 'v2')", quote(table)))
	require.NoError(t, err)

	res := (&transfer.DbTransferAppImpl{}).VerifyTable(context.Background(), conn, conn, table)
	require.Empty(t, res.Err)
	assert.True(t, res.CountMatch)
	assert.Equal(t, int64(2), res.SrcCount)
	assert.Empty(t, res.MismatchPk)
	assert.NotEmpty(t, res.SampleErr, "无主键应记录抽样跳过原因")
}

// TestITVerifyTable_TargetMissingColumn 目标表缺列时必须判为不匹配并点名缺列。
//
// 缺陷现场：比对只取两侧的公共列，目标缺列会被静默跳过——行数一致、抽样全对，
// 报告显示「一致」，而迁移实际丢了一整列数据。只能在真库上造出「行数相同、列不同」才测得出来。
func TestITVerifyTable_TargetMissingColumn(t *testing.T) {
	srcConn, tgtConn := setupVerifyPair(t, 3)
	defer srcConn.Close()
	defer tgtConn.Close()

	quote := tgtConn.GetDialect().Quoter().Quote
	_, err := tgtConn.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN val", quote(verifyItTable)))
	require.NoError(t, err)

	res := (&transfer.DbTransferAppImpl{}).VerifyTable(context.Background(), srcConn, tgtConn, verifyItTable)
	require.NotEmpty(t, res.Err, "目标缺列不得因为行数一致就判成匹配")
	assert.Contains(t, res.Err, "missing columns")
	assert.Contains(t, res.Err, "val", "错因必须点名缺失的列，否则用户无从修复")
	assert.False(t, res.CountMatch, "缺列属不匹配，不能给出 count 匹配结论")
}
