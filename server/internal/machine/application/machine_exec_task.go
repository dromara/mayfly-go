package application

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	machineExecTaskDefaultTimeout = 60
	machineExecTaskMaxTimeout     = 600
	machineExecTaskMaxRetry       = 5
)

// MachineExecTask 统一一次性命令执行任务：持久化、可停止、可重试、可追踪。
type MachineExecTask interface {
	base.App[*entity.MachineExecTask]
	GetPageList(ctx context.Context, condition *entity.MachineExecTask, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineExecTask], error)
	CreateTask(ctx context.Context, task *entity.MachineExecTask) error
	Dispatch(ctx context.Context)
	Cancel(ctx context.Context, taskId uint64) error
	Retry(ctx context.Context, taskId uint64) (*entity.MachineExecTask, error)
	CleanupStale(ctx context.Context)
}

type machineExecTaskAppImpl struct {
	base.AppImpl[*entity.MachineExecTask, repository.MachineExecTask]

	machineApp Machine         `inject:"T"`
	opsGuard   MachineOpsGuard `inject:"T"`

	cancelMu   sync.Mutex
	runCancels map[string]context.CancelFunc
}

var _ MachineExecTask = (*machineExecTaskAppImpl)(nil)

func (m *machineExecTaskAppImpl) GetPageList(ctx context.Context, condition *entity.MachineExecTask, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineExecTask], error) {
	return m.GetRepo().GetPageList(ctx, condition, pageParam, orderBy...)
}

func (m *machineExecTaskAppImpl) CreateTask(ctx context.Context, task *entity.MachineExecTask) error {
	task.MachineCode = strings.ToLower(strings.TrimSpace(task.MachineCode))
	task.AuthCertCode = strings.ToLower(strings.TrimSpace(task.AuthCertCode))
	lifecycleRunID, ok := m.opsGuard.Acquire(machineLifecycleKey(task.MachineCode))
	if !ok {
		return errorx.NewBiz("machine is being deleted")
	}
	defer m.opsGuard.Release(machineLifecycleKey(task.MachineCode), lifecycleRunID)
	if strings.TrimSpace(task.Name) == "" || strings.TrimSpace(task.Cmd) == "" {
		return errorx.NewBiz("task name and command are required")
	}
	if task.TimeoutSeconds <= 0 {
		task.TimeoutSeconds = machineExecTaskDefaultTimeout
	}
	if task.TimeoutSeconds > machineExecTaskMaxTimeout {
		return errorx.NewBiz("task timeout cannot exceed 600 seconds")
	}
	if task.RetryTimes < 0 {
		task.RetryTimes = 0
	}
	if task.RetryTimes > machineExecTaskMaxRetry {
		return errorx.NewBiz("task retry times cannot exceed 5")
	}
	machine, err := m.machineApp.ToMachineInfoByAc(ctx, task.AuthCertCode)
	if err != nil {
		return err
	}
	if machine.Code != task.MachineCode {
		return errorx.NewBiz("the authorization credential does not belong to the target machine")
	}
	task.Status = entity.MachineExecTaskPending
	task.Attempt = 0
	task.RunId = ""
	task.Result = ""
	task.Error = ""
	task.StartTime = nil
	task.EndTime = nil
	return m.Insert(ctx, task)
}

func (m *machineExecTaskAppImpl) Dispatch(ctx context.Context) {
	tasks, err := m.GetRepo().ListPending(ctx, 20)
	if err != nil {
		logx.ErrorfContext(ctx, "list pending machine exec tasks failed: %s", err.Error())
		return
	}
	for _, task := range tasks {
		taskId := task.Id
		gox.Go(func() {
			defer gox.Recover()
			m.executeTask(context.WithoutCancel(ctx), taskId)
		})
	}
}

func (m *machineExecTaskAppImpl) Cancel(ctx context.Context, taskId uint64) error {
	task, err := m.GetById(ctx, taskId)
	if err != nil {
		return errorx.NewBiz("task not found")
	}
	key := machineExecTaskRunKey(taskId)
	if task.Status == entity.MachineExecTaskPending {
		now := time.Now()
		rows, updateErr := m.GetRepo().UpdateByCond(ctx, map[string]any{"status": entity.MachineExecTaskCanceled, "end_time": now}, &entity.MachineExecTask{Id: taskId, Status: entity.MachineExecTaskPending})
		if updateErr != nil {
			return updateErr
		}
		if rows == 1 {
			return nil
		}
		// 与执行器抢占竞态：重新读取，已运行则继续走停止通道。
		task, err = m.GetById(ctx, taskId)
		if err != nil {
			return errorx.NewBiz("task not found")
		}
		if task.Status == entity.MachineExecTaskCanceled {
			return nil
		}
	}
	if task.Status != entity.MachineExecTaskRunning {
		return errorx.NewBiz("only pending or running tasks can be canceled")
	}

	_, found, err := m.opsGuard.CurrentRunId(key)
	if err != nil {
		return err
	}
	if found {
		if err := m.opsGuard.RequestStop(key); err != nil {
			return err
		}
		m.cancelLocalRun(key)
		return nil
	}

	// 确认没有执行者时直接落库取消，避免任务永久停留在 Running。
	now := time.Now()
	rows, err := m.GetRepo().UpdateByCond(ctx, map[string]any{"status": entity.MachineExecTaskCanceled, "end_time": now}, &entity.MachineExecTask{Id: taskId, Status: entity.MachineExecTaskRunning, RunId: task.RunId})
	if err != nil {
		return err
	}
	if rows == 1 {
		return nil
	}
	return errorx.NewBiz("task state changed while canceling")
}

