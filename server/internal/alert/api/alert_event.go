package api

import (
	"mayfly-go/internal/alert/application"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

type AlertEvent struct {
	eventApp    application.AlertEvent    `inject:"T"`
	overviewApp application.AlertOverview `inject:"T"`
}

func (a *AlertEvent) ReqConfs() *req.Confs {
	// 查看/处置分开定级：ack 与 close 同属「处置」，物理删除事件单独用 alert:event:del（与
	// 其他告警子模块 :save/:del 成对的约定一致）
	reqs := [...]*req.Conf{
		req.NewGet("", a.List).RequiredPermissionCode("alert:event"),
		req.NewPut(":id/ack", a.Ack).Log(req.NewLogSaveI(imsg.LogAlertEventAck)).RequiredPermissionCode("alert:event:ack"),
		req.NewPut(":id/close", a.Close).Log(req.NewLogSaveI(imsg.LogAlertEventClose)).RequiredPermissionCode("alert:event:ack"),
		req.NewDelete(":id", a.Delete).Log(req.NewLogSaveI(imsg.LogAlertEventDelete)).RequiredPermissionCode("alert:event:del"),
		req.NewGet("overview", a.Overview).RequiredPermissionCode("alert:event"),
	}
	return req.NewConfs("alert-events", reqs[:]...)
}

func (a *AlertEvent) List(rc *req.Ctx) {
	condition := rc.BindQuery[entity.AlertEventQuery]()
	res, err := a.eventApp.GetAlertEventList(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (a *AlertEvent) Ack(rc *req.Ctx) {
	eventId := rc.PathId("id", imsg.ErrEventNotFound)
	userId := rc.GetLoginAccount().Id
	biz.ErrIsNil(a.eventApp.Ack(rc.MetaCtx, eventId, int64(userId)))
}

func (a *AlertEvent) Close(rc *req.Ctx) {
	eventId := rc.PathId("id", imsg.ErrEventNotFound)
	biz.ErrIsNil(a.eventApp.Close(rc.MetaCtx, eventId))
}

func (a *AlertEvent) Delete(rc *req.Ctx) {
	eventId := rc.PathId("id", imsg.ErrEventNotFound)
	biz.ErrIsNil(a.eventApp.DeleteEvent(rc.MetaCtx, eventId))
}

func (a *AlertEvent) Overview(rc *req.Ctx) {
	data, err := a.overviewApp.GetOverview(rc.MetaCtx)
	biz.ErrIsNil(err)
	rc.ResData = data
}
