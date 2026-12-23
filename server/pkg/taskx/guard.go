package taskx

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/rediscli"
	"mayfly-go/pkg/utils/stringx"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// runGuardKeyPrefix Redis 分布式锁 key 前缀
	runGuardKeyPrefix = "mayfly:run-guard:"

	runGuardStopKeyPrefix = "mayfly:run-stop:"

	runGuardStopMarkerTTL = 5 * time.Minute

	// runGuardLockDuration 分布式锁 TTL。IsCurrentRun 每次检查都会按 runId 原子续租，
	// 因此它同时是“最长无检查点租约”与故障自愈上限，而不是任务总时长上限。
	runGuardLockDuration = 2 * time.Hour

	// runGuardStopWaitTimeout 等待执行体退出的默认上限；runGuardStopPollInterval 轮询运行态间隔
	runGuardStopWaitTimeout  = 10 * time.Second
	runGuardStopPollInterval = 50 * time.Millisecond
)

type runLease struct {
	runId       string
	distributed bool
}

// RunGuard 任务运行态原子守卫，支持多实例部署。
//
// 两条正交通道：
//   - 归属：Redis 锁值 = runId；IsCurrentRun 每次都以 Redis 当前值为准并原子续租。
//   - 停止：Redis 标记值 = runId；RequestStop/IsStopRequested/ClearStopRequest 都按 runId 比较，
//     旧 run 不能清掉新 run 的停止意图。
//
// Redis 未配置时退化为进程内互斥；Redis 已配置但不可达时，读取/写入裁决返回 error，
// 消费方必须 fail-closed（停止写入、拒绝删除），不能把“无法确认”当成“无人运行”。
type RunGuard[T comparable] struct {
	// LockTTL 分布式锁 TTL，为零时使用默认值 runGuardLockDuration（2h）。
	LockTTL time.Duration

	mu      sync.Mutex
	held    map[T]runLease
	stopped map[T]string // taskId → 请求停止的 runId
}

// lockTTL 返回实际使用的锁 TTL。
// go-redis 将 sub-second duration 截断为 0 秒（Redis 中 0 = 永不过期），因此强制最小 1 秒。
func (g *RunGuard[T]) lockTTL() time.Duration {
	if g.LockTTL < time.Second {
		return runGuardLockDuration
	}
	return g.LockTTL
}

// Acquire 原子地标记任务为运行中。Redis 故障时返回 false（fail-closed）。
func (g *RunGuard[T]) Acquire(taskId T) bool {
	_, ok := g.AcquireWithRunId(taskId)
	return ok
}

// AcquireWithRunId 原子获取并返回本次执行唯一标识。
func (g *RunGuard[T]) AcquireWithRunId(taskId T) (string, bool) {
	g.mu.Lock()
	if g.held == nil {
		g.held = make(map[T]runLease)
	}
	if _, exists := g.held[taskId]; exists {
		g.mu.Unlock()
		return "", false
	}

	val := stringx.Rand(32)
	cli := rediscli.GetCli()
	if cli != nil {
		lockKey := fmt.Sprintf("%s%v", runGuardKeyPrefix, taskId)
		stopKey := fmt.Sprintf("%s%v", runGuardStopKeyPrefix, taskId)
		// 获取锁与清理旧停止标记必须在同一 Lua 中完成：分成两步时，RequestStop 可能在两步之间
		// 看到新锁并写入新 run 的标记，随后被 Acquire 的清理动作误删。
		script := redis.NewScript(`
			if redis.call("SET", KEYS[1], ARGV[1], "PX", ARGV[2], "NX") then
				local marker = redis.call("GET", KEYS[2])
				if marker == ARGV[1] or marker == "1" then
					redis.call("DEL", KEYS[2])
				end
				return 1
			end
			return 0
		`)
		acquired, err := script.Run(context.Background(), cli, []string{lockKey, stopKey}, val, g.lockTTL().Milliseconds()).Int64()
		if err != nil {
			g.mu.Unlock()
			logx.Errorf("[RunGuard] redis acquire failed for task %v: %v", taskId, err)
			// Lua 可能已在服务端执行但回包丢失；按 owner 尽力回收，避免把任务锁误留到 TTL。
			if _, cleanupErr := casDel(context.Background(), cli, lockKey, val); cleanupErr != nil {
				logx.Errorf("[RunGuard] redis acquire cleanup failed for task %v: %v", taskId, cleanupErr)
			}
			return "", false
		}
		if acquired == 0 {
			g.mu.Unlock()
			return "", false
		}
		g.held[taskId] = runLease{runId: val, distributed: true}
		delete(g.stopped, taskId)
		g.mu.Unlock()
		return val, true
	}

	// Redis 未配置：本地互斥即最终裁决。持有权发布与旧标记清理在同一临界区完成。
	g.held[taskId] = runLease{runId: val}
	delete(g.stopped, taskId)
	g.mu.Unlock()
	return val, true
}

