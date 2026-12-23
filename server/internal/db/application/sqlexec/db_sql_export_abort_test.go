package sqlexec

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/export"
)

// exportAbortProbeConsumer 记录失败/成功路径上编排器是否调用 Abort：
// 真实格式（xlsx）的 Abort 清理临时文件难以在单测里观测，用探针格式钉住接线本身
type exportAbortProbeConsumer struct {
	failConsume error
	aborted     int
	finished    int
}

func (c *exportAbortProbeConsumer) Format() string        { return "probe" }
func (c *exportAbortProbeConsumer) SupportsScript() bool  { return false }
func (c *exportAbortProbeConsumer) Name() string          { return "Probe" }
func (c *exportAbortProbeConsumer) ContentType() string   { return "application/octet-stream" }
func (c *exportAbortProbeConsumer) FileExtension() string { return ".probe" }
func (c *exportAbortProbeConsumer) Begin(io.Writer, string, []dbi.Column, *export.Settings) error {
	return nil
}
func (c *exportAbortProbeConsumer) ConsumeBatch(io.Writer, string, []dbi.Column, [][]any, dbi.DumpTxnWrapper, dbi.SQLGenerator, *export.Settings) error {
	return c.failConsume
}
func (c *exportAbortProbeConsumer) End(io.Writer, string, *export.Settings) error { return nil }
func (c *exportAbortProbeConsumer) Finish(io.Writer, *export.Settings) error {
	c.finished++
	return nil
}
func (c *exportAbortProbeConsumer) Abort() { c.aborted++ }

// newExportUnitSQLiteConn 建一份单测用的临时 sqlite 连接（导出链路只读校验需要真实方言与行遍历）
func newExportUnitSQLiteConn(t *testing.T) *dbi.DbConn {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export_abort.sqlite")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	conn, err := dbm.Conn(context.Background(), &dbi.DbInfo{Type: "sqlite", Host: path, Database: "main"})
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close sqlite conn failed: %s", err.Error())
		}
	})
	return conn
}

// TestExportQueryAbortsConsumerOnFailure 查询导出中途失败时必须调用 Abort（xlsx 临时文件靠它释放）；
// 同时钉住成功路径不调用 Abort：忘了标记 finished 会让正常导出也被清理
func TestExportQueryAbortsConsumerOnFailure(t *testing.T) {
	conn := newExportUnitSQLiteConn(t)
	app := &DbSQLExecAppImpl{flowProcdefApp: fakeProcdefReader{}}

	consumeErr := errors.New("consume failed")
	var failProbe, okProbe *exportAbortProbeConsumer
	export.RegisterFactory("export_abort_fail_probe", func() export.Consumer {
		failProbe = &exportAbortProbeConsumer{failConsume: consumeErr}
		return failProbe
	})
	export.RegisterFactory("export_abort_ok_probe", func() export.Consumer {
		okProbe = &exportAbortProbeConsumer{}
		return okProbe
	})
	openWriter := func() (io.Writer, error) { return io.Discard, nil }

	err := exportQuery(context.Background(), app, conn, &dto.QueryExportReq{
		DbCode: "db_1", Db: "main", SQL: "SELECT 1 AS v", Format: "export_abort_fail_probe",
	}, openWriter)
	require.ErrorIs(t, err, consumeErr)
	require.NotNil(t, failProbe)
	assert.Equal(t, 1, failProbe.aborted, "中途失败必须由 Abort 兜底释放格式层资源")
	assert.Zero(t, failProbe.finished, "失败路径不得调用 Finish")

	require.NoError(t, exportQuery(context.Background(), app, conn, &dto.QueryExportReq{
		DbCode: "db_1", Db: "main", SQL: "SELECT 1 AS v", Format: "export_abort_ok_probe",
	}, openWriter))
	require.NotNil(t, okProbe)
	assert.Equal(t, 1, okProbe.finished)
	assert.Zero(t, okProbe.aborted, "Finish 成功后不得再调用 Abort")
}
