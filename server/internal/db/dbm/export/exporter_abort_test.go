package export

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

// abortProbeConsumer 用于验证编排器的 Abort 兜底接线：SupportsScript 为 true 时会先写头部注释，
// 配合失败的 writer 能在访问数据库元数据之前就让 Export 返回错误
type abortProbeConsumer struct {
	aborted int
}

func (c *abortProbeConsumer) Format() string        { return "probe" }
func (c *abortProbeConsumer) SupportsScript() bool  { return true }
func (c *abortProbeConsumer) Name() string          { return "Probe" }
func (c *abortProbeConsumer) ContentType() string   { return "application/octet-stream" }
func (c *abortProbeConsumer) FileExtension() string { return ".probe" }
func (c *abortProbeConsumer) Begin(io.Writer, string, []dbi.Column, *Settings) error {
	return nil
}
func (c *abortProbeConsumer) ConsumeBatch(io.Writer, string, []dbi.Column, [][]any, dbi.DumpTxnWrapper, dbi.SQLGenerator, *Settings) error {
	return nil
}
func (c *abortProbeConsumer) End(io.Writer, string, *Settings) error { return nil }
func (c *abortProbeConsumer) Finish(io.Writer, *Settings) error      { return nil }
func (c *abortProbeConsumer) Abort()                                 { c.aborted++ }

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

// TestExportAbortsConsumerOnFailure 导出中途失败时 Finish 不会被调用，
// 实现了 Aborter 的格式层必须收到 Abort，否则 Excel 等持有临时文件的消费者会泄漏资源
func TestExportAbortsConsumerOnFailure(t *testing.T) {
	consumer := &abortProbeConsumer{}
	exporter := NewExporter(&dbi.DbConn{Info: &dbi.DbInfo{Type: "mysql"}}, consumer, DefaultSettings("probe"), failingWriter{})

	err := exporter.Export(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write failed")
	assert.Equal(t, 1, consumer.aborted, "失败路径必须调用 Abort 释放格式层资源")
}
