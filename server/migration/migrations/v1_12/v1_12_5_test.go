package v112

import (
	"mayfly-go/migration/migrations/migrationx"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestV1125MachineOpsMigrations(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_machine_cmd_conf (id integer PRIMARY KEY, status integer)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_machine_cmd_conf (id, status) VALUES (1, 0), (2, 1), (3, -1)`).Error)

	statusMigration := v1125Migration(t, "v1.12.5-machine-cmd-conf-status-backfill")
	require.NoError(t, statusMigration.Migrate(db))
	require.NoError(t, statusMigration.Migrate(db))
	var statuses []int
	require.NoError(t, db.Raw(`SELECT status FROM t_machine_cmd_conf ORDER BY id`).Scan(&statuses).Error)
	require.Equal(t, []int{1, 1, -1}, statuses, "历史 0 态补为启用，显式禁用不得被覆盖")

	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id integer PRIMARY KEY, pid integer, ui_path text, type integer, status integer, name text, code text, weight integer, meta text,
		creator_id integer, creator text, modifier_id integer, modifier text, create_time datetime, update_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (
		id integer PRIMARY KEY AUTOINCREMENT, role_id integer, resource_id integer, creator_id integer, creator text, create_time datetime, is_deleted integer, delete_time datetime
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, code, is_deleted) VALUES (3, 0, 'machine', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, create_time, is_deleted) VALUES (1, 3, 1, 'admin', CURRENT_TIMESTAMP, 0)`).Error)

	resourceMigration := v1125Migration(t, "v1.12.5-machine-service-manage-resource")
	require.NoError(t, resourceMigration.Migrate(db))
	require.NoError(t, resourceMigration.Migrate(db))
	var resource struct {
		Pid  int64
		Code string
		Typ  int8
		Name string
	}
	require.NoError(t, db.Raw(`SELECT pid, code, type AS typ, name FROM t_sys_resource WHERE id = 1795923684`).Scan(&resource).Error)
	require.Equal(t, int64(3), resource.Pid)
	require.Equal(t, "machine:service:manage", resource.Code)
	require.Equal(t, int8(2), resource.Typ)
	require.Equal(t, "menu.machineServiceManage", resource.Name)
	var grantCount int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_role_resource WHERE role_id = 1 AND resource_id = 1795923684 AND is_deleted = 0`).Scan(&grantCount).Error)
	require.Equal(t, int64(1), grantCount, "已有机器菜单角色必须同步获得服务管理权限，且重跑不得重复授权")
}

func v1125Migration(t *testing.T, id string) *gormigrate.Migration {
	t.Helper()
	for _, migration := range v1125() {
		if migration.ID == id {
			return migration
		}
	}
	t.Fatalf("迁移不存在: %s", id)
	return nil
}

func TestBackfillDbTaskResourceCodes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)

	require.NoError(t, db.Exec(`CREATE TABLE t_db (id integer PRIMARY KEY, code text NOT NULL)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db (id, code) VALUES (10, 'src-code'), (20, 'target-code')`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_data_sync_task (id integer PRIMARY KEY, src_db_id integer, target_db_id integer)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_transfer_task (id integer PRIMARY KEY, src_db_id integer, target_db_id integer, mode integer)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_data_sync_task (id, src_db_id, target_db_id) VALUES (1, 10, 20), (2, 999, 999)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_transfer_task (id, src_db_id, target_db_id, mode) VALUES (1, 10, 20, 1), (2, 10, 0, 2), (3, 10, 20, 2), (4, 999, 999, 1)`).Error)

	require.NoError(t, backfillDbTaskResourceCodes(db))

	var syncTask struct {
		SrcDbCode    string
		TargetDbCode string
	}
	require.NoError(t, db.Raw(`SELECT src_db_code, target_db_code FROM t_db_data_sync_task WHERE id = 1`).Scan(&syncTask).Error)
	require.Equal(t, "src-code", syncTask.SrcDbCode)
	require.Equal(t, "target-code", syncTask.TargetDbCode)
	var orphanCode string
	require.NoError(t, db.Raw(`SELECT COALESCE(src_db_code, '<null>') FROM t_db_data_sync_task WHERE id = 2`).Scan(&orphanCode).Error)
	require.Empty(t, orphanCode, "孤儿 dbId 必须回填为空串，不能留下 NULL")

	var transferTasks []struct {
		SrcDbCode    string
		TargetDbCode string
	}
	require.NoError(t, db.Raw(`SELECT src_db_code, target_db_code FROM t_db_transfer_task ORDER BY id`).Scan(&transferTasks).Error)
	require.Len(t, transferTasks, 4)
	require.Equal(t, "src-code", transferTasks[0].SrcDbCode)
	require.Equal(t, "target-code", transferTasks[0].TargetDbCode)
	require.Equal(t, "src-code", transferTasks[1].SrcDbCode)
	require.Empty(t, transferTasks[1].TargetDbCode)
	require.Equal(t, "src-code", transferTasks[2].SrcDbCode)
	require.Empty(t, transferTasks[2].TargetDbCode, "文件模式即使残留目标 id，也不应生成目标 code")
	require.Empty(t, transferTasks[3].SrcDbCode)
	require.Empty(t, transferTasks[3].TargetDbCode)

	// 重跑只补空值，不覆盖已有稳定 code。
	require.NoError(t, db.Exec(`UPDATE t_db_data_sync_task SET src_db_code = 'manual-code' WHERE id = 1`).Error)
	require.NoError(t, backfillDbTaskResourceCodes(db))
	require.NoError(t, db.Raw(`SELECT src_db_code FROM t_db_data_sync_task WHERE id = 1`).Scan(&syncTask.SrcDbCode).Error)
	require.Equal(t, "manual-code", syncTask.SrcDbCode)
}

