package api

import (
	"cmp"
	"mayfly-go/internal/milvus/api/form"
	"mayfly-go/internal/milvus/application"
	"mayfly-go/internal/milvus/mvm"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

// Collection Collection 相关 API
type Collection struct {
	milvusApp application.Milvus `inject:"T"`
}

// ReqConfs 注册路由
func (c *Collection) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 数据库操作
		req.NewGet(":code/databases", c.ListDatabases),
		req.NewPost(":code/databases", c.CreateDatabase).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/databases/:database", c.DropDatabase).RequiredPermissionCode(PermDataDel),
		req.NewGet(":code/databases/:database/describe", c.DescribeDatabase),
		req.NewPost(":code/databases/:database/properties", c.Properties).RequiredPermissionCode(PermDataSave),

		// Collection 管理
		req.NewGet(":code/collections", c.ListCollections),
		req.NewPost(":code/collections", c.CreateCollection).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/collections/:collection/alter", c.AlterCollection).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/collections/:collection", c.DropCollection).RequiredPermissionCode(PermDataDel),
		req.NewGet(":code/collections/:collection/describe", c.DescribeCollection),
		req.NewGet(":code/collections/:collection/statistics", c.GetCollectionStatistics),
		req.NewPost(":code/collections/:collection/load", c.LoadCollection).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/collections/:collection/release", c.ReleaseCollection).RequiredPermissionCode(PermDataSave),
		req.NewGet(":code/collections/:collection/has", c.HasCollection),
		req.NewGet(":code/collections/:collection/load-state", c.GetLoadState),

		// 别名管理
		req.NewGet(":code/collections/:collection/aliases", c.ListAliases),
		req.NewPost(":code/collections/:collection/aliases", c.CreateAlias).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/aliases/:alias", c.DropAlias).RequiredPermissionCode(PermDataDel),

		// 字段管理
		req.NewPost(":code/collections/:collection/fields", c.AddCollectionField).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/collections/:collection/fields/:field", c.DropCollectionField).RequiredPermissionCode(PermDataDel),
		req.NewPost(":code/collections/:collection/fields/:field/alter", c.AlterCollectionFieldProperty).RequiredPermissionCode(PermDataSave),

		// 分区管理
		req.NewGet(":code/collections/:collection/partitions", c.ListPartitions),
		req.NewPost(":code/collections/:collection/partitions", c.CreatePartition).RequiredPermissionCode(PermDataSave),
		req.NewGet(":code/collections/:collection/partitions/load", c.LoadPartitions).RequiredPermissionCode(PermDataSave),
		req.NewGet(":code/collections/:collection/partitions/release", c.ReleasePartitions).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/collections/:collection/partitions/:partition", c.DropPartition).RequiredPermissionCode(PermDataDel),
		req.NewGet(":code/collections/:collection/partitions/:partition/has", c.HasPartition),

		// 索引管理
		req.NewGet(":code/collections/:collection/:index/describe", c.DescribeIndex),

		// 数据操作（query/search 为只读查询，按 perm.go 口径读不设功能码，仅受实例可达约束）
		req.NewPost(":code/collections/:collection/insert", c.Insert).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/collections/:collection/delete", c.Delete).RequiredPermissionCode(PermDataDel),
		req.NewPost(":code/collections/:collection/query", c.Query),
		req.NewPost(":code/collections/:collection/search", c.Search),
		req.NewPost(":code/collections/:collection/generate-mock-data", c.GenerateMockData).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/collections/:collection/insert-sample-data", c.InsertSampleData).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/collections/:collection/import-file", c.ImportFile).RequiredPermissionCode(PermDataSave),

		// 用户权限
		req.NewGet(":code/users", c.ListUsers),
		req.NewPost(":code/users", c.CreateUser).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/users/:username", c.DeleteUser).RequiredPermissionCode(PermDataDel),
		req.NewPost(":code/users/:username/password", c.UpdatePassword).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/users/:username/grantRole", c.GrantRoleToUser).RequiredPermissionCode(PermDataSave),
		req.NewPost(":code/users/:username/revokeRole", c.RevokeRoleFromUser).RequiredPermissionCode(PermDataDel),

		// 角色管理（revokeRole 为回收已授权限，按 perm.go 口径归入删除档）
		req.NewGet(":code/roles", c.ListRoles),
		req.NewPost(":code/roles", c.UpdateRole).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/roles/:role", c.DropRole).RequiredPermissionCode(PermDataDel),
		req.NewGet(":code/roles/:role", c.SelectRole),

		req.NewGet(":code/privilege-group", c.PrivilegeGroup),
		req.NewPost(":code/privilege-group", c.SavePrivilegeGroup).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/privilege-group/:name", c.DropPrivilegeGroup).RequiredPermissionCode(PermDataDel),

		// 资源组
		req.NewGet(":code/resource-groups", c.ListResourceGroups),
		req.NewPost(":code/resource-groups", c.CreateResourceGroup).RequiredPermissionCode(PermDataSave),
		req.NewDelete(":code/resource-groups/:name", c.DropResourceGroup).RequiredPermissionCode(PermDataDel),
		req.NewGet(":code/resource-groups/:name/describe", c.DescribeResourceGroup),

		// 系统信息
		req.NewGet(":code/version", c.GetVersion),
		req.NewGet(":code/health", c.CheckHealth),
	}

	return req.NewConfs("milvus", reqs[:]...)
}

func (c *Collection) getClient(rc *req.Ctx) *mvm.MilvusConn {
	client, err := c.milvusApp.GetMilvusConn(rc)
	biz.ErrIsNil(err)
	return client
}

// ============ 数据库操作 ============

func (c *Collection) ListCollections(rc *req.Ctx) {
	client := c.getClient(rc)
	collections, err := client.ListCollections()
	biz.ErrIsNil(err)
	rc.ResData = collections
}

func (c *Collection) CreateCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	param := rc.BindJson[form.CreateCollectionForm]()
	err := client.CreateCollection(param.ToSchema(), cmp.Or(param.ShardsNum, 1))
	biz.ErrIsNil(err)
}

func (c *Collection) AlterCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	param := rc.BindJson[form.AlterCollectionForm]()
	err := client.AlterCollection(collection, param)
	biz.ErrIsNil(err)
}

func (c *Collection) DropCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	err := client.DropCollection(collection)
	biz.ErrIsNil(err)
}

func (c *Collection) DescribeCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	coll, err := client.DescribeCollection(collection)
	biz.ErrIsNil(err)
	rc.ResData = coll
}

func (c *Collection) GetCollectionStatistics(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	stats, err := client.GetCollectionStatistics(collection)
	biz.ErrIsNil(err)
	rc.ResData = stats
}

func (c *Collection) LoadCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	err := client.LoadCollection(collection)
	biz.ErrIsNil(err)
}

func (c *Collection) ReleaseCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	err := client.ReleaseCollection(collection)
	biz.ErrIsNil(err)
}

func (c *Collection) HasCollection(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")
	exists, err := client.HasCollection(collection)
	biz.ErrIsNil(err)
	rc.ResData = exists
}

func (c *Collection) GetLoadState(rc *req.Ctx) {
	client := c.getClient(rc)
	collection := rc.PathParam("collection")

	// 通过 describe collection 获取加载状态
	coll, err := client.DescribeCollection(collection)
	biz.ErrIsNil(err)

	rc.ResData = map[string]interface{}{
		"loaded": coll.Loaded,
	}
}
