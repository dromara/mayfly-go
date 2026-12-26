package api

import (
	"mayfly-go/internal/label/api/form"
	"mayfly-go/internal/label/application"
	"mayfly-go/internal/label/domain/entity"
	"mayfly-go/internal/label/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

type Label struct {
	labelApp        application.Label        `inject:"T"`
	labelBindingApp application.LabelBinding `inject:"T"`
}

func (l *Label) ReqConfs() *req.Confs {
	// 标签页的「创建」按钮已用 v-auth='label:save' 挡着，后端必须同样校验，否则那道拦截只是
	// 视觉上的：任何登录账号直接调接口就能改全平台的标签与绑定关系
	reqs := [...]*req.Conf{
		req.NewGet("", l.List).RequiredPermissionCode("label:base"),
		req.NewGet("keys", l.ListKeys).RequiredPermissionCode("label:base"),
		req.NewGet("values", l.ListValues).RequiredPermissionCode("label:base"),
		req.NewGet("autocomplete", l.Autocomplete).RequiredPermissionCode("label:base"),
		req.NewPost("", l.Save).Log(req.NewLogSaveI(imsg.LogLabelSave)).RequiredPermissionCode("label:save"),
		req.NewPut(":id", l.Update).Log(req.NewLogSaveI(imsg.LogLabelSave)).RequiredPermissionCode("label:save"),
		req.NewDelete(":id", l.Delete).Log(req.NewLogSaveI(imsg.LogLabelDelete)).RequiredPermissionCode("label:del"),

		// 绑定相关（目标统一以 targetCode 标识：资源 code 或非资源目标的十进制 id 字符串）
		req.NewGet("bindings/:targetType/:targetCode", l.ListBindings).RequiredPermissionCode("label:base"),
		req.NewPost("bindings", l.SaveBindings).RequiredPermissionCode("label:save"),
		req.NewDelete("bindings/:labelId/:targetType/:targetCode", l.DeleteBinding).RequiredPermissionCode("label:del"),
		// 批量填充标签（类似 TagTree.FillTagInfo）：虽然走 POST，但是只读聚合（按目标查已有绑定），
		// 因此按查看权判定，不能要求写权——否则只会看列表的账号在告警规则页就看不到标签列
		req.NewPost("bindings/fill", l.FillBindings).RequiredPermissionCode("label:base"),
	}
	return req.NewConfs("labels", reqs[:]...)
}

func (l *Label) List(rc *req.Ctx) {
	condition := rc.BindQuery[entity.LabelQuery]()
	res, err := l.labelApp.GetLabelList(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (l *Label) ListKeys(rc *req.Ctx) {
	keys, err := l.labelApp.ListKeys(rc.MetaCtx)
	biz.ErrIsNil(err)
	rc.ResData = keys
}

func (l *Label) ListValues(rc *req.Ctx) {
	labelKey := rc.Query("labelKey")
	values, err := l.labelApp.ListValuesByKey(rc.MetaCtx, labelKey)
	biz.ErrIsNil(err)
	rc.ResData = values
}

func (l *Label) Autocomplete(rc *req.Ctx) {
	labelKey := rc.Query("key")
	items, err := l.labelApp.GetAutocomplete(rc.MetaCtx, labelKey)
	biz.ErrIsNil(err)
	rc.ResData = items
}

func (l *Label) Save(rc *req.Ctx) {
	labelForm := rc.BindJson[form.LabelForm]()
	label := &entity.Label{LabelKey: labelForm.LabelKey, LabelValue: labelForm.LabelValue}
	label.Extra = labelForm.Extra
	biz.ErrIsNil(l.labelApp.SaveLabel(rc.MetaCtx, label))
	rc.ResData = label.Id
}

func (l *Label) Update(rc *req.Ctx) {
	labelForm := rc.BindJson[form.LabelForm]()
	label := &entity.Label{LabelKey: labelForm.LabelKey, LabelValue: labelForm.LabelValue}
	label.Extra = labelForm.Extra
	label.Id = rc.PathId("id", imsg.ErrLabelNotFound)
	biz.ErrIsNil(l.labelApp.SaveLabel(rc.MetaCtx, label))
}

func (l *Label) Delete(rc *req.Ctx) {
	id := rc.PathId("id", imsg.ErrLabelNotFound)
	rc.ReqParam = id
	biz.ErrIsNil(l.labelApp.DeleteLabel(rc.MetaCtx, id))
}

// 绑定相关

func (l *Label) ListBindings(rc *req.Ctx) {
	targetType := rc.PathParam("targetType")
	targetCode := rc.PathParam("targetCode")
	bindings, err := l.labelBindingApp.ListByTarget(rc.MetaCtx, targetType, targetCode)
	biz.ErrIsNil(err)
	rc.ResData = bindings
}

func (l *Label) SaveBindings(rc *req.Ctx) {
	forms := rc.BindJson[[]form.LabelBindingForm]()
	// 按白名单重建绑定项：客户端传入的 id / 审计字段一律忽略
	bindings := make([]*entity.LabelBinding, 0, len(*forms))
	for _, f := range *forms {
		bindings = append(bindings, &entity.LabelBinding{
			LabelId:    f.LabelId,
			TargetType: f.TargetType,
			TargetCode: f.TargetCode,
		})
	}
	if len(bindings) > 0 {
		rc.ReqParam = collx.Kvs("targetType", bindings[0].TargetType, "targetCode", bindings[0].TargetCode)
	}
	biz.ErrIsNil(l.labelBindingApp.SaveBindings(rc.MetaCtx, bindings))
}

func (l *Label) DeleteBinding(rc *req.Ctx) {
	labelId := rc.PathId("labelId", imsg.ErrLabelNotFound)
	targetType := rc.PathParam("targetType")
	targetCode := rc.PathParam("targetCode")
	rc.ReqParam = collx.Kvs("labelId", labelId, "targetType", targetType, "targetCode", targetCode)
	biz.ErrIsNil(l.labelBindingApp.DeleteBinding(rc.MetaCtx, labelId, targetType, targetCode))
}

// FillBindings 批量填充标签绑定信息（类似 TagTree.FillTagInfo）
// 请求体：{"targetType": "alert_rule", "targetCodes": ["1", "2", "3"]}
// 返回：map[targetCode]LabelBindingVO[]
func (l *Label) FillBindings(rc *req.Ctx) {
	type fillReq struct {
		TargetType  string   `json:"targetType" binding:"required,max=50" msg:"required=目标类型不能为空,max=目标类型长度不能超过50个字符"`
		TargetCodes []string `json:"targetCodes"`
	}
	reqBody := rc.BindJson[fillReq]()

	result, err := l.labelBindingApp.ListByTargets(rc.MetaCtx, reqBody.TargetType, reqBody.TargetCodes)
	biz.ErrIsNil(err)
	rc.ResData = result
}