// Release 释放当前进程持有的任务标记；无论任务当前是否标记为运行中均安全调用。
func (g *RunGuard[T]) Release(taskId T) {
	g.mu.Lock()
	lease, exists := g.held[taskId]
	if exists {
		delete(g.held, taskId)
	}
	g.mu.Unlock()
	if !exists {
		return
	}
	if lease.distributed {
		if cli := rediscli.GetCli(); cli != nil {
			key := fmt.Sprintf("%s%v", runGuardKeyPrefix, taskId)
			if _, err := casDel(context.Background(), cli, key, lease.runId); err != nil {
				logx.Errorf("[RunGuard] redis release failed for task %v: %v", taskId, err)
			}
		}
	}
}

// ReleaseWithRunId 仅当当前持有的 runId 与传入一致时才释放，避免旧 run 误删新持有者的锁。
func (g *RunGuard[T]) ReleaseWithRunId(taskId T, runId string) bool {
	g.mu.Lock()
	lease, exists := g.held[taskId]
	if !exists || lease.runId != runId {
		g.mu.Unlock()
		return false
	}
	delete(g.held, taskId)
	g.mu.Unlock()

	if lease.distributed {
		if cli := rediscli.GetCli(); cli != nil {
			key := fmt.Sprintf("%s%v", runGuardKeyPrefix, taskId)
			if _, err := casDel(context.Background(), cli, key, runId); err != nil {
				logx.Errorf("[RunGuard] redis release failed for task %v: %v", taskId, err)
			}
		}
	}
	return true
}

