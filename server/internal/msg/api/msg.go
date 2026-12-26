package api

import (
	"mayfly-go/internal/msg/application"
	"mayfly-go/internal/msg/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

type Msg struct {
	msgApp application.Msg `inject:"T"`
}

func (m *Msg) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("/self", m.GetMsgs),
		req.NewGet("/self/unread/count", m.GetUnreadCount),
		req.NewGet("/self/read", m.ReadMsg),
	}

	return req.NewConfs("/msgs", reqs[:]...)
}

// GetMsgs 获取账号接收的消息列表
func (m *Msg) GetMsgs(rc *req.Ctx) {
	condition := &entity.Msg{
		RecipientId: int64(rc.GetLoginAccount().Id),
	}
	res, err := m.msgApp.GetPageList(rc.MetaCtx, condition, rc.GetPageParam())
	biz.ErrIsNil(err)
	rc.ResData = res
}

// GetUnreadCount 获取账号接收的未读消息数量
func (m *Msg) GetUnreadCount(rc *req.Ctx) {
	condition := &entity.Msg{
		RecipientId: int64(rc.GetLoginAccount().Id),
		Status:      entity.MsgStatusUnRead,
	}
	count, err := m.msgApp.CountByCond(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = count
}

// ReadMsg 将账号接收的未读消息标记为已读
func (m *Msg) ReadMsg(rc *req.Ctx) {
	cond := &entity.Msg{
		RecipientId: int64(rc.GetLoginAccount().Id),
		Status:      entity.MsgStatusUnRead,
	}
	cond.Id = cast.ToUint64(rc.Query("id"))

	biz.ErrIsNil(m.msgApp.UpdateByCond(rc.MetaCtx, &entity.Msg{
		Status: entity.MsgStatusRead,
	}, cond))
}
