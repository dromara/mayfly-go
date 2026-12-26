package api

import (
	"mayfly-go/internal/machine/api/form"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"strings"

	"github.com/spf13/cast"
)

type MachineProbe struct {
	probeApp      application.MachineProbe  `inject:"T"`
	machineAccess application.MachineAccess `inject:"T"`
}

func (mp *MachineProbe) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", mp.Probes).RequiredPermissionCode("machine:probe"),
		req.NewGet("/types", mp.ProbeTypes).RequiredPermissionCode("machine:probe"),
		req.NewPost("", mp.Save).Log(req.NewLogSaveI(imsg.LogMachineProbeSave)).RequiredPermissionCode("machine:probe:save"),
		req.NewDelete(":ids", mp.Delete).Log(req.NewLogSaveI(imsg.LogMachineProbeDelete)).RequiredPermissionCode("machine:probe:del"),
		req.NewPost(":id/run", mp.Run).Log(req.NewLogSaveI(imsg.LogMachineProbeRun)).RequiredPermissionCode("machine:probe:run"),
		req.NewGet(":id/checks", mp.Checks).RequiredPermissionCode("machine:probe"),
	}
	return req.NewConfs("machine-probes", reqs[:]...)
}

func (mp *MachineProbe) ProbeTypes(rc *req.Ctx) {
	types := application.GetMachineProbeTypes()
	result := make([]map[string]any, 0, len(types))
	for _, item := range types {
		result = append(result, map[string]any{"value": item.Value, "labelKey": item.LabelKey})
	}
	rc.ResData = result
}

func (mp *MachineProbe) Probes(rc *req.Ctx) {
	condition, pageParam := rc.BindQueryAndPage[entity.MachineProbe]()
	biz.ErrIsNil(mp.machineAccess.CheckByCode(rc.MetaCtx, condition.MachineCode))
	result, err := mp.probeApp.GetPageList(rc.MetaCtx, condition, pageParam, "id desc")
	biz.ErrIsNil(err)
	rc.ResData = result
}

func (mp *MachineProbe) Save(rc *req.Ctx) {
	probeForm, probe := rc.BindJsonAndCopyTo[form.MachineProbeForm, entity.MachineProbe]()
	rc.ReqParam = probeForm
	biz.ErrIsNil(mp.machineAccess.CheckByCode(rc.MetaCtx, probe.MachineCode))
	if probe.Id != 0 {
		old, err := mp.probeApp.GetById(rc.MetaCtx, probe.Id)
		biz.ErrIsNil(err, "probe not found")
		biz.ErrIsNil(mp.machineAccess.CheckByCode(rc.MetaCtx, old.MachineCode))
	}
	biz.ErrIsNil(mp.probeApp.SaveProbe(rc.MetaCtx, probe))
}

func (mp *MachineProbe) Delete(rc *req.Ctx) {
	ids := rc.PathParam("ids")
	rc.ReqParam = ids
	for _, value := range strings.Split(ids, ",") {
		id := cast.ToUint64(value)
		probe, err := mp.probeApp.GetById(rc.MetaCtx, id)
		biz.ErrIsNil(err, "probe not found")
		biz.ErrIsNil(mp.machineAccess.CheckByCode(rc.MetaCtx, probe.MachineCode))
		biz.ErrIsNil(mp.probeApp.DeleteProbe(rc.MetaCtx, id))
	}
}

func (mp *MachineProbe) Run(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	probe, err := mp.probeApp.GetById(rc.MetaCtx, id)
	biz.ErrIsNil(err, "probe not found")
	biz.ErrIsNil(mp.machineAccess.CheckByCode(rc.MetaCtx, probe.MachineCode))
	rc.ReqParam = id
	check, err := mp.probeApp.RunNow(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	rc.ResData = check
}

func (mp *MachineProbe) Checks(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	probe, err := mp.probeApp.GetById(rc.MetaCtx, id)
	biz.ErrIsNil(err, "probe not found")
	biz.ErrIsNil(mp.machineAccess.CheckByCode(rc.MetaCtx, probe.MachineCode))
	condition, pageParam := rc.BindQueryAndPage[entity.MachineProbeCheck]()
	condition.ProbeId = id
	result, err := mp.probeApp.GetCheckPageList(rc.MetaCtx, condition, pageParam, "id desc")
	biz.ErrIsNil(err)
	rc.ResData = result
}
