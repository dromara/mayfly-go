package api

import (
	"mayfly-go/internal/alert/application"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

type AlertSilence struct {
	silenceApp application.AlertSilence `inject:"T"`
}

func (a *AlertSilence) ReqConfs() *req.Confs {
	// 静默策略决定哪些告警不发出，属配置写权限面：与已登记的 alert:silence* 权限点对齐
	reqs := [...]*req.Conf{
		req.NewGet("", a.List).RequiredPermissionCode("alert:silence"),
		req.NewGet(":id", a.GetById).RequiredPermissionCode("alert:silence"),
		req.NewPost("", a.Save).Log(req.NewLogSaveI(imsg.LogAlertSilenceSave)).RequiredPermissionCode("alert:silence:save"),
		req.NewPut(":id", a.Update).Log(req.NewLogSaveI(imsg.LogAlertSilenceSave)).RequiredPermissionCode("alert:silence:save"),
		req.NewPut(":id/:status", a.ChangeStatus).Log(req.NewLogSaveI(imsg.LogAlertSilenceChangeStatus)).RequiredPermissionCode("alert:silence:save"),
		req.NewDelete(":id", a.Delete).Log(req.NewLogSaveI(imsg.LogAlertSilenceDelete)).RequiredPermissionCode("alert:silence:del"),
	}
	return req.NewConfs("alert-silences", reqs[:]...)
}

func (a *AlertSilence) List(rc *req.Ctx) {
	condition := rc.BindQuery[entity.AlertSilenceQuery]()
	res, err := a.silenceApp.GetAlertSilenceList(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (a *AlertSilence) GetById(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrSilenceNotFound)
	silence, err := a.silenceApp.GetById(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	rc.ResData = silence
}

func (a *AlertSilence) Save(rc *req.Ctx) {
	silence := rc.BindJson[entity.AlertSilence]()
	biz.ErrIsNil(a.silenceApp.SaveAlertSilence(rc.MetaCtx, silence))
	rc.ResData = silence.Id
}

func (a *AlertSilence) Update(rc *req.Ctx) {
	silence := rc.BindJson[entity.AlertSilence]()
	silence.Id = rc.PathId("id", imsg.ErrSilenceNotFound)
	biz.ErrIsNil(a.silenceApp.SaveAlertSilence(rc.MetaCtx, silence))
}

func (a *AlertSilence) ChangeStatus(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrSilenceNotFound)
	status := int8(rc.PathParamInt("status"))
	biz.ErrIsNil(a.silenceApp.ChangeStatus(rc.MetaCtx, id, status))
	rc.ReqParam = collx.Kvs("id", id, "status", status)
}

func (a *AlertSilence) Delete(rc *req.Ctx) {
	rc.ReqParam = rc.PathParam("id")
	for _, id := range rc.PathIds("id", imsg.ErrSilenceNotFound) {
		biz.ErrIsNil(a.silenceApp.DeleteSilence(rc.MetaCtx, id))
	}
}
