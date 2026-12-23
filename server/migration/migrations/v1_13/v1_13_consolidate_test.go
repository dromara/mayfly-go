package v1_13

import (
	"testing"

	"mayfly-go/migration/migrations/migtest"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupConsolidateDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := migtest.OpenSqlite(t)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (id INTEGER PRIMARY KEY AUTOINCREMENT, pid INTEGER, ui_path TEXT, type INTEGER, status INTEGER, name TEXT, code TEXT, weight INTEGER, meta TEXT, creator_id INTEGER, creator TEXT, modifier_id INTEGER, modifier TEXT, create_time DATETIME, update_time DATETIME, is_deleted INTEGER, delete_time DATETIME)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (role_id INTEGER NOT NULL, resource_id INTEGER NOT NULL, creator_id INTEGER, creator TEXT, create_time DATETIME, is_deleted INTEGER, delete_time DATETIME)`).Error)
	return db
}

func TestConsolidateResourcePermissions(t *testing.T) {
	db := setupConsolidateDB(t)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, name, is_deleted) VALUES
		(1, 0, 'mBase/', 'machine:base', 'menu.machine', 0),
		(2, 0, 'old/', 'machine:task', 'menu.machineTask', 0),
		(3, 2, 'old/x/', 'machine:task:run', 'menu.machineTaskRun', 0),
		(19, 0, '', 'machine:task:del', 'menu.machineTaskDel', 0),
		(4, 0, 'old/', 'machine:probe', 'menu.machineProbe', 0),
		(5, 4, 'old/y/', 'machine:probe:save', 'menu.machineProbeSave', 0),
		(6, 0, 'old/', 'machine:update', 'menu.machineUpdate', 0),
		(7, 0, 'MR1/', '/my-resource', 'menu.myResource', 0),
		(8, 7, 'MR1/MO/', 'mongo', 'Mongo', 0),
		(9, 99, 'old/mongo/', 'mongo:base', 'Mongo', 0),
		(10, 0, 'dbBase/', 'db:base', 'menu.db', 0),
		(11, 0, 'old/db/save/', 'db:save', 'menu.dbSave', 0),
		(12, 0, 'rBase/', 'redis:base', 'Redis', 0),
		(13, 0, '', 'redis:data', 'menu.redisDataOpBase', 0),
		(14, 0, '', 'machine', '机器', 0),
		(15, 0, '', 'mongo:manage:base', 'Mongo', 0),
		(16, 0, '', 'mq:kafka:base', 'mq:kafka', 0),
		(17, 0, '', 'milvus:base', '自定义名', 0),
		(18, 0, '', 'es:base', 'Es', 1)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, is_deleted) VALUES
		(5, 9, 1, 'admin', 0),
		(1, 9, 1, 'admin', 0),
		(6, 14, 1, 'admin', 0)`).Error)

	require.NoError(t, migrateConsolidateResourcePermissions(db))

	type nodeRow struct {
		Pid    int64  `gorm:"column:pid"`
		UiPath string `gorm:"column:ui_path"`
		Code   string `gorm:"column:code"`
		Name   string `gorm:"column:name"`
	}
	getNode := func(id int64) nodeRow {
		var row nodeRow
		require.NoError(t, db.Table("t_sys_resource").Where("id = ?", id).First(&row).Error)
		return row
	}

	// 1. 重挂：父级与子级都落到 my-resource 类型节点下，ui_path 基于新父路径重建
	require.Equal(t, nodeRow{Pid: 1, UiPath: "mBase/machine:task/", Code: "machine:task", Name: "menu.machineTask"}, getNode(2))
	require.Equal(t, int64(2), getNode(3).Pid)
	require.Equal(t, nodeRow{Pid: 2, UiPath: "mBase/machine:task/machine:task:del/", Code: "machine:task:del", Name: "menu.machineTaskDel"}, getNode(19))
	require.Equal(t, int64(1), getNode(4).Pid)
	require.Equal(t, int64(1), getNode(6).Pid)
	require.Equal(t, nodeRow{Pid: 10, UiPath: "dbBase/db:save/", Code: "db:save", Name: "menu.dbSave"}, getNode(11))
	require.Equal(t, nodeRow{Pid: 12, UiPath: "rBase/redis:data/", Code: "redis:data", Name: "menu.redisDataOpBase"}, getNode(13))

	// 2. mongo 归一：my-resource 节点改名 mongo:base；孤儿软删且其角色授权迁到新节点
	require.Equal(t, nodeRow{Pid: 7, UiPath: "MR1/MO/", Code: "mongo:base", Name: "menu.mongo"}, getNode(8))
	var oldMongo struct {
		IsDeleted int8 `gorm:"column:is_deleted"`
	}
	require.NoError(t, db.Table("t_sys_resource").Select("is_deleted").Where("id = ?", 9).Scan(&oldMongo).Error)
	require.Equal(t, int8(1), oldMongo.IsDeleted)
	var aliveForNew, aliveForOld int64
	db.Table("t_sys_role_resource").Where("resource_id = ? AND is_deleted = 0", 8).Count(&aliveForNew)
	db.Table("t_sys_role_resource").Where("resource_id = ?", 9).Count(&aliveForOld)
	require.Equal(t, int64(2), aliveForNew)
	require.Zero(t, aliveForOld)

	// 3. 改名：精确匹配旧名才改
	require.Equal(t, "menu.redis", getNode(12).Name)
	require.Equal(t, "menu.mqKafka", getNode(16).Name)
	require.Equal(t, "自定义名", getNode(17).Name)
	require.Equal(t, "Es", getNode(18).Name)

	// 4. 死分组软删并清理角色授权
	var deadMachine, deadMongoGroup struct {
		IsDeleted int8 `gorm:"column:is_deleted"`
	}
	require.NoError(t, db.Table("t_sys_resource").Select("is_deleted").Where("id = ?", 14).Scan(&deadMachine).Error)
	require.NoError(t, db.Table("t_sys_resource").Select("is_deleted").Where("id = ?", 15).Scan(&deadMongoGroup).Error)
	require.Equal(t, int8(1), deadMachine.IsDeleted)
	require.Equal(t, int8(1), deadMongoGroup.IsDeleted)
	var deadGrants int64
	db.Table("t_sys_role_resource").Where("resource_id = ?", 14).Count(&deadGrants)
	require.Zero(t, deadGrants)

	// 幂等：重跑不报错、不新增/改动行
	var resourceCount, grantCount int64
	db.Table("t_sys_resource").Count(&resourceCount)
	db.Table("t_sys_role_resource").Count(&grantCount)
	require.NoError(t, migrateConsolidateResourcePermissions(db))
	var resourceCount2, grantCount2 int64
	db.Table("t_sys_resource").Count(&resourceCount2)
	db.Table("t_sys_role_resource").Count(&grantCount2)
	require.Equal(t, resourceCount, resourceCount2)
	require.Equal(t, grantCount, grantCount2)
	require.Equal(t, "mongo:base", getNode(8).Code)
}

