package api

import (
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

type MachineService struct {
	machineServiceApp application.MachineService `inject:"T"`
}

func (ms *MachineService) ReqConfs() *req.Confs {
	viewPermission := req.NewPermission("machine:service:view")
	managePermission := req.NewPermission("machine:service:manage")
	reqs := [...]*req.Conf{
		req.NewGet(":machineId/services", ms.Services).RequiredPermission(viewPermission),
		req.NewPost(":machineId/services/:serviceName/:action", ms.ServiceAction).
			Log(req.NewLogSaveI(imsg.LogMachineServiceAction)).RequiredPermission(managePermission),
	}
	return req.NewConfs("machines", reqs[:]...)
}

func (ms *MachineService) Services(rc *req.Ctx) {
	services, err := ms.machineServiceApp.List(rc.MetaCtx, cast.ToUint64(rc.PathParam("machineId")))
	biz.ErrIsNil(err)
	rc.ResData = services
}

func (ms *MachineService) ServiceAction(rc *req.Ctx) {
	serviceName := rc.PathParam("serviceName")
	action := rc.PathParam("action")
	rc.ReqParam = map[string]any{"machineId": rc.PathParam("machineId"), "serviceName": serviceName, "action": action}
	info, err := ms.machineServiceApp.Action(rc.MetaCtx, cast.ToUint64(rc.PathParam("machineId")), serviceName, action)
	biz.ErrIsNil(err)
	rc.ResData = info
}
