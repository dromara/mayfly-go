package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"mayfly-go/internal/resource/application"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
	"strconv"
	"strings"
)

// Resource 统一资源管理 API
type Resource struct {
	resourceApp application.Resource `inject:"T"`
}

func (r *Resource) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("/types", r.ListTypes),
		req.NewGet("/counts", r.Counts),
		req.NewGet("", r.List),
		req.NewGet("/:code", r.Detail),
		req.NewPost("", r.Create),
		req.NewPut("/:code", r.Update),
		req.NewDelete("/:code", r.Delete),
		req.NewPut("/:code/status/:status", r.ChangeStatus),
		req.NewPost("/test-conn", r.TestConn),
		req.NewGet("/:code/changes", r.Changes),
	}
	return req.NewConfs("resources", reqs[:]...)
}

// requirePermission 请求级动态权限校验：不修改路由级共享 Conf（见 pkg/req 请求级权限）。
// 权限码缺失时以 *errorx.BizError(501) 抛出，保持与既有权限错误一致的业务码。
func requirePermission(rc *req.Ctx, code string) {
	rc.WithRequiredPermission(req.NewPermission(code))
	if err := req.PermissionHandler(rc); err != nil {
		panic(err)
	}
}

// permissionByCode 按库中已存行的类型取权限码（修改/删除/启停/已有资源 test-conn）。
// 仅读取资源类型做功能权限判定，不装配详情关系；对象级可达由应用层统一鉴权覆盖。
func (r *Resource) permissionByCode(rc *req.Ctx, code string, pick func(application.Perm) string) {
	ctx := rc.MetaCtx
	typ, err := r.resourceApp.GetTypeByCode(ctx, code)
	failAttr(rc, err)
	def, err := application.GetTypeDef(typ)
	failAttr(rc, err)
	if p := pick(def.Perm); p != "" {
		requirePermission(rc, p)
	}
}

// queryInt 解析可选整型查询参数：缺省或非法值按 0 处理（由应用层套用默认分页）
func queryInt(rc *req.Ctx, key string) int {
	raw := strings.TrimSpace(rc.Query(key))
	if raw == "" {
		return 0
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return v
}

// CodeSchemaOutdated 资源定义已变更（保存/测试请求携带的 schemaVersion 过期）的业务响应码。
// 前端按响应码刷新表单/列表，不做文案匹配（改文案或切换语言都不会失效）。
const CodeSchemaOutdated int16 = 4004

// toBizError 决定 API 接缝抛出的业务错误：
//   - schema 过期 → 专用冲突码（前端按码刷新表单/列表，不做文案匹配）；
//   - 已是业务错误（携带 code 与已渲染文案，如统一授权门面的拒绝）→ 原样保留：
//     重新包一层会把 code 抹成 400，前端按 code 分流（权限/登录态/冲突）就会失真；
//   - 其余按请求语言渲染后包成业务错误。
func toBizError(ctx context.Context, err error) *errorx.BizError {
	if errors.Is(err, application.ErrSchemaOutdated) {
		return errorx.NewBizCode(CodeSchemaOutdated, application.LocalizeAttrErr(ctx, err).Error())
	}
	var bizErr *errorx.BizError
	if errors.As(err, &bizErr) {
		return bizErr
	}
	return errorx.NewBiz(application.LocalizeAttrErr(ctx, err).Error())
}

// failAttr 把应用层错误按请求语言渲染后抛为业务异常。
//
// 不能走 biz.ErrIsNil：它会把任何错误重包成 code=400，schema 过期的分流码会丢失，
// 前端就只能靠文案猜冲突、在中文界面下静默失效。
func failAttr(rc *req.Ctx, err error) {
	if err == nil {
		return
	}
	panic(toBizError(rc.MetaCtx, err))
}

func (r *Resource) ListTypes(rc *req.Ctx) {
	types, err := r.resourceApp.ListTypes(rc.MetaCtx)
	failAttr(rc, err)
	rc.ResData = types
}

func (r *Resource) Counts(rc *req.Ctx) {
	var types []int8
	if raw := strings.TrimSpace(rc.Query("types")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			v, err := strconv.Atoi(part)
			// 类型码必须落在 int8 且是受管类型：越界值会被截成另一个类型（258 → 2）而查错面，
			// 未知类型则永远返回 0，两者都不报错会让前端把「没有资源」误读为权限问题
			if err != nil || v < 0 || v > math.MaxInt8 || !application.IsManagedType(int8(v)) {
				failAttr(rc, application.NewAttrErr(application.ErrInvalidAttr, imsg.ErrResTypeNotRegistered,
					fmt.Sprintf("invalid resource type %q", part)))
			}
			types = append(types, int8(v))
		}
	}
	account := rc.GetLoginAccount()
	counts, err := r.resourceApp.Counts(rc.MetaCtx, account.Id, types, strings.TrimSpace(rc.Query("tagPath")))
	failAttr(rc, err)
	rc.ResData = counts
}

