package api

import (
	"mayfly-go/internal/tag/api/form"
	"mayfly-go/internal/tag/application"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"strings"

	"github.com/spf13/cast"
)

type ResourceAuthCert struct {
	resourceAuthCertApp application.ResourceAuthCert `inject:"T"`
}

func (r *ResourceAuthCert) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", r.ListByQuery),

		req.NewGet("/detail", r.GetCompleteAuthCert).Log(req.NewLogSaveI(imsg.LogAcShowPwd)).RequiredPermissionCode("authcert:showciphertext"),

		req.NewPost("", r.SaveAuthCert).Log(req.NewLogSaveI(imsg.LogAcSave)).RequiredPermissionCode("authcert:save"),

		req.NewDelete(":id", r.Delete).Log(req.NewLogSaveI(imsg.LogAcDelete)).RequiredPermissionCode("authcert:del"),
	}

	return req.NewConfs("/auth-certs", reqs[:]...)
}

func (r *ResourceAuthCert) ListByQuery(rc *req.Ctx) {
	cond := new(entity.ResourceAuthCert)
	cond.ResourceCode = rc.Query("resourceCode")
	cond.ResourceType = int8(rc.QueryInt("resourceType"))
	cond.Type = entity.AuthCertType(rc.QueryInt("type"))
	cond.CiphertextType = entity.AuthCertCiphertextType(rc.QueryInt("ciphertextType"))
	cond.Code = rc.Query("code")

	res, err := r.resourceAuthCertApp.ListVisibleByQuery(rc.MetaCtx, cond, rc.GetPageParam())
	biz.ErrIsNil(err)
	for _, rac := range res.List {
		rac.CiphertextClear()
	}
	rc.ResData = res
}

func (r *ResourceAuthCert) GetCompleteAuthCert(rc *req.Ctx) {
	acCode := strings.TrimSpace(rc.Query("code"))
	if acCode == "" {
		panic(errorx.NewBizI(rc.MetaCtx, imsg.ErrAuthCertCodeEmpty))
	}
	rc.ReqParam = acCode

	res, err := r.resourceAuthCertApp.GetCompleteAuthCert(rc.MetaCtx, acCode)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (c *ResourceAuthCert) SaveAuthCert(rc *req.Ctx) {
	acForm, ac := rc.BindJsonAndCopyTo[form.AuthCertForm, entity.ResourceAuthCert]()

	// 脱敏记录日志：密文与扩展字段（私钥口令、哨兵节点口令等）都要抹除；
	// 构造独立副本再脱敏，不改动待保存实体持有的 map
	logParam := *acForm
	logParam.Ciphertext = "***"
	if len(acForm.Extra) > 0 {
		extra := make(model.Map[string, any], len(acForm.Extra))
		for k := range acForm.Extra {
			extra[k] = "***"
		}
		logParam.Extra = extra
	}
	rc.ReqParam = logParam

	biz.ErrIsNil(c.resourceAuthCertApp.SaveAuthCert(rc.MetaCtx, ac))
}

func (c *ResourceAuthCert) Delete(rc *req.Ctx) {
	id := cast.ToUint64(rc.PathParam("id"))
	rc.ReqParam = id
	biz.ErrIsNil(c.resourceAuthCertApp.DeleteAuthCert(rc.MetaCtx, id))
}
