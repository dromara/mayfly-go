package api

import (
	"context"
	"mayfly-go/internal/machine/api/form"
	"mayfly-go/internal/machine/api/vo"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/jsonx"
	"mayfly-go/pkg/utils/stringx"
	"strings"
	"time"

	"github.com/spf13/cast"
)

type MachineScript struct {
	machineScriptApp application.MachineScript `inject:"T"`
	machineApp       application.Machine       `inject:"T"`
	machineAccess    application.MachineAccess `inject:"T"`
}

func (ms *MachineScript) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取指定机器脚本列表
		req.NewGet(":machineId/scripts", ms.MachineScripts).RequiredPermissionCode("machine:script"),

		req.NewGet("/scripts/categorys", ms.MachineScriptCategorys),

		req.NewPost(":machineId/scripts", ms.SaveMachineScript).Log(req.NewLogSave("机器-保存脚本")).RequiredPermissionCode("machine:script:save"),

		req.NewDelete(":machineId/scripts/:scriptId", ms.DeleteMachineScript).Log(req.NewLogSave("机器-删除脚本")).RequiredPermissionCode("machine:script:del"),

		req.NewGet("scripts/:scriptId/:ac/run", ms.RunMachineScript).Log(req.NewLogSave("机器-执行脚本")).RequiredPermissionCode("machine:script:run"),
	}

	return req.NewConfs("machines", reqs[:]...)
}

func (m *MachineScript) checkScriptMachineAccess(ctx context.Context, machineId uint64) error {
	if machineId == application.Common_Script_Machine_Id {
		return nil
	}
	return m.machineAccess.CheckById(ctx, machineId)
}

func (m *MachineScript) MachineScripts(rc *req.Ctx) {
	condition := &entity.MachineScript{MachineId: GetMachineId(rc), Category: rc.Query("category")}
	biz.ErrIsNil(m.checkScriptMachineAccess(rc.MetaCtx, condition.MachineId))
	res, err := m.machineScriptApp.GetPageList(condition, rc.GetPageParam())
	biz.ErrIsNil(err)
	rc.ResData = model.PageResultConv[*entity.MachineScript, *vo.MachineScriptVO](res)
}

func (m *MachineScript) MachineScriptCategorys(rc *req.Ctx) {
	res, err := m.machineScriptApp.GetScriptCategorys(rc.MetaCtx)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (m *MachineScript) SaveMachineScript(rc *req.Ctx) {
	form, machineScript := rc.BindJsonAndCopyTo[form.MachineScriptForm, entity.MachineScript]()

	rc.ReqParam = form
	biz.ErrIsNil(m.checkScriptMachineAccess(rc.MetaCtx, machineScript.MachineId))
	if machineScript.Id != 0 {
		oldScript, err := m.machineScriptApp.GetById(machineScript.Id)
		biz.ErrIsNil(err, "script not found")
		biz.ErrIsNil(m.checkScriptMachineAccess(rc.MetaCtx, oldScript.MachineId))
		biz.IsTrue(oldScript.MachineId == machineScript.MachineId, "script machine cannot be changed")
	}
	biz.ErrIsNil(m.machineScriptApp.Save(rc.MetaCtx, machineScript))
}

func (m *MachineScript) DeleteMachineScript(rc *req.Ctx) {
	idsStr := rc.PathParam("scriptId")
	rc.ReqParam = idsStr
	ids := strings.Split(idsStr, ",")

	for _, v := range ids {
		script, err := m.machineScriptApp.GetById(cast.ToUint64(v))
		biz.ErrIsNil(err, "script not found")
		if script.MachineId != application.Common_Script_Machine_Id {
			biz.ErrIsNil(m.checkScriptMachineAccess(rc.MetaCtx, script.MachineId))
		}
		m.machineScriptApp.Delete(rc.MetaCtx, script.Id)
	}
}

func (m *MachineScript) RunMachineScript(rc *req.Ctx) {
	scriptId := GetMachineScriptId(rc)
	ac := GetMachineAc(rc)
	ms, err := m.machineScriptApp.GetById(scriptId, "MachineId", "Name", "Script")
	biz.ErrIsNil(err, "script not found")

	script := ms.Script
	// 如果有脚本参数，则用脚本参数替换脚本中的模板占位符参数
	if params := rc.Query("params"); params != "" {
		p, err := jsonx.ToMapByStr(params)
		biz.ErrIsNil(err)
		script, err = stringx.TemplateParse(ms.Script, p)
		biz.ErrIsNilAppendErr(err, "failed to parse the script template parameter: %s")
	}
	biz.ErrIsNilAppendErr(m.machineAccess.CheckByAc(rc.MetaCtx, ac), "%s")
	cli, err := m.machineApp.GetCliByAc(rc.MetaCtx, ac)
	biz.ErrIsNilAppendErr(err, "connection error: %s")

	if ms.MachineId != application.Common_Script_Machine_Id && ms.MachineId != cli.Info.Id {
		biz.IsTrue(false, "script does not belong to the target machine")
	}

	notice, err := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, script)
	biz.ErrIsNilAppendErr(err, "failed to execute: %s")

	res, err := cli.RunWithTimeout(120*time.Second, script)
	if notice != "" {
		res = notice + "\n" + res
	}
	// 记录请求参数
	rc.ReqParam = collx.Kvs("machine", cli.Info, "scriptId", scriptId, "name", ms.Name)
	biz.ErrIsNilAppendErr(err, "failed to execute: %s")
	rc.ResData = res
}

func GetMachineScriptId(rc *req.Ctx) uint64 {
	scriptId := cast.ToUint64(rc.PathParam("scriptId"))
	biz.IsTrue(scriptId > 0, "scriptId error")
	return scriptId
}
