package api

import (
	"context"
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/mask"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

type DbMask struct {
	maskApp     mask.MaskRuleApp     `inject:"T"`
	instanceApp application.Instance `inject:"T"`
	dbApp       application.Db       `inject:"T"`
	tagApp      tagapp.TagTreeReader `inject:"T"`
}

func (d *DbMask) ReqConfs() *req.Confs {
	// 脱敏配置与其它管理页同形，走专用权限码（菜单「数据脱敏」下挂的按钮码）：
	// db:mask 查看、db:mask:save 保存/启停、db:mask:del 删除。不复用 db:save：后者是数据库
	// 常规管理能力，带它会顺带获得全局脱敏规则的改配置权；专用码默认不授任何非超管角色。
	reqs := [...]*req.Conf{
		// 分页获取脱敏规则
		req.NewGet("/mask-rules", d.Rules).RequiredPermissionCode("db:mask"),
		// 保存脱敏规则
		req.NewPost("/mask-rules", d.SaveRule).Log(req.NewLogSaveI(imsg.LogDbMaskRuleSave)).RequiredPermissionCode("db:mask:save"),
		req.NewPut("/mask-rules", d.SaveRule).Log(req.NewLogSaveI(imsg.LogDbMaskRuleSave)).RequiredPermissionCode("db:mask:save"),
		// 删除脱敏规则
		req.NewDelete("/mask-rules/:id", d.DeleteRule).Log(req.NewLogSaveI(imsg.LogDbMaskRuleDelete)).RequiredPermissionCode("db:mask:del"),

		// 分页获取脱敏列标签
		req.NewGet("/mask-columns", d.Columns).RequiredPermissionCode("db:mask"),
		// 保存脱敏列标签
		req.NewPost("/mask-columns", d.SaveColumn).Log(req.NewLogSaveI(imsg.LogDbMaskTagSave)).RequiredPermissionCode("db:mask:save"),
		req.NewPut("/mask-columns", d.SaveColumn).Log(req.NewLogSaveI(imsg.LogDbMaskTagSave)).RequiredPermissionCode("db:mask:save"),
		// 删除脱敏列标签
		req.NewDelete("/mask-columns/:id", d.DeleteColumn).Log(req.NewLogSaveI(imsg.LogDbMaskTagDelete)).RequiredPermissionCode("db:mask:del"),
	}

	return req.NewConfs("/dbs", reqs[:]...)
}

// Rules 分页获取脱敏规则
// @router /api/dbs/mask-rules [get]
func (d *DbMask) Rules(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DbMaskRuleQuery]()
	res, err := d.maskApp.GetRulePageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// SaveRule 保存脱敏规则
// @router /api/dbs/mask-rules [post]
func (d *DbMask) SaveRule(rc *req.Ctx) {
	form := rc.BindJson[form.DbMaskRuleForm]()
	rc.ReqParam = form

	rule := &entity.DbMaskRule{
		Name:      form.Name,
		MatchType: form.MatchType,
		Pattern:   form.Pattern,
		Algorithm: form.Algorithm,
		Params:    form.Params,
		Status:    form.Status,
		Weight:    form.Weight,
		Remark:    form.Remark,
	}
	rule.Id = form.Id
	biz.ErrIsNil(d.maskApp.SaveRule(rc.MetaCtx, rule))
}

// DeleteRule 删除脱敏规则
// @router /api/dbs/mask-rules/:id [delete]
func (d *DbMask) DeleteRule(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "id error")
	rc.ReqParam = id
	biz.ErrIsNil(d.maskApp.DeleteRule(rc.MetaCtx, id))
}

// Columns 分页获取脱敏列标签
// @router /api/dbs/mask-columns [get]
func (d *DbMask) Columns(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DbMaskColumnQuery]()
	if queryCond.InstanceCode != "" {
		assertInstanceResourceAccess(rc, d.instanceApp, queryCond.InstanceCode)
	} else {
		queryCond.AccessibleInstanceCodes = d.accessibleInstanceCodes(rc.MetaCtx, rc.GetLoginAccount().Id)
	}
	res, err := d.maskApp.GetTagPageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// accessibleInstanceCodes 返回当前账号可访问的数据库实例 code，供跨实例列表在分页前收窄范围。
func (d *DbMask) accessibleInstanceCodes(ctx context.Context, accountId uint64) []string {
	codes := d.tagApp.GetAccountResourceCodes(ctx, accountId, "", tagentity.TagTypeDbInstance)
	if len(codes) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(codes))
	deduped := make([]string, 0, len(codes))
	for _, code := range codes {
		if !seen[code] {
			seen[code] = true
			deduped = append(deduped, code)
		}
	}
	return deduped
}

// SaveColumn 保存脱敏列标签
// @router /api/dbs/mask-columns [post]
func (d *DbMask) SaveColumn(rc *req.Ctx) {
	form := rc.BindJson[form.DbMaskColumnForm]()
	rc.ReqParam = form

	tag := &entity.DbMaskColumn{
		InstanceCode: form.InstanceCode,
		DbCode:       form.DbCode,
		DbName:       form.DbName,
		MatchTable:   form.TableName,
		ColumnName:   form.ColumnName,
		Action:       form.Action,
		RuleId:       form.RuleId,
		Algorithm:    form.Algorithm,
		Params:       form.Params,
		Remark:       form.Remark,
	}
	tag.Id = form.Id
	d.resolveColumnDb(rc.MetaCtx, tag)
	assertInstanceResourceAccess(rc, d.instanceApp, tag.InstanceCode)
	if tag.Id > 0 {
		existing, err := d.maskApp.GetTagById(rc.MetaCtx, tag.Id)
		biz.ErrIsNil(err)
		biz.IsTrue(existing != nil && existing.InstanceCode == tag.InstanceCode, "mask column tag does not belong to this instance")
	}
	biz.ErrIsNil(d.maskApp.SaveTag(rc.MetaCtx, tag))
}

// resolveColumnDb 以稳定 code 为数据库标签身份并派生实例 code；实例级通配标签仍使用 instanceCode。
func (d *DbMask) resolveColumnDb(ctx context.Context, tag *entity.DbMaskColumn) {
	if tag.DbCode != "" {
		db, err := d.dbApp.GetByCode(ctx, tag.DbCode)
		biz.ErrIsNil(err)
		biz.IsTrue(db != nil, "db not found")
		tag.InstanceCode = db.InstanceCode
		biz.IsTrue(maskColumnDbNameMatches(db, tag.DbName), "db code does not match db name")
		return
	}
	if tag.DbName == "" {
		biz.NotEmpty(tag.InstanceCode, "instance code is required")
		return
	}
	biz.IsTrue(false, "db code is required")
}

func maskColumnDbNameMatches(db *entity.Db, dbName string) bool {
	return db.AllowsDatabase(dbName)
}

// DeleteColumn 删除脱敏列标签
// @router /api/dbs/mask-columns/:id [delete]
func (d *DbMask) DeleteColumn(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "id error")
	tag, err := d.maskApp.GetTagById(rc.MetaCtx, id)
	biz.ErrIsNil(err)
	biz.IsTrue(tag != nil, "mask column tag not found")
	assertInstanceResourceAccess(rc, d.instanceApp, tag.InstanceCode)
	rc.ReqParam = id
	biz.ErrIsNil(d.maskApp.DeleteTag(rc.MetaCtx, id))
}
