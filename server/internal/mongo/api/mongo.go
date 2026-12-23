package api

import (
	"mayfly-go/internal/mongo/api/form"
	"mayfly-go/internal/mongo/application"
	"mayfly-go/internal/mongo/application/mongodoc"
	"mayfly-go/internal/mongo/imsg"
	"mayfly-go/internal/mongo/mgm"
	"mayfly-go/internal/pkg/event"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

// PermDataExport 导出权限码。只在 API 层使用（不属于命令分级），因此不放进 mongodoc，
// 避免让人误以为 run-command 也能按这个码放行。
const PermDataExport = "mongo:data:export"

// Mongo 模块的 HTTP 入口。
//
// 本文件只做四件事：绑定参数、调用应用层、把错误断言成国际化业务错误、返回结果；
// 驱动调用与文档编解码一律在 application 层（见 application/mongo_data.go）。
// 方法按职责分散在同包的 mongo.go（实例与拓扑）、mongo_meta.go（集合元信息与索引）、
// mongo_data.go（文档读写）、mongo_ops.go（聚合/批量/导出）、mongo_cmd.go（命令）。
type Mongo struct {
	mongoApp  application.Mongo     `inject:"T"`
	mongoData application.MongoData `inject:"T"`
}

func (m *Mongo) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// ---- 拓扑浏览 ----
		req.NewGet(":code/databases", m.Databases),
		req.NewGet(":code/databases/:db/collections", m.Collections),
		req.NewGet(":code/databases/:db/collections/:coll/meta", m.CollectionMeta),
		req.NewPost(":code/databases/:db/collections/:coll/indexes", m.CreateIndexes).RequiredPermissionCode(mongodoc.PermDDLSave).Log(req.NewLogSaveI(imsg.LogMongoCreateIndex)),
		req.NewDelete(":code/databases/:db/collections/:coll/indexes/:index", m.DropIndex).RequiredPermissionCode(mongodoc.PermDDLDel).Log(req.NewLogSaveI(imsg.LogMongoDropIndex)),
		req.NewPost(":code/databases/:db/collections", m.CreateCollection).RequiredPermissionCode(mongodoc.PermDDLSave).Log(req.NewLogSaveI(imsg.LogMongoCreateCollection)),
		req.NewDelete(":code/databases/:db/collections/:coll", m.DropCollection).RequiredPermissionCode(mongodoc.PermDDLDel).Log(req.NewLogSaveI(imsg.LogMongoDropCollection)),
		req.NewDelete(":code/databases/:db", m.DropDatabase).RequiredPermissionCode(mongodoc.PermDDLDel).Log(req.NewLogSaveI(imsg.LogMongoDropDatabase)),

		// ---- 文档数据面 ----
		req.NewPost(":code/query", m.QueryDocs),
		req.NewPost(":code/aggregate", m.Aggregate).Log(req.NewLogSaveI(imsg.LogMongoAggregate)),
		req.NewPost(":code/docs", m.InsertDocs).RequiredPermissionCode(mongodoc.PermDataSave).Log(req.NewLogSaveI(imsg.LogInsertDocs)),
		req.NewPut(":code/doc", m.UpdateDoc).RequiredPermissionCode(mongodoc.PermDataSave).Log(req.NewLogSaveI(imsg.LogUpdateDocs)),
		req.NewPost(":code/docs/delete", m.DeleteDocs).RequiredPermissionCode(mongodoc.PermDataDel).Log(req.NewLogSaveI(imsg.LogDelDocs)),
		// 批量改与按主键删同样是删数据，用同一个权限码；两者都必须先确认命中数
		req.NewPost(":code/docs/update", m.UpdateByFilter).RequiredPermissionCode(mongodoc.PermDataSave).Log(req.NewLogSaveI(imsg.LogMongoBatchUpdate)),
		req.NewPost(":code/docs/delete-by-filter", m.DeleteByFilter).RequiredPermissionCode(mongodoc.PermDataDel).Log(req.NewLogSaveI(imsg.LogMongoBatchDelete)),
		// 导出是把数据带走的路径，单独权限码且默认不授予公共角色（脱敏能力接入前只能由管理员使用）
		req.NewPost(":code/export", m.ExportDocs).RequiredPermissionCode(PermDataExport).Log(req.NewLogSaveI(imsg.LogMongoExport)),

		// ---- 命令控制台 ----
		req.NewGet(":code/commands", m.Commands),
		// run-command 的权限取决于命令语义（读/写/删/结构/管理），由 handler 按 Classify 结果动态校验，
		// 因此这里不声明静态权限码
		req.NewPost(":code/run-command", m.RunCommand).Log(req.NewLogSaveI(imsg.LogMongoRunCmd)),
	}

	return req.NewConfs("/mongos", reqs[:]...)
}

