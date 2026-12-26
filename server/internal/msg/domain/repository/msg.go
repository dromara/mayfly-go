package repository

import (
	"context"
	"mayfly-go/internal/msg/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type Msg interface {
	base.Repo[*entity.Msg]

	GetPageList(ctx context.Context, condition *entity.Msg, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.Msg], error)
}
