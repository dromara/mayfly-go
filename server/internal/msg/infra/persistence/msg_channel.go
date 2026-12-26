package persistence

import (
	"context"
	"mayfly-go/internal/msg/domain/entity"
	"mayfly-go/internal/msg/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type msgChannelRepoImpl struct {
	base.RepoImpl[*entity.MsgChannel]
}

var _ repository.MsgChannel = (*msgChannelRepoImpl)(nil)

func newMsgChannelRepo() repository.MsgChannel {
	return &msgChannelRepoImpl{}
}

func (m *msgChannelRepoImpl) GetPageList(ctx context.Context, condition *entity.MsgChannel, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MsgChannel], error) {
	pd := model.NewCond().
		Eq("id", condition.Id).
		Like("code", condition.Code).
		// 名称模糊筛：渠道列表的搜索框就是这个维度，仓储不拼谓词等于接了参数却静默丢掉
		Like("name", condition.Name).
		OrderBy(orderBy...)
	return m.PageByCond(ctx, pd, pageParam)
}
