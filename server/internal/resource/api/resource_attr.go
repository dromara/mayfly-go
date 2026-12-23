package api

import (
	"fmt"
	"math"
	"mayfly-go/internal/resource/application"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/req"
	"strconv"
	"strings"
)

// ResourceAttr 自定义属性定义管理 API
type ResourceAttr struct {
	attrApp application.ResourceAttrDefService `inject:"T"`
}

func (a *ResourceAttr) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", a.List),
		req.NewGet("/state", a.States),
		// 数据类型能力声明（录入界面的判据真源，含 attrKey 格式）
		req.NewGet("/datatypes", a.DataTypes),
		req.NewPost("", a.Save),
		req.NewDelete("/:id", a.Delete),
	}
	return req.NewConfs("resource-attrs", reqs[:]...)
}

func (a *ResourceAttr) List(rc *req.Ctx) {
	requirePermission(rc, "resource:attr:base")
	var typ int8
	if raw := strings.TrimSpace(rc.Query("type")); raw != "" {
		// 不能先 Atoi 再强转 int8：258 会被截成 2，静默返回另一类型的属性定义
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 || v > math.MaxInt8 || (v != 0 && !application.IsManagedType(int8(v))) {
			failAttr(rc, application.NewAttrErr(application.ErrInvalidAttr, imsg.ErrResTypeNotRegistered,
				fmt.Sprintf("invalid resource type %q", raw)))
		}
		typ = int8(v)
	}
	defs, err := a.attrApp.List(rc.MetaCtx, typ)
	failAttr(rc, err)
	rc.ResData = defs
}

// States 各已注册资源类型的属性维护状态（rebuilding/failed 期间前端禁止并发修改）
func (a *ResourceAttr) States(rc *req.Ctx) {
	requirePermission(rc, "resource:attr:base")
	types := application.RegisteredTypes()
	states := make([]*entity.ResourceTypeState, 0, len(types))
	for _, typ := range types {
		st, err := a.attrApp.GetState(rc.MetaCtx, typ)
		failAttr(rc, err)
		states = append(states, st)
	}
	rc.ResData = states
}

// DataTypes 下发「数据类型 × 能力位」声明表：前端录入界面据此渲染下拉与开关可用性，
// 新增数据类型只改后端声明表，界面与校验都不用动
func (a *ResourceAttr) DataTypes(rc *req.Ctx) {
	requirePermission(rc, "resource:attr:base")
	rc.ResData = dto.AttrDefSpec{
		DataTypes:   a.attrApp.DataTypeCaps(),
		KeyPattern:  entity.AttrKeyPattern,
		ReservedKey: entity.ExtraCustomKey,
	}
}

func (a *ResourceAttr) Save(rc *req.Ctx) {
	requirePermission(rc, "resource:attr:save")
	reqBody := rc.BindJson[dto.AttrDefSaveReq]()
	def, err := a.attrApp.Save(rc.MetaCtx, reqBody)
	failAttr(rc, err)
	rc.ResData = def
}

func (a *ResourceAttr) Delete(rc *req.Ctx) {
	requirePermission(rc, "resource:attr:del")
	id, err := strconv.ParseUint(rc.PathParam("id"), 10, 64)
	failAttr(rc, err)
	failAttr(rc, a.attrApp.Delete(rc.MetaCtx, id))
}
