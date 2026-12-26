package api

import (
	"mayfly-go/internal/flow/api/form"
	"mayfly-go/internal/flow/api/vo"
	"mayfly-go/internal/flow/application"
	"mayfly-go/internal/flow/application/dto"
	"mayfly-go/internal/flow/domain/entity"
	"mayfly-go/internal/flow/imsg"
	msgapp "mayfly-go/internal/msg/application"
	msgentity "mayfly-go/internal/msg/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/structx"
	"strings"

	"github.com/spf13/cast"
)

type Procdef struct {
	procdefApp       application.Procdef  `inject:"T"`
	tagTreeRelateApp tagapp.TagTreeRelate `inject:"T"`
	msgTmplBizApp    msgapp.MsgTmplBiz    `inject:"T"`
}

func (p *Procdef) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", p.GetProcdefPage),

		req.NewGet("/detail/:id", p.GetProcdefDetail),

		req.NewGet("/:resourceType/:resourceCode", p.GetProcdef),

		req.NewPost("", p.Save).Log(req.NewLogSaveI(imsg.LogProcdefSave)).RequiredPermissionCode("flow:procdef:save"),

		req.NewPost("/flowdef", p.SaveFlowDef).Log(req.NewLogSaveI(imsg.LogProcdefSave)).RequiredPermissionCode("flow:procdef:save"),

		req.NewGet("/flowdef/:id", p.GetFlowDef),

		req.NewGet("/policy-schema", p.GetPolicySchema),

		req.NewGet("/policy-history/:id", p.GetPolicyHistory),

		req.NewPost("/policy-simulate", p.SimulatePolicy),

		req.NewDelete(":id", p.Delete).Log(req.NewLogSaveI(imsg.LogProcdefDelete)).RequiredPermissionCode("flow:procdef:del"),
	}

	return req.NewConfs("/flow/procdefs", reqs[:]...)
}

func (p *Procdef) GetProcdefPage(rc *req.Ctx) {
	cond, page := rc.BindQueryAndPage[entity.Procdef]()

	res, err := p.procdefApp.GetPageList(rc.MetaCtx, cond, page)
	biz.ErrIsNil(err)
	resVo := model.PageResultConv[*entity.ProcdefPagePO, *vo.Procdef](res)

	biz.ErrIsNil(p.tagTreeRelateApp.FillTagInfo(rc.MetaCtx, tagentity.TagRelateTypeFlowDef, collx.ArrayMap(resVo.List, func(mvo *vo.Procdef) tagentity.IRelateTag {
		return mvo
	})...))

	rc.ResData = resVo
}

func (p *Procdef) GetProcdefDetail(rc *req.Ctx) {
	def, err := p.procdefApp.GetById(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	res := new(vo.Procdef)
	biz.ErrIsNil(structx.Copy(res, def))

	biz.ErrIsNil(p.tagTreeRelateApp.FillTagInfo(rc.MetaCtx, tagentity.TagRelateTypeFlowDef, res))

	bizMsgTmpl := &msgentity.MsgTmplBiz{
		BizId:   res.Id,
		BizType: application.FlowTaskNotifyBizKey,
	}
	if p.msgTmplBizApp.GetByCond(rc.MetaCtx, bizMsgTmpl) == nil {
		res.MsgTmplId = &bizMsgTmpl.TmplId
	}

	rc.ResData = res
}

func (p *Procdef) GetProcdef(rc *req.Ctx) {
	resourceType := rc.PathParamInt("resourceType")
	resourceCode := rc.PathParam("resourceCode")
	procdef, err := p.procdefApp.GetProcdefByResource(rc.MetaCtx, int8(resourceType), resourceCode)
	biz.ErrIsNil(err)
	rc.ResData = procdef
}

func (a *Procdef) Save(rc *req.Ctx) {
	form, procdef := rc.BindJsonAndCopyTo[form.Procdef, entity.Procdef]()
	// 触发策略为嵌套结构，显式赋值避免字段拷贝展开后与请求体不一致
	procdef.TriggerPolicy = form.TriggerPolicy
	rc.ReqParam = form
	biz.ErrIsNil(a.procdefApp.SaveProcdef(rc.MetaCtx, &dto.SaveProcdef{
		Procdef:   procdef,
		MsgTmplId: form.MsgTmplId,
		CodePaths: form.CodePaths,
	}))
}

// GetPolicyHistory 返回某流程定义的策略变更时间线（最新的在前）
func (p *Procdef) GetPolicyHistory(rc *req.Ctx) {
	res, err := p.procdefApp.ListPolicyHistory(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")), policyHistoryLimit)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// policyHistoryLimit 时间线一次返回的变更记录条数
const policyHistoryLimit = 50

// GetPolicySchema 下发场景的字段字典、检查项与可复用条件组，驱动前端策略与条件构建器
func (p *Procdef) GetPolicySchema(rc *req.Ctx) {
	rc.ResData = p.procdefApp.PolicySchema(rc.MetaCtx)
}

func (p *Procdef) SimulatePolicy(rc *req.Ctx) {
	reqForm := rc.BindJson[form.ProcdefSimulate]()
	rc.ReqParam = reqForm

	res, err := p.procdefApp.SimulateTrigger(rc.MetaCtx, &dto.SimulateTrigger{
		BizType: reqForm.BizType,
		Policy:  reqForm.Policy,
		Raw:     reqForm.Raw,
	})
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (a *Procdef) SaveFlowDef(rc *req.Ctx) {
	form := rc.BindJson[form.ProcdefFlow]()
	rc.ReqParam = form

	biz.ErrIsNil(a.procdefApp.SaveFlowDef(rc.MetaCtx, &dto.SaveFlowDef{
		Id:      form.Id,
		FlowDef: form.Flow,
	}))
}

func (a *Procdef) GetFlowDef(rc *req.Ctx) {
	defId := cast.ToUint64(rc.PathParam("id"))
	procdef, err := a.procdefApp.GetById(rc.MetaCtx, defId)
	biz.ErrIsNil(err)
	rc.ResData = procdef.GetFlowDef()
}

func (p *Procdef) Delete(rc *req.Ctx) {
	idsStr := rc.PathParam("id")
	rc.ReqParam = idsStr
	ids := strings.Split(idsStr, ",")

	for _, v := range ids {
		biz.ErrIsNilAppendErr(p.procdefApp.DeleteProcdef(rc.MetaCtx, cast.ToUint64(v)), "delete error: %s")
	}
}
