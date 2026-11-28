package taskx

import (
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/pkg/rediscli"
)

// TestRequestStopWorksWithoutRedis 无 Redis（单实例部署）时停止也必须生效。
//
// 这是 P0 修复（RequestStop 不再 Release）引出的回归：旧实现靠 Release 清本地 held
// 让执行侧"看起来被抢占"，去掉 Release 后若停止只写 Redis，单实例场景就彻底停不下来。
// 现在停止意图同时记在进程内 map 里。
func TestRequestStopWorksWithoutRedis(t *testing.T) {
	prev := rediscli.GetCli()
	rediscli.SetCli(nil)
	t.Cleanup(func() { rediscli.SetCli(prev) })

	const taskId uint64 = 97999
	guard := &RunGuard[uint64]{}
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)

	require.NoError(t, guard.RequestStop(taskId))
	stopped, err := guard.IsStopRequested(taskId, runId)
	require.NoError(t, err)
	require.True(t, stopped, "无 Redis 时停止必须仍然生效（本地标记）")

	require.NoError(t, guard.ClearStopRequest(taskId, runId))
	stopped, err = guard.IsStopRequested(taskId, runId)
	require.NoError(t, err)
	require.False(t, stopped, "清理后本地标记也必须消失")
	guard.ReleaseWithRunId(taskId, runId)
}

func TestAcquireClearsStaleLocalStopAtomically(t *testing.T) {
	prev := rediscli.GetCli()
	rediscli.SetCli(nil)
	t.Cleanup(func() { rediscli.SetCli(prev) })

	const taskId uint64 = 97997
	guard := &RunGuard[uint64]{stopped: map[uint64]string{taskId: "old-run"}}
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)
	stopped, err := guard.IsStopRequested(taskId, runId)
	require.NoError(t, err)
	require.False(t, stopped, "新一轮获取必须清除旧 run 的本地停止标记")
	guard.ReleaseWithRunId(taskId, runId)
}

// TestRequestStopKeepsLockWithoutRedis 停止不释放互斥（与 P0 修复一致）。
func TestRequestStopKeepsLockWithoutRedis(t *testing.T) {
	prev := rediscli.GetCli()
	rediscli.SetCli(nil)
	t.Cleanup(func() { rediscli.SetCli(prev) })

	const taskId uint64 = 97998
	guard := &RunGuard[uint64]{}
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)

	require.NoError(t, guard.RequestStop(taskId))
	current, err := guard.IsCurrentRun(taskId, runId)
	require.NoError(t, err)
	require.True(t, current, "停止不得顺手放锁（否则新旧执行并发写同一表）")
	stopped, err := guard.IsStopRequested(taskId, runId)
	require.NoError(t, err)
	require.True(t, stopped)

	guard.ReleaseWithRunId(taskId, runId)
}
