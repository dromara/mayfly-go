package taskx

import (
	"context"
	"fmt"
	"mayfly-go/pkg/rediscli"
	"mayfly-go/pkg/scheduler"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var ctx = context.Background()

func TestMain(m *testing.M) {
	cli := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6332"})
	if _, err := cli.Ping(ctx).Result(); err != nil {
		fmt.Println("SKIP: Redis not available at 127.0.0.1:6332")
		os.Exit(0)
	}
	rediscli.SetCli(cli)
	code := m.Run()
	for _, pattern := range []string{"mayfly:run-guard:ittest*", "mayfly:run-guard:97*", "mayfly:run-stop:*"} {
		if keys, _ := cli.Keys(ctx, pattern).Result(); len(keys) > 0 {
			cli.Del(ctx, keys...)
		}
	}
	cli.Close()
	os.Exit(code)
}

func mustRunning[T comparable](t *testing.T, g *RunGuard[T], id T) bool {
	t.Helper()
	running, err := g.IsRunning(id)
	require.NoError(t, err)
	return running
}

func mustCurrent[T comparable](t *testing.T, g *RunGuard[T], id T, runId string) bool {
	t.Helper()
	current, err := g.IsCurrentRun(id, runId)
	require.NoError(t, err)
	return current
}

func mustStop[T comparable](t *testing.T, g *RunGuard[T], id T, runId string) bool {
	t.Helper()
	stopped, err := g.IsStopRequested(id, runId)
	require.NoError(t, err)
	return stopped
}

func TestCasDel_MatchingValue(t *testing.T) {
	key := fmt.Sprintf("mayfly:lock:ittest-casdel-match-%d", time.Now().UnixNano())
	defer rediscli.GetCli().Del(ctx, key)
	require.NoError(t, rediscli.GetCli().Set(ctx, key, "abc123", 0).Err())
	assert.True(t, rediscli.CasDel(key, "abc123"))
	exists, _ := rediscli.GetCli().Exists(ctx, key).Result()
	assert.Equal(t, int64(0), exists)
}

func TestCasDel_NonMatchingValue(t *testing.T) {
	key := fmt.Sprintf("mayfly:lock:ittest-casdel-nomatch-%d", time.Now().UnixNano())
	defer rediscli.GetCli().Del(ctx, key)
	require.NoError(t, rediscli.GetCli().Set(ctx, key, "abc123", 0).Err())
	assert.False(t, rediscli.CasDel(key, "xyz789"))
	exists, _ := rediscli.GetCli().Exists(ctx, key).Result()
	assert.Equal(t, int64(1), exists)
}

func TestCasDel_NonExistentKey(t *testing.T) {
	assert.False(t, rediscli.CasDel(fmt.Sprintf("mayfly:lock:ittest-casdel-noexist-%d", time.Now().UnixNano()), "any"))
}

func TestRunGuard_Redis_AcquireReleaseCycle(t *testing.T) {
	g := &RunGuard[uint64]{}
	key := "mayfly:run-guard:42"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)

	runId, ok := g.AcquireWithRunId(42)
	require.True(t, ok)
	assert.True(t, mustRunning(t, g, 42))
	assert.True(t, mustCurrent(t, g, 42, runId))
	g.ReleaseWithRunId(42, runId)
	assert.False(t, mustRunning(t, g, 42))
	exists, _ := rediscli.GetCli().Exists(ctx, key).Result()
	assert.Equal(t, int64(0), exists)
}

func TestRunGuard_Redis_ReacquireAfterRelease(t *testing.T) {
	g := &RunGuard[string]{}
	defer rediscli.GetCli().Del(ctx, "mayfly:run-guard:task-x")
	_, ok := g.AcquireWithRunId("task-x")
	require.True(t, ok)
	g.Release("task-x")
	_, ok = g.AcquireWithRunId("task-x")
	require.True(t, ok)
	g.Release("task-x")
}

func TestRunGuard_Redis_CrossInstanceMutex(t *testing.T) {
	g1 := &RunGuard[uint64]{}
	g2 := &RunGuard[uint64]{}
	key := "mayfly:run-guard:100"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)

	runId, ok := g1.AcquireWithRunId(100)
	require.True(t, ok)
	_, ok = g2.AcquireWithRunId(100)
	assert.False(t, ok)
	assert.True(t, mustRunning(t, g2, 100))
	assert.True(t, mustCurrent(t, g2, 100, runId))
	g1.ReleaseWithRunId(100, runId)
	_, ok = g2.AcquireWithRunId(100)
	require.True(t, ok)
	g2.Release(100)
}

