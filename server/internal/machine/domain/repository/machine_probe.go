package repository

import (
	"context"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"time"
)

type MachineProbe interface {
	base.Repo[*entity.MachineProbe]
	GetPageList(ctx context.Context, condition *entity.MachineProbe, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbe], error)
	ListDue(ctx context.Context, now time.Time) ([]*entity.MachineProbe, error)
}

type MachineProbeCheck interface {
	base.Repo[*entity.MachineProbeCheck]
	GetPageList(ctx context.Context, condition *entity.MachineProbeCheck, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbeCheck], error)
	DeleteBefore(ctx context.Context, cutoff time.Time) error
	ListPendingNotifications(ctx context.Context, limit int) ([]*entity.MachineProbeCheck, error)
}
