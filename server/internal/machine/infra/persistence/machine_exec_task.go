package persistence

import (
	"context"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"time"
)

type machineExecTaskRepoImpl struct {
	base.RepoImpl[*entity.MachineExecTask]
}

var _ repository.MachineExecTask = (*machineExecTaskRepoImpl)(nil)

func newMachineExecTaskRepo() repository.MachineExecTask {
	return &machineExecTaskRepoImpl{}
}

func (m *machineExecTaskRepoImpl) GetPageList(ctx context.Context, condition *entity.MachineExecTask, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineExecTask], error) {
	qd := model.NewCond().Like("name", condition.Name).Eq("machine_code", condition.MachineCode).Eq("status", condition.Status).OrderBy(orderBy...)
	return m.PageByCond(ctx, qd, pageParam)
}

func (m *machineExecTaskRepoImpl) ListPending(ctx context.Context, limit int) ([]*entity.MachineExecTask, error) {
	var tasks []*entity.MachineExecTask
	table := (&entity.MachineExecTask{}).TableName()
	if err := m.SelectBySQL(ctx, `SELECT * FROM `+table+` WHERE status = 1 AND is_deleted = 0 ORDER BY id LIMIT ?`, &tasks, limit); err != nil {
		return nil, err
	}
	return tasks, nil
}

func (m *machineExecTaskRepoImpl) ListStaleRunning(ctx context.Context, cutoff time.Time, limit int) ([]*entity.MachineExecTask, error) {
	var tasks []*entity.MachineExecTask
	table := (&entity.MachineExecTask{}).TableName()
	if err := m.SelectBySQL(ctx, `SELECT * FROM `+table+` WHERE status = 2 AND is_deleted = 0 AND start_time < ? ORDER BY id LIMIT ?`, &tasks, cutoff, limit); err != nil {
		return nil, err
	}
	return tasks, nil
}
