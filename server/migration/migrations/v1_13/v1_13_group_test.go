package v1_13

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type groupResRow struct {
	Id     int64  `gorm:"column:id"`
	Pid    int64  `gorm:"column:pid"`
	UiPath string `gorm:"column:ui_path"`
	Name   string `gorm:"column:name"`
	Code   string `gorm:"column:code"`
	Typ    int8   `gorm:"column:type"`
	Weight int    `gorm:"column:weight"`
}

func seedGroupTestBase(t *testing.T, db *gorm.DB) map[string]int64 {
	t.Helper()
	// 我的资源菜单 + 7 类历史分组节点（容器分组由迁移创建）
	anchors := map[string]int64{
		"machine:base": 11, "db:base": 12, "redis:base": 13, "mongo:base": 14,
		"es:base": 15, "mq:base": 16, "mq:kafka:base": 17, "milvus:base": 18,
	}
	stmts := []string{
		`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted) VALUES
			(10, 0, 'MR/', 1, 1, 'menu.myResource', '/my-resource', 19999998, 'null', 0),
			(11, 10, 'MR/GM/', 2, 1, 'menu.machine', 'machine:base', 29999998, 'null', 0),
			(12, 10, 'MR/GDB/', 2, 1, 'menu.db', 'db:base', 1768729855, 'null', 0),
			(13, 10, 'MR/GR/', 2, 1, 'menu.redis', 'redis:base', 1768729856, 'null', 0),
			(14, 10, 'MR/GMO/', 2, 1, 'menu.mongo', 'mongo:base', 1768729911, 'null', 0),
			(15, 10, 'MR/GES/', 2, 1, 'menu.es', 'es:base', 1768730024, 'null', 0),
			(16, 10, 'MR/GMQ/', 2, 1, 'menu.mq', 'mq:base', 1773365853, 'null', 0),
			(17, 16, 'MR/GMQ/K/', 2, 1, 'menu.mqKafka', 'mq:kafka:base', 1773365877, 'null', 0),
			(18, 10, 'MR/GMV/', 2, 1, 'menu.milvus', 'milvus:base', 1775615036, 'null', 0),
			(19, 10, 'MR/RB/', 2, 1, 'menu.myResourceBase', 'resource:base', 1777000001, 'null', 0),
			(30, 0, 'Tag/TT/', 1, 1, 'menu.tagTree', 'tag-trees', 10000000, 'null', 0),
			(31, 30, 'Tag/TT/C1/', 2, 1, 'menu.container', 'container', 1757145306, 'null', 0),
			(43, 11, 'MR/GM/machine:terminal/', 2, 1, 'menu.machineTerminal', 'machine:terminal', 1, 'null', 0),
			(40, 14, 'MR/GES/TGFPA3Ez/TGFPA3Ez/', 2, 1, 'menu.mongoDataOpDelete', 'mongo:data:del', 1, 'null', 0),
			(41, 15, 'MR/GES/TGFPA3Ez/', 2, 1, 'menu.esDataSave', 'es:data:save', 1, 'null', 0),
			(42, 15, 'MR/GES/TGFPA3Ez/', 2, 1, 'menu.esDataDel', 'es:data:del', 2, 'null', 0)`,
	}
	for _, s := range stmts {
		require.NoError(t, db.Exec(s).Error)
	}
	// 16 个平铺在「我的资源」下的 resource:<key>:save/del 按钮
	keys := []string{"machine", "db", "redis", "mongo", "es", "container", "kafka", "milvus"}
	id := int64(100)
	for _, key := range keys {
		for _, action := range []string{"save", "del"} {
			code := fmt.Sprintf("resource:%s:%s", key, action)
			name := fmt.Sprintf("menu.resource.%s.%s", key, action)
			require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted) VALUES (?, 10, ?, 2, 1, ?, ?, 0, 'null', 0)`,
				id, "MR/"+code+"/", name, code).Error)
			id++
		}
	}
	return anchors
}

func TestGroupResourcePermissions(t *testing.T) {
	db := setupConsolidateDB(t)
	seedGroupTestBase(t, db)
	// 角色授权：5 只授了 machine-保存；6 只授了 container-删除；7 只授了旧容器操作；1 已同时拥有分组与按钮
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, is_deleted) VALUES
		(5, 100, 1, 'admin', 0),
		(6, 111, 1, 'admin', 0),
		(7, 31, 1, 'admin', 0),
		(8, 102, 1, 'admin', 0),
		(1, 11, 1, 'admin', 0),
		(1, 100, 1, 'admin', 0)`).Error)

	require.NoError(t, migrateGroupResourcePermissions(db))

	getByCode := func(code string) groupResRow {
		var row groupResRow
		require.NoError(t, db.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", code).First(&row).Error)
		return row
	}

	// 1. 容器分组节点已创建，位于「我的资源」下
	containerAnchor := getByCode("container:base")
	require.Equal(t, int64(10), containerAnchor.Pid)
	require.Equal(t, "MR/container:base/", containerAnchor.UiPath)
	require.Equal(t, "menu.container", containerAnchor.Name)
	require.Equal(t, int8(2), containerAnchor.Typ)
	require.Equal(t, containerGroupWeight, containerAnchor.Weight)
	require.Greater(t, containerAnchor.Id, int64(115), "新分组节点 id 避开既有行")

	// 2. 16 个 resource:<key>:save/del 全部归入各自类型分组，路径基于新父重建、权重置前
	anchorByKey := map[string]string{
		"machine": "machine:base", "db": "db:base", "redis": "redis:base", "mongo": "mongo:base",
		"es": "es:base", "container": "container:base", "kafka": "mq:kafka:base", "milvus": "milvus:base",
	}
	for key, anchorCode := range anchorByKey {
		anchor := getByCode(anchorCode)
		for _, action := range []string{"save", "del"} {
			code := fmt.Sprintf("resource:%s:%s", key, action)
			row := getByCode(code)
			require.Equal(t, anchor.Id, row.Pid, "%s 应挂到 %s 分组下", code, anchorCode)
			require.Equal(t, anchor.UiPath+code+"/", row.UiPath)
			wantWeight := groupPermSaveWeight
			if action == "del" {
				wantWeight = groupPermDelWeight
			}
			require.Equal(t, wantWeight, row.Weight, "%s 应排在分组子项最前", code)
		}
	}
	// Kafka 归属 mq:kafka:base，而非上层 mq:base
	require.Equal(t, int64(17), getByCode("resource:kafka:save").Pid)
	require.Equal(t, int64(17), getByCode("resource:kafka:del").Pid)

	// 3. 容器操作权限迁入容器分组并改名，且与分组不再同名
	op := getByCode("container")
	require.Equal(t, containerAnchor.Id, op.Pid)
	require.Equal(t, "MR/container:base/container/", op.UiPath)
	require.Equal(t, "menu.containerOp", op.Name)

	// 4. ui_path 异常自愈：跨组前缀与同组重复都被重建为唯一路径
	require.Equal(t, "MR/GMO/mongo:data:del/", getByCode("mongo:data:del").UiPath)
	require.Equal(t, "MR/GES/es:data:save/", getByCode("es:data:save").UiPath)
	require.Equal(t, "MR/GES/es:data:del/", getByCode("es:data:del").UiPath)
	// 正常子项不动
	require.Equal(t, "MR/GM/machine:terminal/", getByCode("machine:terminal").UiPath)

	// 5. 只授了按钮的角色补授分组节点；已持有分组的不重复授权
	grantCount := func(roleId, resourceId int64) int64 {
		var n int64
		require.NoError(t, db.Table("t_sys_role_resource").Where("role_id = ? AND resource_id = ? AND is_deleted = 0", roleId, resourceId).Count(&n).Error)
		return n
	}
	require.Equal(t, int64(1), grantCount(5, 11))
	require.Equal(t, int64(1), grantCount(6, containerAnchor.Id))
	require.Equal(t, int64(1), grantCount(7, containerAnchor.Id))
	require.Equal(t, int64(1), grantCount(8, 12))
	require.Equal(t, int64(1), grantCount(1, 11), "既有分组授权不得重复插入")
	require.Equal(t, int64(1), grantCount(1, 100))

	// 幂等：重跑不新增/改动行，分组节点 id 不变
	var resourceCount, grantCountAll int64
	require.NoError(t, db.Table("t_sys_resource").Count(&resourceCount).Error)
	require.NoError(t, db.Table("t_sys_role_resource").Count(&grantCountAll).Error)
	require.NoError(t, migrateGroupResourcePermissions(db))
	var resourceCount2, grantCountAll2 int64
	require.NoError(t, db.Table("t_sys_resource").Count(&resourceCount2).Error)
	require.NoError(t, db.Table("t_sys_role_resource").Count(&grantCountAll2).Error)
	require.Equal(t, resourceCount, resourceCount2)
	require.Equal(t, grantCountAll, grantCountAll2)
	require.Equal(t, containerAnchor.Id, getByCode("container:base").Id)
	require.Equal(t, containerAnchor.Weight, getByCode("container:base").Weight)
}

