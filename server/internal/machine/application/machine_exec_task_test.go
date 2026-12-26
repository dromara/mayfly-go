package application

import (
	"context"
	"errors"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/internal/machine/mcm"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestRetryableTaskError(t *testing.T) {
	require.False(t, retryableTaskError(nil))
	require.False(t, retryableTaskError(context.Canceled))
	require.True(t, retryableTaskError(mcm.ErrRunTimeout))
	require.False(t, retryableTaskError(&ssh.ExitError{}))
	require.True(t, retryableTaskError(errors.New("connection reset")))
}

func TestMachineExecTaskRunKeyIsNamespaced(t *testing.T) {
	require.Equal(t, "machine-exec-task:42", machineExecTaskRunKey(42))
	require.NotEqual(t, machineExecTaskRunKey(42), machineProbeRunKey(42))
}

func TestMachineExecTaskLocalCancel(t *testing.T) {
	app := &machineExecTaskAppImpl{opsGuard: &machineOpsGuardImpl{}}
	ctx, cancel := context.WithCancel(context.Background())
	key := machineExecTaskRunKey(1)
	app.registerLocalCancel(key, cancel)
	app.cancelLocalRun(key)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	app.unregisterLocalCancel(key)
}

type execTaskRepoStub struct {
	repository.MachineExecTask
	task     *entity.MachineExecTask
	updateFn func(context.Context, any, any) (int64, error)
}

func (r *execTaskRepoStub) GetById(ctx context.Context, id uint64, _ ...string) (*entity.MachineExecTask, error) {
	copyTask := *r.task
	return &copyTask, nil
}

func (r *execTaskRepoStub) UpdateByCond(ctx context.Context, values any, cond any) (int64, error) {
	if r.updateFn != nil {
		return r.updateFn(ctx, values, cond)
	}
	return r.baseUpdate(values, cond)
}

func (r *execTaskRepoStub) baseUpdate(values any, cond any) (int64, error) {
	condition, ok := cond.(*entity.MachineExecTask)
	if !ok || condition.Id != r.task.Id || condition.Status != r.task.Status || (condition.RunId != "" && condition.RunId != r.task.RunId) {
		return 0, nil
	}
	patch := values.(map[string]any)
	if status, ok := patch["status"].(int8); ok {
		r.task.Status = status
	}
	if runID, ok := patch["run_id"].(string); ok {
		r.task.RunId = runID
	}
	return 1, nil
}

func TestCancelPendingTaskRechecksAfterClaimRace(t *testing.T) {
	repo := &execTaskRepoStub{task: &entity.MachineExecTask{Id: 1, Status: entity.MachineExecTaskPending}}
	app := &machineExecTaskAppImpl{opsGuard: &machineOpsGuardImpl{}}
	app.Repo = repo

	// 第一次条件更新模拟执行器抢先改为 Running；取消方必须重新读取并继续停止，而非静默成功。
	originalUpdate := repo.baseUpdate
	repo.updateFn = func(_ context.Context, values any, cond any) (int64, error) {
		condition := cond.(*entity.MachineExecTask)
		if condition.Status == entity.MachineExecTaskPending {
			repo.task.Status = entity.MachineExecTaskRunning
			repo.task.RunId = "run-1"
			return 0, nil
		}
		return originalUpdate(values, cond)
	}

	require.NoError(t, app.Cancel(context.Background(), 1))
	require.Equal(t, entity.MachineExecTaskCanceled, repo.task.Status)
}

func TestExecuteTaskDoesNotRunAfterLostClaim(t *testing.T) {
	repo := &execTaskRepoStub{task: &entity.MachineExecTask{Id: 1, Status: entity.MachineExecTaskPending}}
	app := &machineExecTaskAppImpl{opsGuard: &machineOpsGuardImpl{}}
	app.Repo = repo
	repo.updateFn = func(_ context.Context, _ any, _ any) (int64, error) {
		repo.task.Status = entity.MachineExecTaskCanceled
		return 0, nil
	}

	// machineApp 为 nil；若抢占失败后仍继续，会直接 panic，测试从而失败。
	app.executeTask(context.Background(), 1)
	require.Equal(t, entity.MachineExecTaskCanceled, repo.task.Status)
}

// execTaskMachineStub 只 stub 机器信息 lookup，其余方法不被本组用例触达
type execTaskMachineStub struct {
	Machine
	info *mcm.MachineInfo
	err  error
}

func (s *execTaskMachineStub) ToMachineInfoByAc(_ context.Context, _ string) (*mcm.MachineInfo, error) {
	return s.info, s.err
}

func TestTaskCodePathsPropagatesLookupError(t *testing.T) {
	app := &machineExecTaskAppImpl{machineApp: &execTaskMachineStub{err: errors.New("db down")}}
	_, err := taskCodePaths(context.Background(), app, &entity.MachineExecTask{AuthCertCode: "ac"})
	require.Error(t, err, "机器信息取不到必须上抛，不得当成无标签放行命令管控")

	app.machineApp = &execTaskMachineStub{info: &mcm.MachineInfo{CodePath: []string{"team/host"}}}
	paths, err := taskCodePaths(context.Background(), app, &entity.MachineExecTask{AuthCertCode: "ac"})
	require.NoError(t, err)
	require.Equal(t, []string{"team/host"}, paths)
}

func TestExecuteTaskFailsClosedOnMachineLookupError(t *testing.T) {
	repo := &execTaskRepoStub{task: &entity.MachineExecTask{Id: 1, Status: entity.MachineExecTaskPending, Cmd: "ls", AuthCertCode: "ac"}}
	app := &machineExecTaskAppImpl{opsGuard: &machineOpsGuardImpl{}, machineApp: &execTaskMachineStub{err: errors.New("db down")}}
	app.Repo = repo

	app.executeTask(context.Background(), 1)
	require.Equal(t, entity.MachineExecTaskFailed, repo.task.Status, "机器信息取不到必须按失败终结，不得绕过管控执行命令")
}