func TestBackfillMaskColumnDbCodes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)

	require.NoError(t, db.Exec(`CREATE TABLE t_db (id integer PRIMARY KEY, instance_id integer, code text, name text, database text, get_database_mode integer)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_mask_column (id integer PRIMARY KEY, instance_id integer, db_name text)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db (id, instance_id, code, name, database, get_database_mode) VALUES
		(1, 1, 'exact-code', 'app', 'app analytics', 1),
		(2, 3, 'auto-code', 'record', '', -1)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_mask_column (id, instance_id, db_name) VALUES
		(1, 1, 'app'),
		(2, 1, 'analytics'),
		(3, 3, 'physical_db'),
		(5, 1, '')`).Error)

	require.NoError(t, backfillMaskColumnDbCodes(db))
	var rows []struct {
		Id     uint64
		DbCode string
	}
	require.NoError(t, db.Raw(`SELECT id, db_code FROM t_db_mask_column ORDER BY id`).Scan(&rows).Error)
	require.Len(t, rows, 4)
	require.Equal(t, "exact-code", rows[0].DbCode)
	require.Equal(t, "exact-code", rows[1].DbCode)
	require.Equal(t, "auto-code", rows[2].DbCode)
	require.Empty(t, rows[3].DbCode)

	// 已有 code 不覆盖，重跑只补空值。
	require.NoError(t, db.Exec(`UPDATE t_db_mask_column SET db_code = 'manual-code' WHERE id = 1`).Error)
	require.NoError(t, backfillMaskColumnDbCodes(db))
	var code string
	require.NoError(t, db.Raw(`SELECT db_code FROM t_db_mask_column WHERE id = 1`).Scan(&code).Error)
	require.Equal(t, "manual-code", code)
}

