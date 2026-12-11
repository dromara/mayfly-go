package v112

import (
	"testing"

	flowapp "mayfly-go/internal/flow/application"
	tagentity "mayfly-go/internal/tag/domain/entity"

	"github.com/glebarez/sqlite"
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestV1126MachineOpsMigrations(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id integer PRIMARY KEY, pid integer, ui_path text, type integer, status integer, name text, code text, weight integer, meta text,
		creator_id integer, creator text, modifier_id integer, modifier text, create_time datetime, update_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (
		id integer PRIMARY KEY AUTOINCREMENT, role_id integer, resource_id integer, creator_id integer, creator text, create_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, code, is_deleted) VALUES (3, 0, 'machine', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, create_time, is_deleted) VALUES (1, 3, 1, 'admin', CURRENT_TIMESTAMP, 0)`).Error)

	probeMigration := v1126Migration(t, "v1.12.6-machine-probes")
	require.NoError(t, probeMigration.Migrate(db))
	require.NoError(t, probeMigration.Migrate(db))
	require.True(t, db.Migrator().HasTable("t_machine_probe"))
	require.True(t, db.Migrator().HasTable("t_machine_probe_check"))
	var probeResourceCount int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_resource WHERE code IN ('machine:probe','machine:probe:save','machine:probe:del','machine:probe:run') AND is_deleted = 0`).Scan(&probeResourceCount).Error)
	require.Equal(t, int64(4), probeResourceCount)
	var grantCount int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_role_resource WHERE role_id = 1 AND resource_id IN (1795923686,1795923687,1795923688,1795923689) AND is_deleted = 0`).Scan(&grantCount).Error)
	require.Equal(t, int64(1), grantCount, "仅基础探测权限随机器菜单继承，写操作必须显式授权")

	taskMigration := v1126Migration(t, "v1.12.6-machine-exec-tasks")
	require.NoError(t, taskMigration.Migrate(db))
	require.NoError(t, taskMigration.Migrate(db))
	require.True(t, db.Migrator().HasTable("t_machine_exec_task"))
	var taskResourceCount int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_resource WHERE code IN ('machine:task','machine:task:run','machine:task:del') AND is_deleted = 0`).Scan(&taskResourceCount).Error)
	require.Equal(t, int64(3), taskResourceCount)
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_role_resource WHERE role_id = 1 AND resource_id IN (1795923690,1795923691,1795923692) AND is_deleted = 0`).Scan(&grantCount).Error)
	require.Equal(t, int64(1), grantCount, "仅基础任务查看权限随机器菜单继承，运行与删除必须显式授权")
}

func TestV1126MachineServicePermissionSplit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id integer PRIMARY KEY, pid integer, ui_path text, type integer, status integer, name text, code text, weight integer, meta text,
		creator_id integer, creator text, modifier_id integer, modifier text, create_time datetime, update_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (
		id integer PRIMARY KEY AUTOINCREMENT, role_id integer, resource_id integer, creator_id integer, creator text, create_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, code, name, weight, is_deleted) VALUES
		(3, 0, 'machine', 'machine', 0, 0),
		(1795923684, 3, 'machine:service:manage', 'menu.machineServiceManage', 150000000, 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, create_time, is_deleted) VALUES
		(1, 3, 1, 'admin', CURRENT_TIMESTAMP, 0),
		(2, 3, 1, 'admin', CURRENT_TIMESTAMP, 0),
		(1, 1795923684, 1, 'admin', CURRENT_TIMESTAMP, 0),
		(2, 1795923684, 1, 'admin', CURRENT_TIMESTAMP, 0)`).Error)

	migration := v1126Migration(t, "v1.12.6-machine-service-permission-split")
	require.NoError(t, migration.Migrate(db))
	require.NoError(t, migration.Migrate(db))

	var resources []struct {
		Id   int64
		Code string
	}
	require.NoError(t, db.Raw(`SELECT id, code FROM t_sys_resource WHERE id IN (1795923684, 1795923693) AND is_deleted = 0 ORDER BY id`).Scan(&resources).Error)
	require.Equal(t, []struct {
		Id   int64
		Code string
	}{
		{Id: 1795923684, Code: "machine:service:view"},
		{Id: 1795923693, Code: "machine:service:manage"},
	}, resources)

	var viewGrants, manageGrants int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_role_resource WHERE resource_id = 1795923684 AND is_deleted = 0`).Scan(&viewGrants).Error)
	require.Equal(t, int64(2), viewGrants, "旧自动授权随原资源降级为查看权限")
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_role_resource WHERE resource_id = 1795923693 AND is_deleted = 0`).Scan(&manageGrants).Error)
	require.Zero(t, manageGrants, "服务写权限不得随机器菜单自动继承")
}

