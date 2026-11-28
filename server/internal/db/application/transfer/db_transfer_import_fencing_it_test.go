//go:build it

package transfer

// ImportDumpStream 的提交前 fencing：停止发生在批内语句执行期间时，尾批也必须回滚。

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
)

type importFenceReader struct {
	chunks  []string
	index   int
	onChunk func(int)
}

func (r *importFenceReader) Read(p []byte) (int, error) {
	if r.index >= len(r.chunks) {
		return 0, io.EOF
	}
	idx := r.index
	n := copy(p, r.chunks[idx])
	r.index++
	if r.onChunk != nil {
		r.onChunk(idx)
	}
	return n, nil
}

func TestITImportDumpStreamStopsBeforeTailCommit(t *testing.T) {
	conn, err := dbm.Conn(context.Background(), &dbi.DbInfo{
		Type: "postgres", Host: "127.0.0.1", Port: 5432, Username: "postgres", Password: "postgres", Database: "mayfly_pg_it",
	})
	require.NoError(t, err)
	defer conn.Close()
	quote := conn.GetDialect().Quoter().QuoteIdent
	table := fmt.Sprintf("it_import_fence_%d", time.Now().UnixNano())
	_, err = conn.Exec(fmt.Sprintf("CREATE TABLE %s (id int PRIMARY KEY)", quote(table)))
	require.NoError(t, err)
	defer conn.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s", quote(table)))

	app := &DbTransferAppImpl{}
	const taskId uint64 = 97881
	runId, ok := app.runGuard.AcquireWithRunId(taskId)
	require.True(t, ok)
	defer app.runGuard.ReleaseWithRunId(taskId, runId)
	defer app.runGuard.ClearStopRequest(taskId, runId)
	ctx := withTransferRun(context.Background(), taskId, runId)

	reader := &importFenceReader{chunks: []string{
		fmt.Sprintf("INSERT INTO %s VALUES (1);", quote(table)),
		fmt.Sprintf("INSERT INTO %s VALUES (2);", quote(table)),
	}}
	reader.onChunk = func(idx int) {
		if idx == 1 {
			require.NoError(t, app.runGuard.RequestStop(taskId))
		}
	}

	err = app.ImportDumpStream(ctx, 0, conn, reader)
	require.Error(t, err)
	require.Contains(t, err.Error(), "transfer stopped")
	_, rows, queryErr := conn.Query(fmt.Sprintf("SELECT COUNT(*) AS cnt FROM %s", quote(table)))
	require.NoError(t, queryErr)
	require.Len(t, rows, 1)
	require.Equal(t, int64(0), rows[0]["cnt"].(int64), "停止发生在批内时，尾批提交前必须回滚")
}