func TestRunGuard_Redis_ConcurrentCrossInstance(t *testing.T) {
	const workers = 64
	guards := make([]*RunGuard[uint64], workers)
	for i := range guards {
		guards[i] = &RunGuard[uint64]{}
	}
	key := "mayfly:run-guard:999"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)

	var acquired int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, ok := guards[idx].AcquireWithRunId(999); ok {
				atomic.AddInt32(&acquired, 1)
			}
		}(i)
	}
	wg.Wait()
	assert.Equal(t, int32(1), acquired)
	for _, guard := range guards {
		guard.Release(999)
	}
}

func TestRunGuard_Redis_OwnershipProtection(t *testing.T) {
	g1 := &RunGuard[string]{LockTTL: 2 * time.Second}
	g2 := &RunGuard[string]{LockTTL: 10 * time.Second}
	key := "mayfly:run-guard:owner-test"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)

	oldRun, ok := g1.AcquireWithRunId("owner-test")
	require.True(t, ok)
	time.Sleep(2500 * time.Millisecond)
	newRun, ok := g2.AcquireWithRunId("owner-test")
	require.True(t, ok)
	assert.False(t, mustCurrent(t, g1, "owner-test", oldRun), "本地 held 不得遮蔽 Redis 接管")
	g1.Release("owner-test")
	assert.True(t, mustCurrent(t, g2, "owner-test", newRun))
	g2.Release("owner-test")
}

func TestRunGuard_Redis_TTLExpiryIsNotLocalOwnership(t *testing.T) {
	g := &RunGuard[uint64]{LockTTL: 2 * time.Second}
	key := "mayfly:run-guard:777"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)
	runId, ok := g.AcquireWithRunId(777)
	require.True(t, ok)
	time.Sleep(2500 * time.Millisecond)
	assert.False(t, mustRunning(t, g, 777), "TTL 过期后本地 held 不得继续冒充持有者")
	assert.False(t, mustCurrent(t, g, 777, runId))
}

func TestRunGuard_Redis_IsCurrentRunRenewsLease(t *testing.T) {
	g := &RunGuard[string]{LockTTL: 2 * time.Second}
	key := "mayfly:run-guard:renew-test"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)
	runId, ok := g.AcquireWithRunId("renew-test")
	require.True(t, ok)
	time.Sleep(1200 * time.Millisecond)
	require.True(t, mustCurrent(t, g, "renew-test", runId))
	time.Sleep(1200 * time.Millisecond)
	assert.True(t, mustCurrent(t, g, "renew-test", runId), "检查点续租后总时长可超过初始 TTL")
	g.ReleaseWithRunId("renew-test", runId)
}

func TestRunGuard_Redis_DefaultTTL(t *testing.T) {
	g := &RunGuard[uint64]{}
	key := "mayfly:run-guard:888"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)
	_, ok := g.AcquireWithRunId(888)
	require.True(t, ok)
	ttl, _ := rediscli.GetCli().TTL(ctx, key).Result()
	assert.True(t, ttl > 119*time.Minute && ttl <= 2*time.Hour)
	g.Release(888)
}

func TestRunGuard_Redis_SubSecondTTLProtection(t *testing.T) {
	g := &RunGuard[uint64]{LockTTL: 500 * time.Millisecond}
	key := "mayfly:run-guard:666"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)
	_, ok := g.AcquireWithRunId(666)
	require.True(t, ok)
	ttl, _ := rediscli.GetCli().TTL(ctx, key).Result()
	assert.True(t, ttl > 119*time.Minute)
	g.Release(666)
}

func TestRunGuard_Redis_ReleaseIdempotent(t *testing.T) {
	g := &RunGuard[uint64]{}
	key := "mayfly:run-guard:555"
	rediscli.GetCli().Del(ctx, key)
	defer rediscli.GetCli().Del(ctx, key)
	_, ok := g.AcquireWithRunId(555)
	require.True(t, ok)
	g.Release(555)
	g.Release(555)
	g.Release(555)
	exists, _ := rediscli.GetCli().Exists(ctx, key).Result()
	assert.Equal(t, int64(0), exists)
}

