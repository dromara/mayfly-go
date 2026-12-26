package persistence

import (
	"context"
	"mayfly-go/internal/msg/domain/entity"
	"mayfly-go/internal/msg/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type msgTmplRepoImpl struct {
	base.RepoImpl[*entity.MsgTmpl]
}

var _ repository.MsgTmpl = (*msgTmplRepoImpl)(nil)

func newMsgTmplRepo() repository.MsgTmpl {
	return &msgTmplRepoImpl{}
}

func (m *msgTmplRepoImpl) GetPageList(ctx context.Context, condition *entity.MsgTmpl, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MsgTmpl], error) {
	pd := model.NewCond().
		Eq("id", condition.Id).
		Like("code", condition.Code).
		OrderBy(orderBy...)
	return m.PageByCond(ctx, pd, pageParam)
}

type msgTmplChannelRepoImpl struct {
	base.RepoImpl[*entity.MsgTmplChannel]
}

var _ repository.MsgTmplChannel = (*msgTmplChannelRepoImpl)(nil)

func newMsgTmplChannelRepo() repository.MsgTmplChannel {
	return &msgTmplChannelRepoImpl{}
}
