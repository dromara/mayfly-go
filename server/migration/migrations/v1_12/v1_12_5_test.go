package v112

import (
	"testing"

	dbentity "mayfly-go/internal/db/domain/entity"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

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
	assigned := dbentity.Db{Code: "assigned", Name: "resource-name", Database: "app analytics", GetDatabaseMode: dbentity.DbGetDatabaseModeAssign}
	auto := dbentity.Db{Code: "auto", Name: "auto-resource", GetDatabaseMode: dbentity.DbGetDatabaseModeAuto}

	require.Equal(t, "assigned", matchMaskColumnDbCode("app", []dbentity.Db{assigned}))
	require.Empty(t, matchMaskColumnDbCode("resource-name", []dbentity.Db{assigned}), "资源记录名不能冒充物理库名")
	require.Empty(t, matchMaskColumnDbCode("missing", []dbentity.Db{assigned}), "无匹配不能回退到第一个资源")
	require.Empty(t, matchMaskColumnDbCode("app", []dbentity.Db{assigned, {Code: "other", Database: "app", GetDatabaseMode: dbentity.DbGetDatabaseModeAssign}}), "多个资源命中同一物理库时必须保持空 code")
	require.Equal(t, "auto", matchMaskColumnDbCode("physical_db", []dbentity.Db{auto}), "实例下唯一自动获取资源可安全回填")
	require.Empty(t, matchMaskColumnDbCode("physical_db", []dbentity.Db{auto, assigned}), "自动获取资源与其他资源并存时无法反推归属")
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