func TestConsolidateMongoReparentsChildrenOfOrphanAnchor(t *testing.T) {
	db := setupConsolidateDB(t)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, name, is_deleted) VALUES
		(7, 0, 'MR1/', '/my-resource', 'menu.myResource', 0),
		(8, 7, 'MR1/MO/', 'mongo', 'Mongo', 0),
		(9, 99, 'old/mongo/', 'mongo:base', 'Mongo', 0),
		(30, 9, 'old/mongo/resource:mongo:save/', 'resource:mongo:save', 'menu.resource.mongo.save', 0)`).Error)

	require.NoError(t, migrateConsolidateResourcePermissions(db))

	var child struct {
		Pid    int64  `gorm:"column:pid"`
		UiPath string `gorm:"column:ui_path"`
	}
	require.NoError(t, db.Table("t_sys_resource").Select("pid, ui_path").Where("id = ?", 30).Scan(&child).Error)
	require.Equal(t, int64(8), child.Pid, "旧锚点下的子按钮必须迁到归一后的节点，不能随锚点被删")
	require.Equal(t, "MR1/MO/resource:mongo:save/", child.UiPath)
}

func TestConsolidateRefusesDeadGroupWithLiveChildren(t *testing.T) {
	db := setupConsolidateDB(t)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, name, is_deleted) VALUES
		(20, 0, '', 'machine', '机器', 0),
		(21, 20, '', 'machine:custom:op', '自定义按钮', 0)`).Error)

	err := migrateConsolidateResourcePermissions(db)
	require.Error(t, err)
	require.Contains(t, err.Error(), "live children")
	require.Contains(t, err.Error(), "machine:custom:op")
	var row struct {
		IsDeleted int8 `gorm:"column:is_deleted"`
	}
	require.NoError(t, db.Table("t_sys_resource").Select("is_deleted").Where("id = ?", 20).Scan(&row).Error)
	require.Equal(t, int8(0), row.IsDeleted)
}

func TestConsolidateReparentFailsClosedWhenParentMissing(t *testing.T) {
	db := setupConsolidateDB(t)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, name, is_deleted) VALUES (30, 0, '', 'db:save', 'menu.dbSave', 0)`).Error)

	err := migrateConsolidateResourcePermissions(db)
	require.Error(t, err)
	require.Contains(t, err.Error(), `parent "db:base" not found for "db:save"`)
	var row struct {
		Pid int64 `gorm:"column:pid"`
	}
	require.NoError(t, db.Table("t_sys_resource").Select("pid").Where("id = ?", 30).Scan(&row).Error)
	require.Zero(t, row.Pid)
}

func TestConsolidateCleansOrphanChain(t *testing.T) {
	db := setupConsolidateDB(t)
	// 根(40) -> 子(41) 正常；孤儿父(50 的父 99 不存在) -> 子(51) -> 孙(52) 整条链都不可达
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, name, is_deleted) VALUES
		(40, 0, '', '/root', 'root', 0),
		(41, 40, '', 'root:child', 'child', 0),
		(50, 99, '', 'orphan:root', 'orphan', 0),
		(51, 50, '', 'orphan:child', 'orphan child', 0),
		(52, 51, '', 'orphan:grandchild', 'orphan grandchild', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, is_deleted) VALUES (2, 52, 1, 'admin', 0)`).Error)

	require.NoError(t, migrateConsolidateResourcePermissions(db))

	var alive []int64
	require.NoError(t, db.Table("t_sys_resource").Where("is_deleted = 0").Order("id ASC").Pluck("id", &alive).Error)
	require.Equal(t, []int64{40, 41}, alive)
	var orphanGrants int64
	db.Table("t_sys_role_resource").Where("resource_id = ?", 52).Count(&orphanGrants)
	require.Zero(t, orphanGrants)
}