func (m *machineExecTaskAppImpl) Retry(ctx context.Context, taskId uint64) (*entity.MachineExecTask, error) {
	task, err := m.GetById(ctx, taskId)
	if err != nil {
		return nil, errorx.NewBiz("task not found")
	}
	if task.Status == entity.MachineExecTaskPending || task.Status == entity.MachineExecTaskRunning {
		return nil, errorx.NewBiz("only finished tasks can be retried")
	}
	retry := &entity.MachineExecTask{
		MachineCode:    task.MachineCode,
		AuthCertCode:   task.AuthCertCode,
		Name:           task.Name,
		Cmd:            task.Cmd,
		Status:         entity.MachineExecTaskPending,
		TimeoutSeconds: task.TimeoutSeconds,
		RetryTimes:     task.RetryTimes,
	}
	if err := m.CreateTask(ctx, retry); err != nil {
		return nil, err
	}
	m.Dispatch(ctx)
	return retry, nil
}

func (m *machineExecTaskAppImpl) CleanupStale(ctx context.Context) {
	tasks, err := m.GetRepo().ListStaleRunning(ctx, time.Now().Add(-2*time.Hour), 100)
	if err != nil {
		logx.ErrorfContext(ctx, "list stale machine exec tasks failed: %s", err.Error())
		return
	}
	for _, task := range tasks {
		key := machineExecTaskRunKey(task.Id)
		runId, ok := m.opsGuard.Acquire(key)
		if !ok {
			continue
		}
		now := time.Now()
		if _, err := m.GetRepo().UpdateByCond(ctx, map[string]any{
			"status":   entity.MachineExecTaskFailed,
			"error":    "task exceeded maximum runtime",
			"end_time": now,
		}, &entity.MachineExecTask{Id: task.Id, Status: entity.MachineExecTaskRunning, RunId: task.RunId}); err != nil {
			logx.ErrorfContext(ctx, "mark stale machine exec task [%d] failed: %s", task.Id, err.Error())
		}
		m.opsGuard.Release(key, runId)
	}
}

func (m *machineExecTaskAppImpl) executeTask(ctx context.Context, taskId uint64) {
	key := machineExecTaskRunKey(taskId)
	runId, ok := m.opsGuard.Acquire(key)
	if !ok {
		return
	}
	defer func() {
		m.opsGuard.Release(key, runId)
		if err := m.opsGuard.ClearStopRequest(key, runId); err != nil {
			logx.ErrorfContext(ctx, "clear machine exec task [%d] stop marker failed: %s", taskId, err.Error())
		}
	}()

	task, err := m.GetById(ctx, taskId)
	if err != nil || task.Status != entity.MachineExecTaskPending {
		return
	}
	now := time.Now()
	rows, err := m.GetRepo().UpdateByCond(ctx, map[string]any{
		"status":     entity.MachineExecTaskRunning,
		"run_id":     runId,
		"start_time": now,
		"attempt":    0,
		"result":     "",
		"error":      "",
		"end_time":   nil,
	}, &entity.MachineExecTask{Id: taskId, Status: entity.MachineExecTaskPending})
	if err != nil || rows != 1 {
		return
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	m.registerLocalCancel(key, cancel)
	defer m.unregisterLocalCancel(key)
	watchDone := make(chan struct{})
	gox.Go(func() {
		defer gox.Recover()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-watchDone:
				return
			case <-ticker.C:
				current, currentErr := m.opsGuard.IsCurrentRun(key, runId)
				stopped, stopErr := m.opsGuard.IsStopRequested(key, runId)
				if currentErr != nil || stopErr != nil || !current || stopped {
					cancel()
					return
				}
			}
		}
	})
	defer close(watchDone)

	for attempt := int8(1); attempt <= task.RetryTimes+1; attempt++ {
		current, currentErr := m.opsGuard.IsCurrentRun(key, runId)
		stopped, stopErr := m.opsGuard.IsStopRequested(key, runId)
		if currentErr != nil || stopErr != nil || !current || stopped || runCtx.Err() != nil {
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskCanceled, "", "task canceled", attempt-1)
			return
		}
		rows, err := m.GetRepo().UpdateByCond(ctx, map[string]any{"attempt": attempt}, &entity.MachineExecTask{Id: taskId, Status: entity.MachineExecTaskRunning, RunId: runId})
		if err != nil || rows != 1 {
			return
		}

		// 机器信息取不到必须按失败终结：把「查不到标签路径」当成「没有路径」会让
		// 黑名单与审批策略在本次执行上整体失效，命令却照常跑（fail-open）
		codePaths, err := taskCodePaths(ctx, m, task)
		if err != nil {
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskFailed, "", err.Error(), attempt)
			return
		}
		notice, err := CheckMachineCmd(ctx, codePaths, task.Cmd)
		if err != nil {
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskFailed, "", err.Error(), attempt)
			return
		}
		output, runErr := m.runTaskCommand(ctx, runCtx, task)
		output = withMachineCmdNotice(notice, output)
		if runErr == nil {
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskSuccess, output, "", attempt)
			return
		}

		stopped, stopErr = m.opsGuard.IsStopRequested(key, runId)
		if stopErr != nil || stopped || runCtx.Err() != nil {
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskCanceled, output, "task canceled", attempt)
			return
		}
		if attempt > task.RetryTimes || !retryableTaskError(runErr) {
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskFailed, output, runErr.Error(), attempt)
			return
		}
		rows, err = m.GetRepo().UpdateByCond(ctx, map[string]any{"result": output, "error": runErr.Error()}, &entity.MachineExecTask{Id: taskId, Status: entity.MachineExecTaskRunning, RunId: runId})
		if err != nil || rows != 1 {
			return
		}
		select {
		case <-runCtx.Done():
			m.finalizeTask(ctx, taskId, key, runId, entity.MachineExecTaskCanceled, output, "task canceled", attempt)
			return
		case <-time.After(time.Duration(attempt) * time.Second):
		}
	}
}