func (r *Resource) List(rc *req.Ctx) {
	q := rc.BindQuery[dto.QueryReq]()
	account := rc.GetLoginAccount()
	res, err := r.resourceApp.PageList(rc.MetaCtx, account.Id, q)
	failAttr(rc, err)
	rc.ResData = res
}

func (r *Resource) Detail(rc *req.Ctx) {
	// 查看不设功能权限码：GetByCode 内部已按标签可达校验
	vo, err := r.resourceApp.GetByCode(rc.MetaCtx, rc.PathParam("code"))
	failAttr(rc, err)
	rc.ResData = vo
}

func (r *Resource) Create(rc *req.Ctx) {
	reqBody := rc.BindJson[dto.SaveReq]()
	if reqBody.Code != "" {
		failAttr(rc, application.NewAttrErr(application.ErrInvalidAttr, imsg.ErrResCodeNotEmptyOnCreate,
			"resource code must be empty on create"))
	}
	def, err := application.GetTypeDef(reqBody.Type)
	failAttr(rc, err)
	requirePermission(rc, def.Perm.Save)
	vo, err := r.resourceApp.Save(rc.MetaCtx, reqBody)
	failAttr(rc, err)
	rc.ResData = vo
}

func (r *Resource) Update(rc *req.Ctx) {
	reqBody := rc.BindJson[dto.SaveReq]()
	code := strings.ToLower(strings.TrimSpace(rc.PathParam("code")))
	if reqCode := strings.ToLower(strings.TrimSpace(reqBody.Code)); reqCode != "" && reqCode != code {
		failAttr(rc, application.NewAttrErr(application.ErrInvalidAttr, imsg.ErrResCodeImmutable,
			fmt.Sprintf("resource code cannot be changed: %q -> %q", reqBody.Code, code)))
	}
	reqBody.Code = code
	r.permissionByCode(rc, code, func(p application.Perm) string { return p.Save })
	vo, err := r.resourceApp.Save(rc.MetaCtx, reqBody)
	failAttr(rc, err)
	rc.ResData = vo
}

func (r *Resource) Delete(rc *req.Ctx) {
	code := rc.PathParam("code")
	r.permissionByCode(rc, code, func(p application.Perm) string { return p.Delete })
	failAttr(rc, r.resourceApp.Delete(rc.MetaCtx, code))
}

func (r *Resource) ChangeStatus(rc *req.Ctx) {
	code := rc.PathParam("code")
	// 按 int8 位宽解析：先 Atoi 再强转 int8 会把 257 截成 1（非法状态变成「启用」）
	status, err := strconv.ParseInt(rc.PathParam("status"), 10, 8)
	if err != nil {
		failAttr(rc, application.NewAttrErr(application.ErrInvalidAttr, imsg.ErrStatusInvalid,
			fmt.Sprintf("invalid status: %v", err)))
	}
	r.permissionByCode(rc, code, func(p application.Perm) string { return p.Save })
	failAttr(rc, r.resourceApp.ChangeStatus(rc.MetaCtx, code, int8(status)))
}

func (r *Resource) TestConn(rc *req.Ctx) {
	reqBody := rc.BindJson[dto.TestConnReq]()
	if reqBody.Code != "" {
		// 已有资源：权限按库里该行的 type 取 Save，标签可达由上层统一鉴权覆盖
		r.permissionByCode(rc, reqBody.Code, func(p application.Perm) string { return p.Save })
	} else {
		def, err := application.GetTypeDef(reqBody.Type)
		failAttr(rc, err)
		requirePermission(rc, def.Perm.Save)
	}
	res, err := r.resourceApp.TestConn(rc.MetaCtx, reqBody)
	// 表单作为覆盖层做 dry-run 时同样会走字段校验，错误也要本地化
	failAttr(rc, err)
	rc.ResData = res
}

func (r *Resource) Changes(rc *req.Ctx) {
	code := rc.PathParam("code")
	pageNum := queryInt(rc, "pageNum")
	pageSize := queryInt(rc, "pageSize")
	res, err := r.resourceApp.Changes(rc.MetaCtx, code, pageNum, pageSize)
	failAttr(rc, err)
	rc.ResData = res
}
