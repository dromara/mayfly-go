package sync

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFullRefreshUsesTransactionalClearAndCommitFencing 全量刷新必须先探测源，再在目标事务内 DELETE，
// 最终 fencing 通过后才 COMMIT；不得使用会隐式提交的 TRUNCATE。
func TestFullRefreshUsesTransactionalClearAndCommitFencing(t *testing.T) {
	content, err := os.ReadFile("db_data_sync_exec.go")
	require.NoError(t, err)
	source := string(content)

	probeIdx := strings.Index(source, "target table was NOT cleared")
	clearIdx := strings.Index(source, "GenDeleteAll(task.TargetTableName)")
	fenceIdx := strings.Index(source, "before full refresh commit")
	require.Greater(t, probeIdx, -1, "全量刷新缺少源可读性探针")
	require.Greater(t, clearIdx, -1, "全量刷新必须使用事务内 DELETE")
	require.Greater(t, fenceIdx, -1, "全量刷新提交前必须做最终 fencing")
	require.Less(t, probeIdx, clearIdx, "源探针必须早于目标事务内清表")
	require.Less(t, clearIdx, fenceIdx, "清表必须先于最终 fencing/提交")
	require.NotContains(t, source, "GenTruncate(task.TargetTableName)", "全量刷新不得使用隐式提交的 TRUNCATE")
}
