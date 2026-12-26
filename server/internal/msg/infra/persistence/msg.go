package persistence

import (
	"context"
	"mayfly-go/internal/msg/domain/entity"
	"mayfly-go/internal/msg/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type msgRepoImpl struct {
	base.RepoImpl[*entity.Msg]
}

var _ repository.Msg = (*msgRepoImpl)(nil)

func newMsgRepo() repository.Msg {
	return &msgRepoImpl{}
}

func (m *msgRepoImpl) GetPageList(ctx context.Context, condition *entity.Msg, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.Msg], error) {
	pd := model.NewModelCond(condition).OrderBy(orderBy...)
	return m.PageByCond(ctx, pd, pageParam)
}
