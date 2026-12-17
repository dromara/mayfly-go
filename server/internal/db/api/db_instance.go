package api

import (
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/api/vo"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"

	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
)

type Instance struct {
	instanceApp         application.Instance    `inject:"T"`
	dbApp               application.Db          `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
	tagApp              tagapp.TagTreeService   `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
}

func (d *Instance) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取数据库列表
		req.NewGet("", d.Instances),

		req.NewPost("/test-conn", d.TestConn).RequiredPermissionCode("db:save"),

		req.NewPost("", d.SaveInstance).Log(req.NewLogSaveI(imsg.LogDbInstSave)).RequiredPermissionCode("db:save"),

		// GetInstance 回显实例的凭证口令原文（数据库加密存储，此接口用于展示），按管理档把关
		req.NewGet(":instanceId", d.GetInstance).RequiredPermissionCode("db:save"),

		// 获取数据库实例的所有数据库名
		// 只有「添加库记录」面板调用（该面板本身要 db:save 才能提交），故与实例写操作同档
		req.NewPost("/databases", d.GetDatabaseNames).RequiredPermissionCode("db:save"),

		// 根据授权凭证名获取其所有库名：资源树展开「数据库列表」节点的必经读接口，
		// 前端该入口没有 v-auth 门控（人人可浏览），挂管理档会让只读账号一点开实例就 501→整页 401；
		// 能看哪些库由标签路径把关（GetDatabasesByAc 走浏览型鉴权：授权落在该实例子树内即可）
		req.NewGet("/databases/:ac", d.GetDatabaseNamesByAc).RequiredPermissionCode("db:base"),

		// 实例版本信息：悬浮实例行的详情气泡，同属浏览链路，不得挂管理档
		// （GetDbConnByInstanceId → GetDbConn 已按库标签路径把关资源可达）
		req.NewGet(":instanceId/server-info", d.GetDbServer).RequiredPermissionCode("db:base"),

		req.NewDelete(":instanceId", d.DeleteInstance).Log(req.NewLogSaveI(imsg.LogDbInstDelete)).RequiredPermissionCode("db:save"),
	}

	return req.NewConfs("/instances", reqs[:]...)
}

// Instances 获取数据库实例信息
// @router /api/instances [get]
func (d *Instance) Instances(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DbInstanceQuery]()

	tags := d.tagApp.GetAccountTags(rc.GetLoginAccount().Id, &tagentity.TagTreeQuery{
		TypePaths:     collx.AsArray(tagentity.NewTypePaths(tagentity.TagTypeDbInstance, tagentity.TagTypeAuthCert)),
		CodePathLikes: collx.AsArray(queryCond.TagPath),
	})
	// 不存在可操作的数据库，即没有可操作数据
	if len(tags) == 0 {
		rc.ResData = model.NewEmptyPageResult[any]()
		return
	}

	tagCodePaths := tags.GetCodePaths()
	dbInstCodes := tagentity.GetCodesByCodePaths(tagentity.TagTypeDbInstance, tagCodePaths...)
	queryCond.Codes = dbInstCodes

	res, err := d.instanceApp.GetPageList(queryCond)
	biz.ErrIsNil(err)
	resVo := model.PageResultConv[*entity.DbInstance, *vo.InstanceListVO](res)
	instvos := resVo.List

	// 填充授权凭证信息
	d.resourceAuthCertApp.FillAuthCertByAcNames(tagentity.GetCodesByCodePaths(tagentity.TagTypeAuthCert, tagCodePaths...), collx.ArrayMap(instvos, func(vos *vo.InstanceListVO) tagentity.IAuthCert {
		return vos
	})...)

	rc.ResData = resVo
}

func (d *Instance) TestConn(rc *req.Ctx) {
	form, instance := rc.BindJsonAndCopyTo[form.InstanceForm, entity.DbInstance]()
	biz.IsTrue(len(form.AuthCerts) > 0 && form.AuthCerts[0] != nil, "auth cert cannot be empty")
	if instance.Id > 0 {
		assertInstanceResourceAccess(rc, d.instanceApp, instance.Id)
	}
	res, err := d.instanceApp.TestConn(rc.MetaCtx, instance, form.AuthCerts[0], form.TlsMaterial)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// SaveInstance 保存数据库实例信息
// @router /api/instances [post]
func (d *Instance) SaveInstance(rc *req.Ctx) {
	form, instance := rc.BindJsonAndCopyTo[form.InstanceForm, entity.DbInstance]()

	// 操作日志只记脱敏副本：表单里含口令密文与 TLS 私钥，原样落日志等于把凭据抄一份到长期表
	rc.ReqParam = form.AuditReplica()
	id, err := d.instanceApp.SaveDbInstance(rc.MetaCtx, &dto.SaveDbInstance{
		DbInstance:   instance,
		AuthCerts:    form.AuthCerts,
		TagCodePaths: form.TagCodePaths,
		TLSMaterial:  form.TlsMaterial,
	})
	biz.ErrIsNil(err)
	rc.ResData = id
}

// GetInstance 获取数据库实例密码，由于数据库是加密存储，故提供该接口展示原文密码
// @router /api/instances/:instance [GET]
func (d *Instance) GetInstance(rc *req.Ctx) {
	dbEntity := assertInstanceResourceAccess(rc, d.instanceApp, getInstanceId(rc))
	rc.ResData = dbEntity
}

// DeleteInstance 删除数据库实例信息
// @router /api/instances/:instance [DELETE]
func (d *Instance) DeleteInstance(rc *req.Ctx) {
	idsStr := rc.PathParam("instanceId")
	rc.ReqParam = idsStr
	ids := strings.Split(idsStr, ",")

	for _, v := range ids {
		id := cast.ToUint64(v)
		assertInstanceResourceAccess(rc, d.instanceApp, id)
		biz.ErrIsNilAppendErr(d.instanceApp.Delete(rc.MetaCtx, id), "delete db instance failed: %s")
	}
}

// 获取数据库实例的所有数据库名
func (d *Instance) GetDatabaseNames(rc *req.Ctx) {
	form, instance := rc.BindJsonAndCopyTo[form.InstanceDbNamesForm, entity.DbInstance]()
	res, err := d.instanceApp.GetDatabases(rc.MetaCtx, instance, form.AuthCert)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (d *Instance) GetDatabaseNamesByAc(rc *req.Ctx) {
	res, err := d.instanceApp.GetDatabasesByAc(rc.MetaCtx, rc.PathParam("ac"))
	biz.ErrIsNil(err)
	rc.ResData = res
}

// 获取数据库实例server信息
func (d *Instance) GetDbServer(rc *req.Ctx) {
	instanceId := getInstanceId(rc)
	conn, err := d.dbApp.GetDbConnByInstanceId(rc.MetaCtx, instanceId)
	biz.ErrIsNil(err)
	res, err := conn.Metadata().GetDbServer()
	biz.ErrIsNil(err)
	rc.ResData = res
}

func getInstanceId(rc *req.Ctx) uint64 {
	instanceId := cast.ToUint64(rc.PathParam("instanceId"))
	biz.IsTrue(instanceId > 0, "instanceId error")
	return instanceId
}
