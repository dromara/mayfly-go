package transfer

import (
	"context"
	"time"

	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
)

// 迁移任务「一次执行」的上下文标识。
//
// 迁移任务的运行态（任务状态、执行日志、分布式锁）都可能被并发执行交叉写：
// 分布式锁 TTL 到期后任务会被另一实例接管，旧执行若继续写任务状态/日志，
// 就会出现「新一轮显示成功、旧一轮把状态改成失败」的互相覆盖。
//
// 故每次执行用 AcquireWithRunId 拿到锁所有权值（runId），并把它随 ctx 传递，
// 下游的批次边界、收尾、停止检查统一按「是否仍是同一次执行」判定归属。

type transferRunKey struct{}

// transferRunInfo 一次执行的标识
type transferRunInfo struct {
	taskId uint64
	runId  string
}

// withTransferRun 把本次执行的 taskId/runId 写入 ctx
func withTransferRun(ctx context.Context, taskId uint64, runId string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, transferRunKey{}, transferRunInfo{taskId: taskId, runId: runId})
}

// transferRunFromContext 取出 ctx 中的执行标识（不存在时返回零值）
func transferRunFromContext(ctx context.Context) (uint64, string) {
	if ctx == nil {
		return 0, ""
	}
	if info, ok := ctx.Value(transferRunKey{}).(transferRunInfo); ok {
		return info.taskId, info.runId
	}
	return 0, ""
}

// transferAlive 判定本次执行是否仍然有效：
//   - ctx 未被取消；
//   - runId 仍是分布式锁的当前持有者（未被其他实例接管）；
//   - 未收到停止请求。
//
// 无执行标识的上下文（单测、非任务链路）只做 ctx 取消判定。
func (app *DbTransferAppImpl) transferAlive(ctx context.Context) bool {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return false
		}
	}
	taskId, runId := transferRunFromContext(ctx)
	if runId == "" {
		return true
	}
	current, err := app.runGuard.IsCurrentRun(taskId, runId)
	if err != nil {
		logx.ErrorfContext(ctx, "transfer task [%d] ownership check failed, stop writing: %s", taskId, err.Error())
		return false
	}
	stopped, err := app.runGuard.IsStopRequested(taskId, runId)
	if err != nil {
		logx.ErrorfContext(ctx, "transfer task [%d] stop-state check failed, stop writing: %s", taskId, err.Error())
		return false
	}
	return current && !stopped
}

// transferRunCurrent 判定本次执行是否仍可落任务终态。
//
// 只有 Redis 当前值仍等于本 runId 才允许写任务终态；「查不到」可能是 TTL 过期后
// 已被新 run 接管，也可能是旧 run 已失去锁，绝不能把空值解释为安全。Redis 故障
// 返回 error，由收尾方拒绝写任务状态。
func (app *DbTransferAppImpl) transferRunCurrent(taskId uint64, runId string) (bool, error) {
	if runId == "" {
		return true, nil
	}
	current, found, err := app.runGuard.CurrentRunId(taskId)
	if err != nil {
		return false, err
	}
	return found && current == runId, nil
}

// transferStopError 统一的「迁移被停止」错误
func transferStopError() error {
	return errorx.NewBiz("transfer stopped")
}

// withTransferStopCancel 返回一个随「停止/被接管」而取消的 ctx。
//
// 迁移的执行体（dump、批量导入）都是长耗时 IO，仅靠批次边界检查无法及时中断；
// 这里起一个轻量轮询协程，在收到停止标记或执行被接管时取消 ctx，
// 使阻塞中的 IO 尽快返回。
//
// 注意：取消本身不等于失败，最终状态仍由批次边界判定与收尾逻辑决定。
func (app *DbTransferAppImpl) withTransferStopCancel(ctx context.Context) (context.Context, context.CancelFunc) {
	base := ctx
	if base == nil {
		base = context.Background()
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(base))
	taskId, runId := transferRunFromContext(ctx)
	if taskId == 0 || runId == "" {
		return runCtx, cancel
	}
	gox.Go(func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				current, err := app.runGuard.IsCurrentRun(taskId, runId)
				if err != nil {
					logx.ErrorfContext(runCtx, "transfer task [%d] ownership check failed, canceling IO: %s", taskId, err.Error())
					cancel()
					return
				}
				stopped, err := app.runGuard.IsStopRequested(taskId, runId)
				if err != nil || !current || stopped {
					if err != nil {
						logx.ErrorfContext(runCtx, "transfer task [%d] stop-state check failed, canceling IO: %s", taskId, err.Error())
					}
					cancel()
					return
				}
			}
		}
	})
	return runCtx, cancel
}