func TestBackfillMaskColumnDbCodesRejectsUnresolvedIdentity(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_db (id integer PRIMARY KEY, instance_id integer, code text, name text, database text, get_database_mode integer)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_mask_column (id integer PRIMARY KEY, instance_id integer, db_name text)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_mask_column (id, instance_id, db_name) VALUES (1, 1, 'missing_db')`).Error)

	err = backfillMaskColumnDbCodes(db)
	require.ErrorContains(t, err, "cannot uniquely backfill db_code")
	var code string
	require.NoError(t, db.Raw(`SELECT COALESCE(db_code, '<null>') FROM t_db_mask_column WHERE id = 1`).Scan(&code).Error)
	require.Empty(t, code, "迁移失败时不能留下伪成功或 NULL 身份")
}

func TestMatchMaskColumnDbCodeRequiresUniquePhysicalMatch(t *testing.T) {
	assigned := migrationx.LegacyV112Db{Code: "assigned", Name: "resource-name", Database: "app analytics", GetDatabaseMode: migrationx.LegacyV112DbGetDatabaseModeAssign}
	auto := migrationx.LegacyV112Db{Code: "auto", Name: "auto-resource", GetDatabaseMode: migrationx.LegacyV112DbGetDatabaseModeAuto}

	require.Equal(t, "assigned", matchMaskColumnDbCode("app", []migrationx.LegacyV112Db{assigned}))
	require.Empty(t, matchMaskColumnDbCode("resource-name", []migrationx.LegacyV112Db{assigned}), "资源记录名不能冒充物理库名")
	require.Empty(t, matchMaskColumnDbCode("missing", []migrationx.LegacyV112Db{assigned}), "无匹配不能回退到第一个资源")
	require.Empty(t, matchMaskColumnDbCode("app", []migrationx.LegacyV112Db{assigned, {Code: "other", Database: "app", GetDatabaseMode: migrationx.LegacyV112DbGetDatabaseModeAssign}}), "多个资源命中同一物理库时必须保持空 code")
	require.Equal(t, "auto", matchMaskColumnDbCode("physical_db", []migrationx.LegacyV112Db{auto}), "实例下唯一自动获取资源可安全回填")
	require.Empty(t, matchMaskColumnDbCode("physical_db", []migrationx.LegacyV112Db{auto, assigned}), "自动获取资源与其他资源并存时无法反推归属")
}

func TestDropDbTaskDisplaySnapshots(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)

	require.NoError(t, db.Exec(`CREATE TABLE t_db_data_sync_task (
		id integer PRIMARY KEY,
		src_db_id integer NOT NULL,
		src_db_name text NOT NULL,
		src_tag_path text,
		target_db_id integer NOT NULL,
		target_db_name text NOT NULL,
		target_tag_path text,
		target_table_name text NOT NULL
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_transfer_task (
		id integer PRIMARY KEY,
		src_db_id integer NOT NULL,
		src_db_name text NOT NULL,
		src_tag_path text,
		src_db_type text,
		src_inst_name text,
		target_db_id integer NOT NULL,
		target_db_name text NOT NULL,
		target_db_type text NOT NULL,
		target_inst_name text,
		target_tag_path text
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_data_sync_task
		(id, src_db_id, src_db_name, src_tag_path, target_db_id, target_db_name, target_tag_path, target_table_name)
		VALUES (1, 10, 'src', 'old/', 20, 'dst', 'old/', 't_user')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_transfer_task
		(id, src_db_id, src_db_name, src_tag_path, src_db_type, src_inst_name, target_db_id, target_db_name, target_db_type, target_inst_name, target_tag_path)
		VALUES (1, 10, 'src', 'old/', 'mysql', 'src-inst', 20, 'dst', 'postgres', 'dst-inst', 'old/')`).Error)

	require.NoError(t, dropDbTaskDisplaySnapshots(db))

	for _, table := range []string{"t_db_data_sync_task", "t_db_transfer_task"} {
		require.False(t, db.Migrator().HasColumn(table, "src_tag_path"), table+" src_tag_path 应删除")
		require.False(t, db.Migrator().HasColumn(table, "target_tag_path"), table+" target_tag_path 应删除")
	}
	require.False(t, db.Migrator().HasColumn("t_db_transfer_task", "src_inst_name"))
	require.False(t, db.Migrator().HasColumn("t_db_transfer_task", "target_inst_name"))
	require.False(t, db.Migrator().HasColumn("t_db_transfer_task", "src_db_type"))

	// 执行所需字段必须保留，任务数据不能因清理展示快照而丢失。
	require.True(t, db.Migrator().HasColumn("t_db_data_sync_task", "src_db_id"))
	require.True(t, db.Migrator().HasColumn("t_db_data_sync_task", "target_table_name"))
	require.True(t, db.Migrator().HasColumn("t_db_transfer_task", "target_db_type"))
	var syncCount, transferCount int64
	require.NoError(t, db.Table("t_db_data_sync_task").Count(&syncCount).Error)
	require.NoError(t, db.Table("t_db_transfer_task").Count(&transferCount).Error)
	require.EqualValues(t, 1, syncCount)
	require.EqualValues(t, 1, transferCount)

	// 列已不存在时重跑必须安全无操作。
	require.NoError(t, dropDbTaskDisplaySnapshots(db))
}
