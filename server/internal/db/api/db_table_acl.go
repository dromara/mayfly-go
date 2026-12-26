package api

import (
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/imsg"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

// DbTableAcl 表访问控制的配置入口。
//
// 规则统一存放在 t_resource_policy（db.table 策略），这里是 db 模块的配置视图：
// 权限码沿用 db:save——这是「编辑某个库的配置」而不是一项独立业务能力，
// 另造代码会让同一件事在角色配置页里分成两处勾选。
type DbTableAcl struct {
	tableAclApp sqlexec.TableAclAdmin `inject:"T"`
	dbApp       application.Db        `inject:"T"`
	accessApp   accessapp.Access      `inject:"T"`
}

// assertDbAccess 配置入口的资源可达校验（表访问控制 / 文生 SQL 词典等共用）。
//
// 权限码只说明「这个账号能改配置」，不说明「能改哪个库的配置」：缺了这一步，
// 任何持 db:save 的团队账号都能列举他库的保护名单、删他库规则，甚至写一条 allow
// 规则把他库直接锁成白名单模式。
func assertDbAccess(rc *req.Ctx, dbApp application.Db, accessApp accessapp.Access, dbCode string) {
	biz.NotEmpty(dbCode, "dbCode error")
	db, err := dbApp.GetByCode(rc.MetaCtx, dbCode)
	biz.ErrIsNil(err)
	biz.IsTrue(db != nil && db.Code != "", "db not found")
	biz.ErrIsNilAppendErr(accessApp.CheckByCode(rc.MetaCtx, int8(tagentity.TagTypeDb), db.Code), "%s")
}

func (d *DbTableAcl) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 某库的保护名单
		req.NewGet("/table-acls", d.List).RequiredPermissionCode("db:save"),
		req.NewPost("/table-acls", d.Save).Log(req.NewLogSaveI(imsg.LogDbTableAclSave)).RequiredPermissionCode("db:save"),
		req.NewPut("/table-acls", d.Save).Log(req.NewLogSaveI(imsg.LogDbTableAclSave)).RequiredPermissionCode("db:save"),
		req.NewDelete("/table-acls/:id", d.Delete).Log(req.NewLogSaveI(imsg.LogDbTableAclDelete)).RequiredPermissionCode("db:save"),
	}

	return req.NewConfs("/dbs", reqs[:]...)
}

// List 某库的表访问控制规则
// @router /api/dbs/table-acls [get]
func (d *DbTableAcl) List(rc *req.Ctx) {
	dbCode := rc.Query("dbCode")
	assertDbAccess(rc, d.dbApp, d.accessApp, dbCode)
	res, err := d.tableAclApp.ListByDb(rc.MetaCtx, dbCode)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// Save 保存表访问控制规则（同一库同一张表只保留一条）
// @router /api/dbs/table-acls [post]
func (d *DbTableAcl) Save(rc *req.Ctx) {
	f := rc.BindJson[form.DbTableAclForm]()
	rc.ReqParam = f

	assertDbAccess(rc, d.dbApp, d.accessApp, f.DbCode)
	if f.Id > 0 {
		// 规则归属必须与请求里的 dbCode 一致：否则可借 id 直接改到他库的规则上
		existing, err := d.tableAclApp.GetTableAcl(rc.MetaCtx, uint64(f.Id))
		biz.ErrIsNil(err)
		biz.IsTrue(existing != nil && existing.DbCode == f.DbCode, "acl rule does not belong to this db")
	}

	acl := &dto.TableAclVO{
		DbCode:  f.DbCode,
		Table:   f.TableName,
		Effect:  f.Effect,
		RoleIds: []uint64(f.RoleIds),
		Remark:  f.Remark,
	}
	acl.Id = uint64(f.Id)
	biz.ErrIsNil(d.tableAclApp.SaveAcl(rc.MetaCtx, acl))
}

// Delete 删除表访问控制规则
// @router /api/dbs/table-acls/:id [delete]
func (d *DbTableAcl) Delete(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "id error")
	existing, err := d.tableAclApp.GetTableAcl(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	biz.IsTrue(existing != nil, "acl rule not found")
	assertDbAccess(rc, d.dbApp, d.accessApp, existing.DbCode)
	rc.ReqParam = id
	biz.ErrIsNil(d.tableAclApp.DeleteAcl(rc.MetaCtx, id))
}