func TestRunGuard_Redis_TaskIsolation(t *testing.T) {
	g := &RunGuard[string]{}
	defer rediscli.GetCli().Del(ctx, "mayfly:run-guard:iso-A", "mayfly:run-guard:iso-B")
	_, ok := g.AcquireWithRunId("iso-A")
	require.True(t, ok)
	_, ok = g.AcquireWithRunId("iso-B")
	require.True(t, ok)
	g.Release("iso-A")
	assert.False(t, mustRunning(t, g, "iso-A"))
	assert.True(t, mustRunning(t, g, "iso-B"))
	g.Release("iso-B")
}

func TestRunGuard_Redis_LocalOnlyWhenRedisUnavailable(t *testing.T) {
	g := &RunGuard[uint64]{}
	cli := rediscli.GetCli()
	rediscli.SetCli(nil)
	defer rediscli.SetCli(cli)
	runId, ok := g.AcquireWithRunId(12345)
	require.True(t, ok)
	assert.True(t, mustRunning(t, g, 12345))
	_, ok = g.AcquireWithRunId(12345)
	assert.False(t, ok)
	require.NoError(t, g.RequestStop(12345))
	assert.True(t, mustStop(t, g, 12345, runId))
	g.ReleaseWithRunId(12345, runId)
	assert.False(t, mustRunning(t, g, 12345))
}

func TestRunGuard_Redis_LocalToRedisTransition(t *testing.T) {
	g := &RunGuard[uint64]{}
	cli := rediscli.GetCli()
	rediscli.SetCli(nil)
	runId, ok := g.AcquireWithRunId(11111)
	require.True(t, ok)
	rediscli.SetCli(cli)
	assert.True(t, mustRunning(t, g, 11111), "本地模式取得的锁不因 Redis 恢复而失效")
	_, ok = g.AcquireWithRunId(11111)
	assert.False(t, ok)
	g.ReleaseWithRunId(11111, runId)
	assert.False(t, mustRunning(t, g, 11111))
}

func TestRunGuard_Redis_FailureIsNotAbsence(t *testing.T) {
	const taskId uint64 = 96999
	good := rediscli.GetCli()
	g := &RunGuard[uint64]{}
	key := fmt.Sprintf("mayfly:run-guard:%d", taskId)
	good.Del(ctx, key)
	defer good.Del(ctx, key)
	runId, ok := g.AcquireWithRunId(taskId)
	require.True(t, ok)

	bad := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: 0})
	defer bad.Close()
	rediscli.SetCli(bad)
	_, err := g.IsRunning(taskId)
	require.Error(t, err, "Redis 故障不得返回“无人运行”")
	_, err = g.IsCurrentRun(taskId, runId)
	require.Error(t, err)
	_, err = g.IsStopRequested(taskId, runId)
	require.Error(t, err)
	require.Error(t, g.RequestStop(taskId))
	rediscli.SetCli(good)
	good.Del(ctx, key)
}

func TestRunGuard_RequestStop_CrossInstanceVisible(t *testing.T) {
	const taskId uint64 = 97001
	holder := &RunGuard[uint64]{}
	observer := &RunGuard[uint64]{}
	runId, ok := holder.AcquireWithRunId(taskId)
	require.True(t, ok)
	t.Cleanup(func() { holder.ReleaseWithRunId(taskId, runId) })
	require.NoError(t, observer.RequestStop(taskId))
	assert.True(t, mustStop(t, holder, taskId, runId))
	assert.True(t, mustCurrent(t, holder, taskId, runId), "停止只表达意图，不得顺手放锁")
	assert.True(t, mustCurrent(t, observer, taskId, runId))
}

type lockTakeoverHook struct {
	raw     *redis.Client
	key     string
	changes atomic.Int32
}

func (h *lockTakeoverHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h *lockTakeoverHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func (h *lockTakeoverHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "eval" || cmd.Name() == "evalsha" {
			value := fmt.Sprintf("takeover-%d", h.changes.Add(1))
			if err := h.raw.Set(ctx, h.key, value, time.Minute).Err(); err != nil {
				return err
			}
		}
		return next(ctx, cmd)
	}
}