func TestGroupToleratesMissingAnchorAndMissingMenu(t *testing.T) {
	t.Run("分组节点缺失只跳过该类型", func(t *testing.T) {
		db := setupConsolidateDB(t)
		require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted) VALUES
			(10, 0, 'MR/', 1, 1, 'menu.myResource', '/my-resource', 1, 'null', 0),
			(100, 10, 'MR/resource:machine:save/', 2, 1, 'menu.resource.machine.save', 'resource:machine:save', 0, 'null', 0),
			(110, 10, 'MR/resource:container:save/', 2, 1, 'menu.resource.container.save', 'resource:container:save', 0, 'null', 0),
			(31, 0, 'Tag/TT/C1/', 2, 1, '自定义容器名', 'container', 1757145306, 'null', 0)`).Error)

		require.NoError(t, migrateGroupResourcePermissions(db))

		var machineSave groupResRow
		require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:machine:save").First(&machineSave).Error)
		require.Equal(t, int64(10), machineSave.Pid, "分组节点缺失时保持原位，不挂到不存在的父节点")

		var containerAnchor, containerSave, op groupResRow
		require.NoError(t, db.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", "container:base").First(&containerAnchor).Error)
		require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:container:save").First(&containerSave).Error)
		require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "container").First(&op).Error)
		require.Equal(t, containerAnchor.Id, containerSave.Pid)
		require.Equal(t, containerAnchor.Id, op.Pid)
		require.Equal(t, "自定义容器名", op.Name, "人工改过的名称不得被覆盖")
	})

	t.Run("我的资源菜单缺失整步跳过", func(t *testing.T) {
		db := setupConsolidateDB(t)
		require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted) VALUES
			(50, 0, 'X/', 2, 1, 'menu.resource.machine.save', 'resource:machine:save', 0, 'null', 0)`).Error)

		require.NoError(t, migrateGroupResourcePermissions(db))

		var count int64
		require.NoError(t, db.Table("t_sys_resource").Count(&count).Error)
		require.Equal(t, int64(1), count, "根菜单缺失时不得凭空创建分组节点")
	})
}
