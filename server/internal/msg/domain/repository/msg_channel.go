package repository

import (
	"context"
	"mayfly-go/internal/msg/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type MsgChannel interface {
	base.Repo[*entity.MsgChannel]

	GetPageList(ctx context.Context, condition *entity.MsgChannel, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MsgChannel], error)
}
