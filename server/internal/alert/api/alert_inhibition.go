package api

import (
	"mayfly-go/internal/alert/application"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

type AlertInhibition struct {
	inhibitionApp application.AlertInhibition `inject:"T"`
}

func (a *AlertInhibition) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", a.List).RequiredPermissionCode("alert:inhibition"),
		req.NewGet(":id", a.GetById).RequiredPermissionCode("alert:inhibition"),
		req.NewPost("", a.Save).Log(req.NewLogSaveI(imsg.LogAlertInhibitionSave)).RequiredPermissionCode("alert:inhibition:save"),
		req.NewPut(":id", a.Update).Log(req.NewLogSaveI(imsg.LogAlertInhibitionSave)).RequiredPermissionCode("alert:inhibition:save"),
		req.NewPut(":id/:status", a.ChangeStatus).Log(req.NewLogSaveI(imsg.LogAlertInhibitionChangeStatus)).RequiredPermissionCode("alert:inhibition:save"),
		req.NewDelete(":id", a.Delete).Log(req.NewLogSaveI(imsg.LogAlertInhibitionDelete)).RequiredPermissionCode("alert:inhibition:del"),
	}
	return req.NewConfs("alert-inhibitions", reqs[:]...)
}

func (a *AlertInhibition) List(rc *req.Ctx) {
	condition := rc.BindQuery[entity.AlertInhibitionQuery]()
	res, err := a.inhibitionApp.GetAlertInhibitionList(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (a *AlertInhibition) GetById(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrInhibitionNotFound)
	inhibition, err := a.inhibitionApp.GetById(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	rc.ResData = inhibition
}

func (a *AlertInhibition) Save(rc *req.Ctx) {
	inhibition := rc.BindJson[entity.AlertInhibition]()
	biz.ErrIsNil(a.inhibitionApp.SaveAlertInhibition(rc.MetaCtx, inhibition))
	rc.ResData = inhibition.Id
}

func (a *AlertInhibition) Update(rc *req.Ctx) {
	inhibition := rc.BindJson[entity.AlertInhibition]()
	inhibition.Id = rc.PathId("id", imsg.ErrInhibitionNotFound)
	biz.ErrIsNil(a.inhibitionApp.SaveAlertInhibition(rc.MetaCtx, inhibition))
}

func (a *AlertInhibition) ChangeStatus(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrInhibitionNotFound)
	status := int8(rc.PathParamInt("status"))
	biz.ErrIsNil(a.inhibitionApp.ChangeStatus(rc.MetaCtx, id, status))
	rc.ReqParam = collx.Kvs("id", id, "status", status)
}

func (a *AlertInhibition) Delete(rc *req.Ctx) {
	rc.ReqParam = rc.PathParam("id")
	for _, id := range rc.PathIds("id", imsg.ErrInhibitionNotFound) {
		biz.ErrIsNil(a.inhibitionApp.DeleteInhibition(rc.MetaCtx, id))
	}
}
