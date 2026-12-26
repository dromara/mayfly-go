package repository

import (
	"context"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type Config interface {
	base.Repo[*entity.Config]

	GetPageList(ctx context.Context, condition *entity.Config, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.Config], error)
}
