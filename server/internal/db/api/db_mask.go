package api

import (
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/mask"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"

	"github.com/spf13/cast"
)

type DbMask struct {
	maskApp     mask.MaskRuleApp      `inject:"T"`
	instanceApp application.Instance  `inject:"T"`
	dbApp       application.Db        `inject:"T"`
	tagApp      tagapp.TagTreeService `inject:"T"`
}

func (d *DbMask) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 分页获取脱敏规则
		req.NewGet("/mask-rules", d.Rules).RequiredPermissionCode("db:save"),
		// 保存脱敏规则
		req.NewPost("/mask-rules", d.SaveRule).Log(req.NewLogSaveI(imsg.LogDbMaskRuleSave)).RequiredPermissionCode("db:save"),
		req.NewPut("/mask-rules", d.SaveRule).Log(req.NewLogSaveI(imsg.LogDbMaskRuleSave)).RequiredPermissionCode("db:save"),
		// 删除脱敏规则
		req.NewDelete("/mask-rules/:id", d.DeleteRule).Log(req.NewLogSaveI(imsg.LogDbMaskRuleDelete)).RequiredPermissionCode("db:save"),

		// 分页获取脱敏列标签
		req.NewGet("/mask-columns", d.Columns).RequiredPermissionCode("db:save"),
		// 保存脱敏列标签
		req.NewPost("/mask-columns", d.SaveColumn).Log(req.NewLogSaveI(imsg.LogDbMaskTagSave)).RequiredPermissionCode("db:save"),
		req.NewPut("/mask-columns", d.SaveColumn).Log(req.NewLogSaveI(imsg.LogDbMaskTagSave)).RequiredPermissionCode("db:save"),
		// 删除脱敏列标签
		req.NewDelete("/mask-columns/:id", d.DeleteColumn).Log(req.NewLogSaveI(imsg.LogDbMaskTagDelete)).RequiredPermissionCode("db:save"),
	}

	return req.NewConfs("/dbs", reqs[:]...)
}

// Rules 分页获取脱敏规则
// @router /api/dbs/mask-rules [get]
func (d *DbMask) Rules(rc *req.Ctx) {
	requireAdmin(rc)
	queryCond := rc.BindQuery[entity.DbMaskRuleQuery]()
	res, err := d.maskApp.GetRulePageList(queryCond)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// SaveRule 保存脱敏规则
// @router /api/dbs/mask-rules [post]
func (d *DbMask) SaveRule(rc *req.Ctx) {
	requireAdmin(rc)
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
	requireAdmin(rc)
	id := cast.ToUint64(rc.PathParam("id"))
	biz.IsTrue(id > 0, "id error")
	rc.ReqParam = id
	biz.ErrIsNil(d.maskApp.DeleteRule(rc.MetaCtx, id))
}

// Columns 分页获取脱敏列标签
// @router /api/dbs/mask-columns [get]
func (d *DbMask) Columns(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DbMaskColumnQuery]()
	if queryCond.InstanceId > 0 {
		assertInstanceResourceAccess(rc, d.instanceApp, d.tagApp, queryCond.InstanceId)
	} else {
		instanceIds, err := d.accessibleInstanceIds(rc.GetLoginAccount().Id)
		biz.ErrIsNil(err)
		queryCond.AccessibleInstanceIds = instanceIds
	}
	res, err := d.maskApp.GetTagPageList(queryCond)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// accessibleInstanceIds 返回当前账号可访问的数据库实例 id，供跨实例列表在分页前收窄范围。
func (d *DbMask) accessibleInstanceIds(accountId uint64) ([]uint64, error) {
	codes := d.tagApp.GetAccountResourceCodes(accountId, "", tagentity.TagTypeDbInstance)
	if len(codes) == 0 {
		return []uint64{}, nil
	}

	ids := make([]uint64, 0, len(codes))
	for pageNum := 1; ; pageNum++ {
		res, err := d.instanceApp.GetPageList(&entity.DbInstanceQuery{
			PageParam: model.PageParam{PageNum: pageNum, PageSize: model.MaxPageSize},
			Codes:     codes,
		})
		if err != nil {
			return nil, err
		}
		for _, instance := range res.List {
			ids = append(ids, instance.Id)
		}
		if len(res.List) < model.MaxPageSize {
			break
		}
	}
	return collx.ArrayDeduplicate(ids), nil
}

// SaveColumn 保存脱敏列标签
// @router /api/dbs/mask-columns [post]
func (d *DbMask) SaveColumn(rc *req.Ctx) {
	form := rc.BindJson[form.DbMaskColumnForm]()
	rc.ReqParam = form

	tag := &entity.DbMaskColumn{
		InstanceId: form.InstanceId,
		DbCode:     form.DbCode,
		DbName:     form.DbName,
		MatchTable: form.TableName,
		ColumnName: form.ColumnName,
		Action:     form.Action,
		RuleId:     form.RuleId,
		Algorithm:  form.Algorithm,
		Params:     form.Params,
		Remark:     form.Remark,
	}
	tag.Id = form.Id
	d.resolveColumnDb(tag)
	assertInstanceResourceAccess(rc, d.instanceApp, d.tagApp, tag.InstanceId)
	if tag.Id > 0 {
		existing, err := d.maskApp.GetTagById(tag.Id)
		biz.ErrIsNil(err)
		biz.IsTrue(existing != nil && existing.InstanceId == tag.InstanceId, "mask column tag does not belong to this instance")
	}
	biz.ErrIsNil(d.maskApp.SaveTag(rc.MetaCtx, tag))
}

// resolveColumnDb 以稳定 code 为数据库标签身份并派生实例 id；实例级通配标签仍使用 instanceId。
func (d *DbMask) resolveColumnDb(tag *entity.DbMaskColumn) {
	if tag.DbCode != "" {
		db := &entity.Db{}
		biz.ErrIsNil(d.dbApp.GetByCond(model.NewCond().Eq("code", tag.DbCode).Dest(db)))
		tag.InstanceId = db.InstanceId
		biz.IsTrue(maskColumnDbNameMatches(db, tag.DbName), "db code does not match db name")
		return
	}
	if tag.DbName == "" {
		biz.IsTrue(tag.InstanceId > 0, "instance id is required")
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
	tag, err := d.maskApp.GetTagById(id)
	biz.ErrIsNil(err)
	biz.IsTrue(tag != nil, "mask column tag not found")
	assertInstanceResourceAccess(rc, d.instanceApp, d.tagApp, tag.InstanceId)
	rc.ReqParam = id
	biz.ErrIsNil(d.maskApp.DeleteTag(rc.MetaCtx, id))
}
