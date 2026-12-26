package api

import (
	"encoding/json"
	"mayfly-go/internal/sys/api/form"
	"mayfly-go/internal/sys/api/vo"
	"mayfly-go/internal/sys/application"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"

	"github.com/spf13/cast"
)

type Resource struct {
	resourceApp application.Resource `inject:"T"`
}

func (r *Resource) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", r.GetAllResourceTree),

		req.NewGet(":id", r.GetById),

		req.NewGet(":id/roles", r.GetResourceRoles),

		req.NewPost("", r.SaveResource).Log(req.NewLogSaveI(imsg.LogResourceSave)).RequiredPermissionCode("resource:add"),

		// 新增与编辑分路由各自挂码，与授权树里 resource:add / resource:update 可分开勾选对齐；
		// 合在一条路由里判码会让鉴权晚于参数绑定（无权限者先收到 403 字段报错）
		req.NewPut(":id", r.UpdateResource).Log(req.NewLogSaveI(imsg.LogResourceSave)).RequiredPermissionCode("resource:update"),

		req.NewPut(":id/:status", r.ChangeStatus).Log(req.NewLogSaveI(imsg.LogChangeResourceStatus)).RequiredPermissionCode("resource:changeStatus"),

		// 排序会改变整棵菜单树的权重列，与新增/变更状态同属菜单权限维护面
		req.NewPost("sort", r.Sort).Log(req.NewLogSaveI(imsg.LogSortResource)).RequiredPermissionCode("resource"),

		req.NewDelete(":id", r.DelResource).Log(req.NewLogSaveI(imsg.LogResourceDelete)).RequiredPermissionCode("resource:delete"),
	}

	return req.NewConfs("sys/resources", reqs[:]...)
}

func (r *Resource) GetAllResourceTree(rc *req.Ctx) {
	var resources vo.ResourceManageVOList
	biz.ErrIsNil(r.resourceApp.ListByCondToAny(rc.MetaCtx, model.NewCond().OrderByAsc("weight"), &resources))
	rc.ResData = resources.ToTrees(0)
}

func (r *Resource) GetById(rc *req.Ctx) {
	res, err := r.resourceApp.GetById(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err, "The resource does not exist")
	rc.ResData = res
}

func (r *Resource) SaveResource(rc *req.Ctx) {
	form, entity := rc.BindJsonAndCopyTo[form.ResourceForm, entity.Resource]()

	rc.ReqParam = form

	// 创建入口不接受带 id 的提交：否则只授 resource:add 的角色可经由本路由改已有菜单/权限点
	biz.IsTrue(entity.Id == 0, "resource id must be empty when creating")

	entity.Meta = marshalResourceMeta(form.Meta)

	biz.ErrIsNil(r.resourceApp.Save(rc.MetaCtx, entity))
}

// UpdateResource 按 id 更新菜单/权限点
func (r *Resource) UpdateResource(rc *req.Ctx) {
	form, entity := rc.BindJsonAndCopyTo[form.ResourceForm, entity.Resource]()
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "invalid resource id")
	entity.Id = id

	rc.ReqParam = form

	entity.Meta = marshalResourceMeta(form.Meta)

	biz.ErrIsNil(r.resourceApp.Save(rc.MetaCtx, entity))
}

func (r *Resource) DelResource(rc *req.Ctx) {
	biz.ErrIsNil(r.resourceApp.Delete(rc.MetaCtx, cast.ToUint64(rc.PathParam("id"))))
}

func (r *Resource) ChangeStatus(rc *req.Ctx) {
	rid := cast.ToUint64(rc.PathParam("id"))
	status := int8(rc.PathParamInt("status"))
	rc.ReqParam = collx.Kvs("id", rid, "status", status)
	biz.ErrIsNil(r.resourceApp.ChangeStatus(rc.MetaCtx, rid, status))
}

func (r *Resource) Sort(rc *req.Ctx) {
	rs := rc.BindJson[[]form.ResourceForm]()
	rc.ReqParam = rs

	for _, v := range *rs {
		sortE := &entity.Resource{Pid: v.Pid, Weight: v.Weight}
		sortE.Id = uint64(v.Id)
		biz.ErrIsNil(r.resourceApp.Sort(rc.MetaCtx, sortE))
	}
}

// marshalResourceMeta 将资源 meta 序列化为 JSON 字符串；序列化失败必须显式报错，不能落成空串。
func marshalResourceMeta(meta any) string {
	b, err := json.Marshal(meta)
	biz.ErrIsNil(err)
	return string(b)
}

// GetResourceRoles
func (r *Resource) GetResourceRoles(rc *req.Ctx) {
	rrs, err := r.resourceApp.GetResourceRoles(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	rc.ResData = rrs
}