func (m *machineExecTaskAppImpl) runTaskCommand(ctx, runCtx context.Context, task *entity.MachineExecTask) (string, error) {
	cli, err := m.machineApp.NewCli(ctx, task.AuthCertCode)
	if err != nil {
		return "", err
	}
	defer cli.Close()
	return cli.RunWithContext(runCtx, time.Duration(task.TimeoutSeconds)*time.Second, task.Cmd)
}

func (m *machineExecTaskAppImpl) finalizeTask(ctx context.Context, taskId uint64, key, runId string, status int8, result, errText string, attempt int8) {
	current, err := m.opsGuard.IsCurrentRun(key, runId)
	if err != nil || !current {
		return
	}
	if _, err := m.GetById(ctx, taskId); err != nil {
		return
	}
	now := time.Now()
	updates := map[string]any{
		"status":   status,
		"result":   result,
		"error":    errText,
		"attempt":  attempt,
		"end_time": now,
	}
	if _, err := m.GetRepo().UpdateByCond(ctx, updates, &entity.MachineExecTask{Id: taskId, Status: entity.MachineExecTaskRunning, RunId: runId}); err != nil {
		logx.ErrorfContext(ctx, "finalize machine exec task [%d] failed: %s", taskId, err.Error())
	}
}

func taskCodePaths(ctx context.Context, app *machineExecTaskAppImpl, task *entity.MachineExecTask) ([]string, error) {
	machine, err := app.machineApp.ToMachineInfoByAc(ctx, task.AuthCertCode)
	if err != nil {
		return nil, err
	}
	return machine.CodePath, nil
}

func retryableTaskError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, mcm.ErrRunTimeout) {
		return true
	}
	var exitErr *ssh.ExitError
	return !errors.As(err, &exitErr)
}

func (m *machineExecTaskAppImpl) registerLocalCancel(key string, cancel context.CancelFunc) {
	m.cancelMu.Lock()
	defer m.cancelMu.Unlock()
	if m.runCancels == nil {
		m.runCancels = make(map[string]context.CancelFunc)
	}
	m.runCancels[key] = cancel
}

func (m *machineExecTaskAppImpl) unregisterLocalCancel(key string) {
	m.cancelMu.Lock()
	defer m.cancelMu.Unlock()
	delete(m.runCancels, key)
}

func (m *machineExecTaskAppImpl) cancelLocalRun(key string) {
	m.cancelMu.Lock()
	cancel := m.runCancels[key]
	m.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func machineExecTaskRunKey(taskId uint64) string {
	return fmt.Sprintf("machine-exec-task:%d", taskId)
}

func initMachineExecTaskScheduler() {
	if err := taskx.BindCronTaskWithLock("machine-exec-task-dispatch", "@every 10s", time.Minute, true, func() {
		ctx := contextx.WithTraceId(context.Background())
		GetMachineExecTaskApp().Dispatch(ctx)
		GetMachineExecTaskApp().CleanupStale(ctx)
	}); err != nil {
		logx.ErrorTrace("bind machine exec task scheduler failed", err)
	}
}
