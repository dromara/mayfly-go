package api

import (
	"mayfly-go/internal/db/application"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

// Instance 实例辅助接口：实例的增删改查与连接测试已收口到统一资源模型（/api/resources），
// 本控制器只保留依赖已存库配置与凭证的库名枚举、版本信息查询。
type Instance struct {
	instanceApp application.Instance `inject:"T"`
	dbApp       application.Db       `inject:"T"`
}

func (d *Instance) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 根据授权凭证名获取其所有库名：资源树展开「数据库列表」节点的必经读接口，
		// 前端该入口没有 v-auth 门控（人人可浏览），挂管理档会让只读账号一点开实例就 501→整页 401；
		// 能看哪些库由标签路径把关（GetDatabasesByAc 走浏览型鉴权：授权落在该实例子树内即可）
		req.NewGet("/databases/:ac", d.GetDatabaseNamesByAc).RequiredPermissionCode("db:base"),

		// 实例版本信息：悬浮实例行的详情气泡，同属浏览链路，不得挂管理档
		// （GetDbConnByInstanceCode → GetDbConn 已按库标签路径把关资源可达）
		req.NewGet(":instanceCode/server-info", d.GetDbServer).RequiredPermissionCode("db:base"),
	}

	return req.NewConfs("/instances", reqs[:]...)
}

// GetDatabaseNamesByAc 按授权凭证名列出库名：凭证已唯一确定实例，调用方不传连接参数
func (d *Instance) GetDatabaseNamesByAc(rc *req.Ctx) {
	res, err := d.instanceApp.GetDatabasesByAc(rc.MetaCtx, rc.PathParam("ac"))
	biz.ErrIsNil(err)
	rc.ResData = res
}

// GetDbServer 获取数据库实例server信息
func (d *Instance) GetDbServer(rc *req.Ctx) {
	instanceCode := getInstanceCode(rc)
	conn, err := d.dbApp.GetDbConnByInstanceCode(rc.MetaCtx, instanceCode)
	biz.ErrIsNil(err)
	res, err := conn.Metadata().GetDbServer()
	biz.ErrIsNil(err)
	rc.ResData = res
}

func getInstanceCode(rc *req.Ctx) string {
	instanceCode := rc.PathParam("instanceCode")
	biz.NotEmpty(instanceCode, "instanceCode error")
	return instanceCode
}
