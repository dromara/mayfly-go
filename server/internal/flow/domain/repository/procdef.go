package repository

import (
	"context"
	"mayfly-go/internal/flow/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type Procdef interface {
	base.Repo[*entity.Procdef]

	GetPageList(ctx context.Context, condition *entity.Procdef, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.ProcdefPagePO], error)
}