// ============ 拓扑浏览 ============

func (m *Mongo) Databases(rc *req.Ctx) {
	conn := m.getConn(rc)

	databases, err := m.mongoData.ListDatabases(rc.MetaCtx, conn)
	biz.ErrIsNil(mongoError(rc.MetaCtx, err))
	rc.ResData = databases
}

func (m *Mongo) Collections(rc *req.Ctx) {
	conn := m.getConn(rc)
	database := databaseParam(rc)

	collections, err := m.mongoData.ListCollections(rc.MetaCtx, conn, database)
	biz.ErrIsNil(mongoError(rc.MetaCtx, err))
	rc.ResData = collections
}

func (m *Mongo) CreateCollection(rc *req.Ctx) {
	collForm := rc.BindJson[form.CreateCollectionForm]()
	conn := m.getConn(rc)
	database := databaseParam(rc)

	rc.ReqParam = collx.Kvs("mongo", conn.Info.Name, "database", database, "collection", collForm.Collection)
	m.publishResourceOp(rc, conn)

	biz.ErrIsNil(mongoError(rc.MetaCtx, m.mongoData.CreateCollection(rc.MetaCtx, conn, database, collForm.Collection)))
}

// DropCollection 删除集合。
//
// 集合名与库名都不可逆地销毁数据与索引结构，因此要求把目标名原样再输一遍：
// 仅靠一次「确定删除?」气泡确认不足以拦住点错行的操作。
func (m *Mongo) DropCollection(rc *req.Ctx) {
	conn := m.getConn(rc)
	database, collection := databaseParam(rc), collectionParam(rc)
	m.requireConfirmName(rc, collection)

	rc.ReqParam = collx.Kvs("mongo", conn.Info.Name, "database", database, "collection", collection)
	m.publishResourceOp(rc, conn)

	biz.ErrIsNil(mongoError(rc.MetaCtx, m.mongoData.DropCollection(rc.MetaCtx, conn, database, collection)))
}

func (m *Mongo) DropDatabase(rc *req.Ctx) {
	conn := m.getConn(rc)
	database := databaseParam(rc)
	m.requireConfirmName(rc, database)

	rc.ReqParam = collx.Kvs("mongo", conn.Info.Name, "database", database)
	m.publishResourceOp(rc, conn)

	biz.ErrIsNil(mongoError(rc.MetaCtx, m.mongoData.DropDatabase(rc.MetaCtx, conn, database)))
}

// ============ 公共辅助 ============

// getConn 取实例 code 并拿到已通过数据权限校验的连接。
//
// 权限校验在 application.GetMongoConn 内统一完成，所有数据面入口都会经过它，
// 因此新增接口不会因漏写鉴权而绕过资源可见性限制。
func (m *Mongo) getConn(rc *req.Ctx) *mgm.MongoConn {
	code := rc.PathParam("code")
	biz.IsTrueI(rc.MetaCtx, code != "", imsg.ErrMongoInvalidCode)

	conn, err := m.mongoApp.GetMongoConn(rc.MetaCtx, code)
	biz.ErrIsNil(err)
	return conn
}

func databaseParam(rc *req.Ctx) string {
	database := rc.PathParam("db")
	biz.IsTrueI(rc.MetaCtx, database != "", imsg.ErrMongoDatabaseEmpty)
	return database
}

func collectionParam(rc *req.Ctx) string {
	collection := rc.PathParam("coll")
	biz.IsTrueI(rc.MetaCtx, collection != "", imsg.ErrMongoCollectionEmpty)
	return collection
}

// requireConfirmName 校验破坏性操作的确认名称与目标名一致。
func (m *Mongo) requireConfirmName(rc *req.Ctx, expect string) {
	biz.IsTrueI(rc.MetaCtx, rc.Query("confirmName") == expect, imsg.ErrMongoConfirmMismatch, "expect", expect)
}

// publishResourceOp 通知资源正在被操作，供资源树的在线状态与角标刷新。
//
// 只在写操作与结构变更时发：读操作高频且不代表资源被改动。
func (m *Mongo) publishResourceOp(rc *req.Ctx, conn *mgm.MongoConn) {
	if len(conn.Info.CodePath) == 0 {
		return
	}
	event.PublishResourceOp(rc.MetaCtx, conn.Info.CodePath)
}
