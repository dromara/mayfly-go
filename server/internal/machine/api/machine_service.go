package api

import (
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

type MachineService struct {
	machineServiceApp application.MachineService `inject:"T"`
}

func (ms *MachineService) ReqConfs() *req.Confs {
	viewPermission := req.NewPermission("machine:service:view")
	managePermission := req.NewPermission("machine:service:manage")
	reqs := [...]*req.Conf{
		req.NewGet(":machineCode/services", ms.Services).RequiredPermission(viewPermission),
		req.NewPost(":machineCode/services/:serviceName/:action", ms.ServiceAction).
			Log(req.NewLogSaveI(imsg.LogMachineServiceAction)).RequiredPermission(managePermission),
	}
	return req.NewConfs("machines", reqs[:]...)
}

func (ms *MachineService) Services(rc *req.Ctx) {
	services, err := ms.machineServiceApp.List(rc.MetaCtx, GetMachineCode(rc))
	biz.ErrIsNil(err)
	rc.ResData = services
}

func (ms *MachineService) ServiceAction(rc *req.Ctx) {
	serviceName := rc.PathParam("serviceName")
	action := rc.PathParam("action")
	machineCode := GetMachineCode(rc)
	rc.ReqParam = map[string]any{"machineCode": machineCode, "serviceName": serviceName, "action": action}
	info, err := ms.machineServiceApp.Action(rc.MetaCtx, machineCode, serviceName, action)
	biz.ErrIsNil(err)
	rc.ResData = info
}
