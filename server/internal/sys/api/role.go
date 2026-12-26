package api

import (
	"mayfly-go/internal/sys/api/form"
	"mayfly-go/internal/sys/api/vo"
	"mayfly-go/internal/sys/application"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
)

type Role struct {
	roleApp application.Role `inject:"T"`
}

func (r *Role) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 角色清单暴露整个授权结构（含哪些角色存在/可被关联），与新增/删除同属角色管理面
		req.NewGet("", r.Roles).RequiredPermissionCode("role"),

		req.NewPost("", r.SaveRole).Log(req.NewLogSaveI(imsg.LogRoleSave)).RequiredPermissionCode("role:add"),

		// 创建与更新分成两条路由各自挂码：合在一条路由里按 id 判码会让鉴权晚于参数绑定，
		// 无权限账号先吃到 403「字段必填」，既泄露表单结构又绕过前端按 501 跳未授权页的分支
		req.NewPut(":id", r.UpdateRole).Log(req.NewLogSaveI(imsg.LogRoleSave)).RequiredPermissionCode("role:update"),

		req.NewDelete(":id", r.DelRole).Log(req.NewLogSaveI(imsg.LogRoleDelete)).RequiredPermissionCode("role:del"),

		req.NewGet(":id/resourceIds", r.RoleResourceIds),

		req.NewGet(":id/resources", r.RoleResource),

		req.NewPost(":id/resources", r.SaveResource).Log(req.NewLogSaveI(imsg.LogAssignRoleResource)).RequiredPermissionCode("role:saveResources"),

		req.NewGet(":id/accounts", r.RoleAccount),
	}

	return req.NewConfs("sys/roles", reqs[:]...)
}

func (r *Role) Roles(rc *req.Ctx) {
	cond := rc.BindQuery[entity.RoleQuery]()

	notIdsStr := rc.Query("notIds")
	if notIdsStr != "" {
		cond.NotIds = collx.ArrayMap(strings.Split(notIdsStr, ","), func(val string) uint64 {
			return cast.ToUint64(val)
		})
	}
	ids := rc.Query("ids")
	if ids != "" {
		cond.Ids = collx.ArrayMap(strings.Split(ids, ","), func(val string) uint64 {
			return cast.ToUint64(val)
		})
	}

	res, err := r.roleApp.GetPageList(rc.MetaCtx, cond)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// 保存角色信息
func (r *Role) SaveRole(rc *req.Ctx) {
	form, role := rc.BindJsonAndCopyTo[form.RoleForm, entity.Role]()
	rc.ReqParam = form

	// 创建入口不接受带 id 的提交：否则只授 role:add 的角色可以经由本路由改已有角色
	biz.IsTrue(role.Id == 0, "role id must be empty when creating")
	// 必须接住返回的 error：早先是裸调用，非 panic 类失败（如查重回源报错）会被吞掉，
	// 界面收到 success 但角色根本没落库
	biz.ErrIsNil(r.roleApp.SaveRole(rc.MetaCtx, role))
}

// UpdateRole 按 id 更新角色（编码不可改，见 SaveRole 内的实体约定）
func (r *Role) UpdateRole(rc *req.Ctx) {
	form, role := rc.BindJsonAndCopyTo[form.RoleForm, entity.Role]()
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "invalid role id")
	role.Id = id
	rc.ReqParam = form

	biz.ErrIsNil(r.roleApp.SaveRole(rc.MetaCtx, role))
}

// 删除角色及其资源关联关系
func (r *Role) DelRole(rc *req.Ctx) {
	idsStr := rc.PathParam("id")
	rc.ReqParam = collx.Kvs("ids", idsStr)
	ids := strings.Split(idsStr, ",")

	for _, v := range ids {
		biz.ErrIsNil(r.roleApp.DeleteRole(rc.MetaCtx, cast.ToUint64(v)))
	}
}

// 获取角色关联的资源id数组，用于分配资源时回显已拥有的资源
func (r *Role) RoleResourceIds(rc *req.Ctx) {
	rids, err := r.roleApp.GetRoleResourceIds(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	rc.ResData = rids
}

// 查看角色关联的资源树信息
func (r *Role) RoleResource(rc *req.Ctx) {
	var resources vo.ResourceManageVOList
	biz.ErrIsNil(r.roleApp.GetRoleResources(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")), &resources))
	rc.ResData = resources.ToTrees(0)
}

// 保存角色资源
func (r *Role) SaveResource(rc *req.Ctx) {
	form := rc.BindJson[form.RoleResourceForm]()
	rc.ReqParam = form

	// 将,拼接的字符串进行切割并转换
	newIds := collx.ArrayMap[string, uint64](strings.Split(form.ResourceIds, ","), func(val string) uint64 {
		return cast.ToUint64(val)
	})

	biz.ErrIsNilAppendErr(r.roleApp.SaveRoleResource(rc.MetaCtx, form.Id.Uint64(), newIds), "save role resource failed: %s")
}

// 查看角色关联的用户
func (r *Role) RoleAccount(rc *req.Ctx) {
	cond := rc.BindQuery[entity.RoleAccountQuery]()
	cond.RoleId = cast.ToUint64(rc.PathParam("id"))
	res, err := r.roleApp.GetRoleAccountPage(rc.MetaCtx, cond)
	biz.ErrIsNil(err)
	rc.ResData = res
}