// /machine 分组的 redirect 指向已下线的机器列表菜单：迁移必须清掉它，同时不得牵连其它分组、
// 不得把非法 JSON 当成自己的故障，且重复执行无副作用。
func TestV1126MachineMenuRedirectCleanup(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id integer PRIMARY KEY, pid integer, ui_path text, type integer, status integer, name text, code text, weight integer, meta text,
		creator_id integer, creator text, modifier_id integer, modifier text, create_time datetime, update_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, code, name, type, meta, is_deleted) VALUES
		(2, 0, '/machine', 'menu.machine', 1, '{"icon":"Monitor","isKeepAlive":true,"redirect":"machine/list","routeName":"Machine"}', 0),
		(4, 0, '/sys', 'menu.system', 1, '{"icon":"Setting","isKeepAlive":true,"redirect":"/sys/resources","routeName":"sys"}', 0),
		(9, 0, '/broken', 'menu.broken', 1, 'not-a-json', 0)`).Error)

	metaOf := func(id int64) string {
		var meta string
		require.NoError(t, db.Raw(`SELECT meta FROM t_sys_resource WHERE id = ?`, id).Scan(&meta).Error)
		return meta
	}

	migration := v1126Migration(t, "v1.12.6-machine-menu-redirect")
	require.NoError(t, migration.Migrate(db))
	cleaned := metaOf(2)
	require.NoError(t, migration.Migrate(db), "重复执行不得报错")
	require.Equal(t, cleaned, metaOf(2), "重复执行不得再次改写")

	require.JSONEq(t, `{"icon":"Monitor","isKeepAlive":true,"routeName":"Machine"}`, cleaned)
	require.JSONEq(t, `{"icon":"Setting","isKeepAlive":true,"redirect":"/sys/resources","routeName":"sys"}`, metaOf(4), "其它分组的有效跳转不得被牵连")
	require.Equal(t, "not-a-json", metaOf(9), "非法 JSON 不是本迁移要修的对象")
}

// TestV1126FlowProcdefDanglingRelate 存量悬空绑定清理：只清「指向已软删定义」与「定义行不存在」
// 两类悬空，指向存活定义的、非流程定义类型的绑定一律不动；被清的行不再命中条件，重跑零副作用。
//
// 这是 DeleteProcdef 漏清绑定的历史存量修复：悬空绑定会让 GetProcdefByCodePath 报 record not found，
// fail-closed 把该标签路径下所有执行整体拒掉；断言按行精确比对，多清一条或漏清一条都会红
func TestV1126FlowProcdefDanglingRelate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_flow_procdef (
		id integer PRIMARY KEY, is_deleted integer default 0
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_tag_tree_relate (
		id integer PRIMARY KEY, tag_id integer, relate_type integer, relate_id integer, is_deleted integer default 0, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_msg_tmpl_biz (
		id integer PRIMARY KEY, tmpl_id integer, biz_id integer, biz_type text, is_deleted integer default 0, delete_time datetime
	)`).Error)

	// 定义 1 存活、定义 2 已软删
	require.NoError(t, db.Exec(`INSERT INTO t_flow_procdef (id, is_deleted) VALUES (1, 0), (2, 1)`).Error)
	// 绑定 1/2/3 是流程定义类型：分别指向存活定义、软删定义、不存在的定义；4 是其它关联类型，不该被动
	require.NoError(t, db.Exec(`INSERT INTO t_tag_tree_relate (id, relate_type, relate_id, is_deleted) VALUES
		(1, ?, 1, 0), (2, ?, 2, 0), (3, ?, 999, 0), (4, 1, 2, 0)`,
		tagentity.TagRelateTypeFlowDef, tagentity.TagRelateTypeFlowDef, tagentity.TagRelateTypeFlowDef).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_msg_tmpl_biz (id, biz_type, biz_id, is_deleted) VALUES
		(1, ?, 1, 0), (2, ?, 2, 0), (3, ?, 999, 0), (4, 'other:biz', 2, 0)`,
		flowapp.FlowTaskNotifyBizKey, flowapp.FlowTaskNotifyBizKey, flowapp.FlowTaskNotifyBizKey).Error)

	migration := v1126Migration(t, "v1.12.6-flow-procdef-dangling-relate")
	require.NoError(t, migration.Migrate(db))
	require.NoError(t, migration.Migrate(db)) // 幂等：重跑零副作用

	aliveIds := func(table string) []int64 {
		t.Helper()
		var ids []int64
		require.NoError(t, db.Raw(`SELECT id FROM `+table+` WHERE is_deleted = 0 ORDER BY id`).Scan(&ids).Error)
		return ids
	}
	require.Equal(t, []int64{1, 4}, aliveIds("t_tag_tree_relate"), "只应保留指向存活定义的绑定与其它关联类型各一条")
	require.Equal(t, []int64{1, 4}, aliveIds("t_msg_tmpl_biz"), "只应保留指向存活定义的模板绑定与其它业务类型各一条")

	var cleaned int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_tag_tree_relate WHERE is_deleted = 1 AND delete_time IS NOT NULL`).Scan(&cleaned).Error)
	require.Equal(t, int64(2), cleaned, "两条悬空资源绑定应被软删并带上删除时间")
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_msg_tmpl_biz WHERE is_deleted = 1 AND delete_time IS NOT NULL`).Scan(&cleaned).Error)
	require.Equal(t, int64(2), cleaned, "两条悬空模板绑定应被软删并带上删除时间")
}

func v1126Migration(t *testing.T, id string) *gormigrate.Migration {
	t.Helper()
	for _, migration := range v1126() {
		if migration.ID == id {
			return migration
		}
	}
	t.Fatalf("迁移不存在: %s", id)
	return nil
}
