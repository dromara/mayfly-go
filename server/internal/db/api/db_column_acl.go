package api

import (
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

// DbColumnAcl 列级访问控制的配置入口（与表级同一权限码 db:save）。
// 只依赖列级管理面窄接口：规则统一存放在 t_resource_policy 的 db.column 策略上，
// 这里是 db 模块的配置视图。
type DbColumnAcl struct {
	columnAclApp sqlexec.ColumnAclAdmin `inject:"T"`
	dbApp        application.Db         `inject:"T"`
}

func (d *DbColumnAcl) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("/column-acls", d.List).RequiredPermissionCode("db:save"),
		req.NewPost("/column-acls", d.Save).Log(req.NewLogSaveI(imsg.LogDbColumnAclSave)).RequiredPermissionCode("db:save"),
		req.NewPut("/column-acls", d.Save).Log(req.NewLogSaveI(imsg.LogDbColumnAclSave)).RequiredPermissionCode("db:save"),
		req.NewDelete("/column-acls/:id", d.Delete).Log(req.NewLogSaveI(imsg.LogDbColumnAclDelete)).RequiredPermissionCode("db:save"),
	}

	return req.NewConfs("/dbs", reqs[:]...)
}

// List 某库的列级规则
// @router /api/dbs/column-acls [get]
func (d *DbColumnAcl) List(rc *req.Ctx) {
	dbId := cast.ToUint64(rc.Query("dbId"))
	assertDbResourceAccess(rc, d.dbApp, dbId)
	res, err := d.columnAclApp.ListColumns(rc.MetaCtx, dbId)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// Save 保存列级规则（同库同表同列只保留一条）
// @router /api/dbs/column-acls [post]
func (d *DbColumnAcl) Save(rc *req.Ctx) {
	f := rc.BindJson[form.DbColumnAclForm]()
	rc.ReqParam = f

	acl := &dto.ColumnAclVO{
		DbId:    uint64(f.DbId),
		Table:   f.TableName,
		Column:  f.ColumnName,
		RoleIds: []uint64(f.RoleIds),
		Remark:  f.Remark,
	}
	acl.Id = uint64(f.Id)
	assertDbResourceAccess(rc, d.dbApp, acl.DbId)
	if acl.Id > 0 {
		existing, err := d.columnAclApp.GetColumnById(rc.MetaCtx, acl.Id)
		biz.ErrIsNil(err)
		biz.IsTrue(existing != nil && existing.DbId == acl.DbId, "column acl does not belong to this db")
	}
	biz.ErrIsNil(d.columnAclApp.SaveColumn(rc.MetaCtx, acl))
}

// Delete 删除列级规则
// @router /api/dbs/column-acls/:id [delete]
func (d *DbColumnAcl) Delete(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "id error")
	existing, err := d.columnAclApp.GetColumnById(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	biz.IsTrue(existing != nil, "column acl not found")
	assertDbResourceAccess(rc, d.dbApp, existing.DbId)
	rc.ReqParam = id
	biz.ErrIsNil(d.columnAclApp.DeleteColumn(rc.MetaCtx, id))
}
