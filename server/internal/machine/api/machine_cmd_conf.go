package api

import (
	"mayfly-go/internal/machine/api/form"
	"mayfly-go/internal/machine/api/vo"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/application/dto"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/imsg"

	"github.com/spf13/cast"

	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

type MachineCmdConf struct {
	machineCmdConfApp application.MachineCmdConf `inject:"T"`
	tagTreeRelateApp  tagapp.TagTreeRelate       `inject:"T"`
	tagTreeApp        tagapp.TagTreeChecker      `inject:"T"`
}

func (mcc *MachineCmdConf) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", mcc.MachineCmdConfs),

		req.NewPost("", mcc.Save).Log(req.NewLogSaveI(imsg.LogMachineSecurityCmdSave)).RequiredPermissionCode("cmdconf:save"),

		req.NewDelete(":id", mcc.Delete).Log(req.NewLogSaveI(imsg.LogMachineSecurityCmdDelete)).RequiredPermissionCode("cmdconf:del"),
	}

	return req.NewConfs("machine/security/cmd-confs", reqs[:]...)
}

func (m *MachineCmdConf) MachineCmdConfs(rc *req.Ctx) {
	cond := rc.BindQuery[entity.MachineCmdConf]()

	var vos []*vo.MachineCmdConfVO
	err := m.machineCmdConfApp.ListByCondToAny(cond, &vos)
	biz.ErrIsNil(err)

	m.tagTreeRelateApp.FillTagInfo(tagentity.TagRelateTypeMachineCmd, collx.ArrayMap(vos, func(mvo *vo.MachineCmdConfVO) tagentity.IRelateTag {
		return mvo
	})...)

	rc.ResData = vos
}

func (m *MachineCmdConf) Save(rc *req.Ctx) {
	cmdForm, mcj := rc.BindJsonAndCopyTo[form.MachineCmdConfForm, entity.MachineCmdConf]()
	rc.ReqParam = cmdForm
	if mcj.Id == 0 && mcj.Status == 0 {
		mcj.Status = entity.MachineCmdConfStatusEnable
	}
	biz.IsTrue(mcj.Status == entity.MachineCmdConfStatusEnable || mcj.Status == entity.MachineCmdConfStatusDisable, "invalid command rule status")

	err := m.machineCmdConfApp.SaveCmdConf(rc.MetaCtx, &dto.SaveMachineCmdConf{
		CmdConf:   mcj,
		CodePaths: cmdForm.CodePaths,
	})
	biz.ErrIsNil(err)
}

func (m *MachineCmdConf) Delete(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	tagPaths, err := m.tagTreeRelateApp.GetTagPathsByRelate(tagentity.TagRelateTypeMachineCmd, id)
	biz.ErrIsNil(err)
	account := rc.GetLoginAccount()
	biz.IsTrue(account != nil, "login account not found")
	biz.ErrIsNil(m.tagTreeApp.CanAccess(account.Id, tagPaths...))
	biz.ErrIsNil(m.machineCmdConfApp.DeleteCmdConf(rc.MetaCtx, id))
}
