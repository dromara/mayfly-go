package persistence

import (
	"context"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"time"
)

type machineProbeRepoImpl struct {
	base.RepoImpl[*entity.MachineProbe]
}

var _ repository.MachineProbe = (*machineProbeRepoImpl)(nil)

func newMachineProbeRepo() repository.MachineProbe {
	return &machineProbeRepoImpl{}
}

func (m *machineProbeRepoImpl) GetPageList(ctx context.Context, condition *entity.MachineProbe, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbe], error) {
	qd := model.NewCond().Like("name", condition.Name).Eq("machine_code", condition.MachineCode).Eq("type", condition.Type).Eq("enabled", condition.Enabled).OrderBy(orderBy...)
	return m.PageByCond(ctx, qd, pageParam)
}

func (m *machineProbeRepoImpl) ListDue(ctx context.Context, now time.Time) ([]*entity.MachineProbe, error) {
	var probes []*entity.MachineProbe
	table := (&entity.MachineProbe{}).TableName()
	sql := `SELECT p.* FROM ` + table + ` p INNER JOIN t_resource m ON m.code = p.machine_code AND m.type = 1 AND m.is_deleted = 0 WHERE p.enabled = 1 AND p.is_deleted = 0 AND (p.next_check_time IS NULL OR p.next_check_time <= ?) ORDER BY p.id`
	if err := m.SelectBySQL(ctx, sql, &probes, now); err != nil {
		return nil, err
	}
	return probes, nil
}

type machineProbeCheckRepoImpl struct {
	base.RepoImpl[*entity.MachineProbeCheck]
}

var _ repository.MachineProbeCheck = (*machineProbeCheckRepoImpl)(nil)

func newMachineProbeCheckRepo() repository.MachineProbeCheck {
	return &machineProbeCheckRepoImpl{}
}

func (m *machineProbeCheckRepoImpl) GetPageList(ctx context.Context, condition *entity.MachineProbeCheck, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbeCheck], error) {
	qd := model.NewCond().Eq("probe_id", condition.ProbeId).Eq("success", condition.Success).OrderBy(orderBy...)
	return m.PageByCond(ctx, qd, pageParam)
}

func (m *machineProbeCheckRepoImpl) DeleteBefore(ctx context.Context, cutoff time.Time) error {
	return m.DeleteByCond(ctx, model.NewCond().Lt("check_time", cutoff))
}

func (m *machineProbeCheckRepoImpl) ListPendingNotifications(ctx context.Context, limit int) ([]*entity.MachineProbeCheck, error) {
	var checks []*entity.MachineProbeCheck
	table := (&entity.MachineProbeCheck{}).TableName()
	if err := m.SelectBySQL(ctx, `SELECT * FROM `+table+` WHERE notify_status = 1 ORDER BY id LIMIT ?`, &checks, limit); err != nil {
		return nil, err
	}
	return checks, nil
}
