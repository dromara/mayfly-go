package api

import (
	"mayfly-go/internal/alert/application"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

type AlertNotifyPolicy struct {
	notifyPolicyApp application.AlertNotifyPolicy `inject:"T"`
}

func (a *AlertNotifyPolicy) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", a.List).RequiredPermissionCode("alert:notifyPolicy"),
		req.NewGet(":id", a.GetById).RequiredPermissionCode("alert:notifyPolicy"),
		req.NewPost("", a.Save).Log(req.NewLogSaveI(imsg.LogAlertNotifyPolicySave)).RequiredPermissionCode("alert:notifyPolicy:save"),
		req.NewPut(":id", a.Update).Log(req.NewLogSaveI(imsg.LogAlertNotifyPolicySave)).RequiredPermissionCode("alert:notifyPolicy:save"),
		req.NewPut(":id/:status", a.ChangeStatus).Log(req.NewLogSaveI(imsg.LogAlertNotifyPolicyChangeStatus)).RequiredPermissionCode("alert:notifyPolicy:save"),
		req.NewDelete(":id", a.Delete).Log(req.NewLogSaveI(imsg.LogAlertNotifyPolicyDelete)).RequiredPermissionCode("alert:notifyPolicy:del"),
	}
	return req.NewConfs("alert-notify-policies", reqs[:]...)
}

func (a *AlertNotifyPolicy) List(rc *req.Ctx) {
	condition := rc.BindQuery[entity.AlertNotifyPolicyQuery]()
	res, err := a.notifyPolicyApp.GetAlertNotifyPolicyList(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (a *AlertNotifyPolicy) GetById(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrNotifyPolicyNotFound)
	policy, err := a.notifyPolicyApp.GetById(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	rc.ResData = policy
}

func (a *AlertNotifyPolicy) Save(rc *req.Ctx) {
	policy := rc.BindJson[entity.AlertNotifyPolicy]()
	biz.ErrIsNil(a.notifyPolicyApp.SaveAlertNotifyPolicy(rc.MetaCtx, policy))
	rc.ResData = policy.Id
}

func (a *AlertNotifyPolicy) Update(rc *req.Ctx) {
	policy := rc.BindJson[entity.AlertNotifyPolicy]()
	policy.Id = rc.PathId("id", imsg.ErrNotifyPolicyNotFound)
	biz.ErrIsNil(a.notifyPolicyApp.SaveAlertNotifyPolicy(rc.MetaCtx, policy))
}

func (a *AlertNotifyPolicy) ChangeStatus(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrNotifyPolicyNotFound)
	status := int8(rc.PathParamInt("status"))
	biz.IsTrueBy(status == entity.AlertNotifyPolicyStatusEnable || status == entity.AlertNotifyPolicyStatusDisable,
		errorx.NewBizI(rc.MetaCtx, imsg.ErrNotifyPolicyStatusInvalid))
	rc.ReqParam = collx.Kvs("id", id, "status", status)
	biz.ErrIsNil(a.notifyPolicyApp.ChangeStatus(rc.MetaCtx, id, status))
}

func (a *AlertNotifyPolicy) Delete(rc *req.Ctx) {
	rc.ReqParam = rc.PathParam("id")
	for _, id := range rc.PathIds("id", imsg.ErrNotifyPolicyNotFound) {
		biz.ErrIsNil(a.notifyPolicyApp.DeleteNotifyPolicy(rc.MetaCtx, id))
	}
}