// CurrentRunId 返回当前持有任务锁的 runId。
// found=false 且 err=nil 表示确实无人持有；err!=nil 表示无法确认，调用方不得按“无人持有”处理。
func (g *RunGuard[T]) CurrentRunId(taskId T) (string, bool, error) {
	g.mu.Lock()
	lease, local := g.held[taskId]
	g.mu.Unlock()
	if local && !lease.distributed {
		return lease.runId, true, nil
	}

	cli := rediscli.GetCli()
	if cli == nil {
		if local {
			return "", false, errors.New("redis client unavailable for distributed run guard")
		}
		return "", false, nil
	}
	key := fmt.Sprintf("%s%v", runGuardKeyPrefix, taskId)
	val, err := cli.Get(context.Background(), key).Result()
	if errors.Is(err, redis.Nil) {
		if local {
			g.mu.Lock()
			if current, ok := g.held[taskId]; ok && current.runId == lease.runId {
				delete(g.held, taskId)
			}
			g.mu.Unlock()
		}
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, val != "", nil
}

// IsCurrentRun 判断 runId 是否仍为当前持有者，并在匹配时原子续租。
// 返回 error 表示 Redis 无法确认，消费方必须中止本次写入，不能继续提交。
func (g *RunGuard[T]) IsCurrentRun(taskId T, runId string) (bool, error) {
	if runId == "" {
		return false, nil
	}
	g.mu.Lock()
	lease, local := g.held[taskId]
	g.mu.Unlock()
	if local && lease.runId != runId {
		return false, nil
	}
	if local && !lease.distributed {
		return true, nil
	}

	cli := rediscli.GetCli()
	if cli == nil {
		if local {
			return false, errors.New("redis client unavailable for distributed run guard")
		}
		return false, nil
	}
	key := fmt.Sprintf("%s%v", runGuardKeyPrefix, taskId)
	script := redis.NewScript(`
		local current = redis.call("GET", KEYS[1])
		if current == ARGV[1] then
			redis.call("PEXPIRE", KEYS[1], ARGV[2])
			return 1
		end
		return 0
	`)
	matched, err := script.Run(context.Background(), cli, []string{key}, runId, g.lockTTL().Milliseconds()).Int64()
	if err != nil {
		return false, err
	}
	if matched == 0 {
		g.mu.Lock()
		if current, ok := g.held[taskId]; ok && current.runId == runId {
			delete(g.held, taskId)
		}
		g.mu.Unlock()
		return false, nil
	}
	return true, nil
}

// RequestStop 请求停止当前 run。只表达意图，绝不释放互斥锁。
// 停止标记通过 Lua 比较锁值后写入，避免旧 run 在新 run 接管后覆盖其停止标记。
func (g *RunGuard[T]) RequestStop(taskId T) error {
	for attempt := 0; attempt < 2; attempt++ {
		runId, found, err := g.CurrentRunId(taskId)
		if err != nil {
			return err
		}
		if !found {
			return nil
		}

		cli := rediscli.GetCli()
		if cli == nil {
			g.rememberStop(taskId, runId)
			return nil
		}
		lockKey := fmt.Sprintf("%s%v", runGuardKeyPrefix, taskId)
		stopKey := fmt.Sprintf("%s%v", runGuardStopKeyPrefix, taskId)
		script := redis.NewScript(`
			if redis.call("GET", KEYS[1]) == ARGV[1] then
				redis.call("SET", KEYS[2], ARGV[1], "PX", ARGV[2])
				return 1
			end
			return 0
		`)
		set, err := script.Run(context.Background(), cli, []string{lockKey, stopKey}, runId, runGuardStopMarkerTTL.Milliseconds()).Int64()
		if err != nil {
			return err
		}
		if set == 1 {
			g.rememberStop(taskId, runId)
			return nil
		}
		// 锁在读取与写入之间接管：重读一次，确保停止的是当前 run。
	}
	return errors.New("run changed while requesting stop")
}

func (g *RunGuard[T]) rememberStop(taskId T, runId string) {
	g.mu.Lock()
	if g.stopped == nil {
		g.stopped = make(map[T]string)
	}
	g.stopped[taskId] = runId
	g.mu.Unlock()
}

// IsStopRequested 判断指定 run 是否收到停止意图。
// Redis 故障返回 error；分布式持有者必须按“停止写入”处理，不能把故障当成“未停止”。
func (g *RunGuard[T]) IsStopRequested(taskId T, runId string) (bool, error) {
	if runId == "" {
		return false, nil
	}
	g.mu.Lock()
	stopped := g.stopped[taskId] == runId
	lease, local := g.held[taskId]
	g.mu.Unlock()
	if stopped {
		return true, nil
	}

	cli := rediscli.GetCli()
	if cli == nil {
		if local && lease.distributed {
			return false, errors.New("redis client unavailable for distributed run guard")
		}
		return false, nil
	}
	key := fmt.Sprintf("%s%v", runGuardStopKeyPrefix, taskId)
	marker, err := cli.Get(context.Background(), key).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// "1" 是升级前遗留标记：按停止处理，避免升级过程中漏停；新一轮 Acquire 会清掉它。
	return marker == runId || marker == "1", nil
}

// ClearStopRequest 只清除属于指定 run 的停止标记；旧 run 不得清掉新 run 的意图。
func (g *RunGuard[T]) ClearStopRequest(taskId T, runId string) error {
	g.mu.Lock()
	if current := g.stopped[taskId]; current == "" || current == runId {
		delete(g.stopped, taskId)
	}
	g.mu.Unlock()

	cli := rediscli.GetCli()
	if cli == nil {
		return nil
	}
	stopKey := fmt.Sprintf("%s%v", runGuardStopKeyPrefix, taskId)
	script := redis.NewScript(`
		local current = redis.call("GET", KEYS[1])
		if current == ARGV[1] or current == "1" then
			redis.call("DEL", KEYS[1])
			return 1
		end
		return 0
	`)
	_, err := script.Run(context.Background(), cli, []string{stopKey}, runId).Result()
	return err
}

// IsRunning 判断任务是否处于运行中。Redis 故障返回 error，调用方不得据此删除任务或放行新写入。
func (g *RunGuard[T]) IsRunning(taskId T) (bool, error) {
	_, found, err := g.CurrentRunId(taskId)
	return found, err
}

// RequestStopAndWait 请求停止并等待执行体退出（运行态释放），最长等待 runGuardStopWaitTimeout。
//
// 停止信号与互斥锁是两个通道：RequestStop 只表达「请停下」，真正停下的是执行体在
// 批次边界读到停止标记后自行退出并释放锁。这里等待锁被释放，避免旧执行还在写库时
// 任务已被删除。taskLabel 用于错误消息中的任务类别标识（如 "data sync task"）。
func (g *RunGuard[T]) RequestStopAndWait(ctx context.Context, taskId T, taskLabel string) error {
	if err := g.RequestStop(taskId); err != nil {
		return fmt.Errorf("request stop for %s [%v] failed: %w", taskLabel, taskId, err)
	}
	deadline := time.NewTimer(runGuardStopWaitTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(runGuardStopPollInterval)
	defer ticker.Stop()
	for {
		running, err := g.IsRunning(taskId)
		if err != nil {
			return fmt.Errorf("cannot confirm %s [%v] stopped: %w", taskLabel, taskId, err)
		}
		if !running {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errorx.NewBizf("%s [%v] did not stop in time", taskLabel, taskId)
		case <-ticker.C:
		}
	}
}

func casDel(ctx context.Context, cli *redis.Client, key, expected string) (bool, error) {
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		end
		return 0
	`)
	deleted, err := script.Run(ctx, cli, []string{key}, expected).Int64()
	return deleted > 0, err
}