func TestRunGuard_RequestStopReturnsErrorWhenOwnershipKeepsChanging(t *testing.T) {
	const taskId uint64 = 97006
	good := rediscli.GetCli()
	guard := &RunGuard[uint64]{}
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)
	t.Cleanup(func() {
		guard.ReleaseWithRunId(taskId, runId)
		good.Del(ctx, fmt.Sprintf("mayfly:run-guard:%d", taskId), fmt.Sprintf("mayfly:run-stop:%d", taskId))
	})

	key := fmt.Sprintf("mayfly:run-guard:%d", taskId)
	raw := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6332"})
	defer raw.Close()
	hooked := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6332"})
	defer hooked.Close()
	hooked.AddHook(&lockTakeoverHook{raw: raw, key: key})
	rediscli.SetCli(hooked)
	err := guard.RequestStop(taskId)
	rediscli.SetCli(good)

	require.Error(t, err, "两次 CAS 都未能停止当前 run 时不得返回成功")
	assert.Contains(t, err.Error(), "run changed")
	stopped, stopErr := guard.IsStopRequested(taskId, runId)
	require.NoError(t, stopErr)
	assert.False(t, stopped, "失败的停止请求不得留下本地假停止标记")
}

func TestRunGuard_RequestStop_LocalHolderFastPath(t *testing.T) {
	const taskId uint64 = 97002
	guard := &RunGuard[uint64]{}
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)
	require.NoError(t, guard.RequestStop(taskId))
	assert.True(t, mustCurrent(t, guard, taskId, runId))
	assert.True(t, mustStop(t, guard, taskId, runId))
	guard.ReleaseWithRunId(taskId, runId)
	require.NoError(t, guard.ClearStopRequest(taskId, runId))
}

func TestRunGuard_AcquireClearsStaleMarker(t *testing.T) {
	const taskId uint64 = 97003
	guard := &RunGuard[uint64]{}
	stopKey := "mayfly:run-stop:97003"
	rediscli.GetCli().Set(ctx, stopKey, "1", 5*time.Minute)
	defer rediscli.GetCli().Del(ctx, stopKey)
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)
	t.Cleanup(func() { guard.ReleaseWithRunId(taskId, runId) })
	assert.False(t, mustStop(t, guard, taskId, runId), "Acquire 必须清 stale 停止标记")
}

func TestRunGuard_OldRunCannotClearNewRunStop(t *testing.T) {
	const taskId uint64 = 97005
	oldGuard := &RunGuard[uint64]{}
	oldRun, ok := oldGuard.AcquireWithRunId(taskId)
	require.True(t, ok)
	require.NoError(t, oldGuard.RequestStop(taskId))
	oldGuard.ReleaseWithRunId(taskId, oldRun)

	newGuard := &RunGuard[uint64]{}
	newRun, ok := newGuard.AcquireWithRunId(taskId)
	require.True(t, ok)
	t.Cleanup(func() { newGuard.ReleaseWithRunId(taskId, newRun) })
	require.NoError(t, (&RunGuard[uint64]{}).RequestStop(taskId))
	require.True(t, mustStop(t, newGuard, taskId, newRun))

	require.NoError(t, oldGuard.ClearStopRequest(taskId, oldRun))
	assert.True(t, mustStop(t, newGuard, taskId, newRun), "旧 run 清理不得删掉新 run 的停止意图")
}

func TestRunGuard_ClearStopRequest_Idempotent(t *testing.T) {
	const taskId uint64 = 97004
	guard := &RunGuard[uint64]{}
	runId, ok := guard.AcquireWithRunId(taskId)
	require.True(t, ok)
	t.Cleanup(func() { guard.ReleaseWithRunId(taskId, runId) })
	require.NoError(t, guard.ClearStopRequest(taskId, runId))
	require.NoError(t, guard.RequestStop(taskId))
	require.NoError(t, guard.ClearStopRequest(taskId, runId))
	assert.False(t, mustStop(t, guard, taskId, runId))
	require.NoError(t, guard.ClearStopRequest(taskId, runId))
}

func TestBindCronTask_RebindReplacesCallback(t *testing.T) {
	key := "taskx_test_rebind"
	defer UnbindCronTask(key)
	var counter1, counter2 int32
	done1, done2 := make(chan struct{}, 1), make(chan struct{}, 1)
	require.NoError(t, BindCronTask(key, "@every 100ms", true, func() {
		atomic.AddInt32(&counter1, 1)
		select {
		case done1 <- struct{}{}:
		default:
		}
	}))
	require.True(t, scheduler.ExistKey(key))
	<-done1
	require.NoError(t, BindCronTask(key, "@every 100ms", true, func() {
		atomic.AddInt32(&counter2, 1)
		select {
		case done2 <- struct{}{}:
		default:
		}
	}))
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("重新绑定后新回调未触发")
	}
	time.Sleep(300 * time.Millisecond)
	assert.Equal(t, atomic.LoadInt32(&counter1), int32(1))
	assert.Greater(t, atomic.LoadInt32(&counter2), int32(0))
}
