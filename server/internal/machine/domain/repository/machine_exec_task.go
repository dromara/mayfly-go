package repository

import (
	"context"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"time"
)

type MachineExecTask interface {
	base.Repo[*entity.MachineExecTask]
	GetPageList(ctx context.Context, condition *entity.MachineExecTask, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineExecTask], error)
	ListPending(ctx context.Context, limit int) ([]*entity.MachineExecTask, error)
	ListStaleRunning(ctx context.Context, cutoff time.Time, limit int) ([]*entity.MachineExecTask, error)
}
