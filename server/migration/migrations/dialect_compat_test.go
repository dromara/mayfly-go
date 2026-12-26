package migrations

import (
	"os"
	"testing"

	aientity "mayfly-go/internal/ai/domain/entity"
	flowentity "mayfly-go/internal/flow/domain/entity"
	"mayfly-go/migration/migrations/migrationx"
	"mayfly-go/migration/migrations/migtest"
	v112 "mayfly-go/migration/migrations/v1_12"
	v113 "mayfly-go/migration/migrations/v1_13"
	"mayfly-go/pkg/gormx"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 本文件锁住「历史结构升级分支」在 SQLite / MySQL / PostgreSQL 三种元数据库上的一致性：
// 全新库按当前实体建表时这些分支不会执行（旧列/旧表根本不存在），只能手工把表降级回旧形态再跑迁移。
// 同时覆盖 GORM Migrator 在 glebarez/sqlite 驱动上的已知缺陷（HasColumn 子串模糊、DropColumn
// 对表名字符串 panic、重建表丢索引），防止后续迁移回退为直接调用 Migrator。
func TestLegacyMigrationsDialectCompatOnSqlite(t *testing.T) {
	db := migtest.OpenSqlite(t)
	requireLegacyMigrationsDialectCompat(t, db)
}

func TestLegacyMigrationsDialectCompatOnMysql(t *testing.T) {
	adminDSN := os.Getenv(migtest.ItMysqlDSNEnv)
	if adminDSN == "" {
		t.Skipf("set %s to run legacy branch compat against a real mysql", migtest.ItMysqlDSNEnv)
	}
	db, drop := migtest.OpenMysqlTempDB(t, adminDSN)
	defer drop()
	requireLegacyMigrationsDialectCompat(t, db)
}

func TestLegacyMigrationsDialectCompatOnPostgres(t *testing.T) {
	adminDSN := os.Getenv(migtest.ItPostgresDSNEnv)
	if adminDSN == "" {
		t.Skipf("set %s to run legacy branch compat against a real postgres", migtest.ItPostgresDSNEnv)
	}
	db, drop := migtest.OpenPostgresTempDB(t, adminDSN)
	defer drop()
	requireLegacyMigrationsDialectCompat(t, db)
}

func requireLegacyMigrationsDialectCompat(t *testing.T, db *gorm.DB) {
	t.Helper()
	t.Run("v1.12.0 drop legacy columns keep indexes", func(t *testing.T) {
		requireLegacyDropColumns(t, db)
	})
	t.Run("v1.12.0 cron column rename", func(t *testing.T) {
		requireLegacyCronColumnRename(t, db)
	})
	t.Run("v1.12.5 backfill db task resource codes", func(t *testing.T) {
		requireLegacyBackfillDbTaskResourceCodes(t, db)
	})
	t.Run("v1.12.5 drop db task display snapshots", func(t *testing.T) {
		requireLegacyDropDbTaskDisplaySnapshots(t, db)
	})
	t.Run("v1.13 resource tables preserve tag tree indexes", func(t *testing.T) {
		requireLegacyResourceTablesKeepTagTreeIndexes(t, db)
	})
}

// execAll 按顺序执行测试建表/种子 SQL（均为三方言公共语法）
func execAll(t *testing.T, db *gorm.DB, stmts ...string) {
	t.Helper()
	for _, stmt := range stmts {
		require.NoError(t, db.Exec(stmt).Error, "执行失败：%s", stmt)
	}
}

func runMigrationByID(t *testing.T, db *gorm.DB, batch []*gormigrate.Migration, id string) {
	t.Helper()
	for _, m := range batch {
		if m.ID != id {
			continue
		}
		require.NoError(t, m.Migrate(db), "迁移 %s 执行失败", id)
		return
	}
	t.Fatalf("未找到迁移ID：%s", id)
}

func addLegacyColumn(t *testing.T, db *gorm.DB, table, column, ddl string) {
	t.Helper()
	require.NoError(t, db.Exec("ALTER TABLE ? ADD COLUMN ? "+ddl,
		clause.Table{Name: table}, clause.Column{Name: column}).Error)
}

func dropTableIfExists(t *testing.T, db *gorm.DB, table string) {
	t.Helper()
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS ?", clause.Table{Name: table}).Error)
}

func requireLegacyDropColumns(t *testing.T, db *gorm.DB) {
	t.Helper()
	batch := v112.Migrations()

	// 1) TurnItem.action_id：旧代码 SQLite 走 Migrator().DropColumn 重建表会丢掉整表索引
	dropTableIfExists(t, db, "t_ai_turn_item")
	require.NoError(t, db.AutoMigrate(&aientity.TurnItem{}))
	addLegacyColumn(t, db, "t_ai_turn_item", "action_id", "BIGINT NOT NULL DEFAULT 0")
	execAll(t, db,
		"CREATE INDEX idx_turn_action ON t_ai_turn_item (action_id)",
		"CREATE INDEX idx_turn_keep ON t_ai_turn_item (conversation_id)",
	)
	runMigrationByID(t, db, batch, "v1.12.0-ai-turn-item-drop-action-id")
	require.True(t, migrationx.ColumnExists(db, "t_ai_turn_item", "payload"))
	require.False(t, migrationx.ColumnExists(db, "t_ai_turn_item", "action_id"))
	require.True(t, db.Migrator().HasIndex("t_ai_turn_item", "idx_turn_keep"), "删列不得丢失其它索引")
	require.False(t, db.Migrator().HasIndex("t_ai_turn_item", "idx_turn_action"))

	// 2) Procdef.condition：列名是保留字（MySQL/PG），且删列同样要保住其它索引
	dropTableIfExists(t, db, "t_flow_procdef")
	require.NoError(t, db.AutoMigrate(&flowentity.Procdef{}))
	addLegacyColumn(t, db, "t_flow_procdef", "condition", "VARCHAR(255)")
	execAll(t, db,
		"CREATE INDEX idx_procdef_condition ON t_flow_procdef ("+gormx.QuoteIdent(db, "condition")+")",
		"CREATE INDEX idx_procdef_keep ON t_flow_procdef (def_key)",
	)
	runMigrationByID(t, db, batch, "v1.12.0-flow-trigger-policy")
	require.False(t, migrationx.ColumnExists(db, "t_flow_procdef", "condition"))
	require.True(t, db.Migrator().HasIndex("t_flow_procdef", "idx_procdef_keep"), "删列不得丢失其它索引")
	require.False(t, db.Migrator().HasIndex("t_flow_procdef", "idx_procdef_condition"))

	// 3) t_machine_cmd_conf.stratege：旧代码向 SQLite 传表名字符串会 nil pointer panic
	dropTableIfExists(t, db, "t_machine_cmd_conf")
	execAll(t, db,
		"CREATE TABLE t_machine_cmd_conf (id BIGINT PRIMARY KEY, name VARCHAR(50), stratege INTEGER)",
		"CREATE INDEX idx_cmd_stratege ON t_machine_cmd_conf (stratege)",
		"CREATE INDEX idx_cmd_keep ON t_machine_cmd_conf (name)",
		"INSERT INTO t_machine_cmd_conf (id, name, stratege) VALUES (1, 'legacy-cmd', 2)",
	)
	runMigrationByID(t, db, batch, "v1.12.0-machine-cmd-conf-drop-stratege")
	require.False(t, migrationx.ColumnExists(db, "t_machine_cmd_conf", "stratege"))
	require.True(t, migrationx.ColumnExists(db, "t_machine_cmd_conf", "name"))
	require.True(t, db.Migrator().HasIndex("t_machine_cmd_conf", "idx_cmd_keep"))
	require.False(t, db.Migrator().HasIndex("t_machine_cmd_conf", "idx_cmd_stratege"))
	var cmdName string
	require.NoError(t, db.Raw("SELECT name FROM t_machine_cmd_conf WHERE id = 1").Scan(&cmdName).Error)
	require.Equal(t, "legacy-cmd", cmdName)
}

func requireLegacyCronColumnRename(t *testing.T, db *gorm.DB) {
	t.Helper()
	batch := v112.Migrations()

	// 只有旧列 cron_able：走改名（MySQL 5.7/MariaDB 无 RENAME COLUMN，必须 CHANGE COLUMN）
	dropTableIfExists(t, db, "t_db_transfer_task")
	execAll(t, db,
		"CREATE TABLE t_db_transfer_task (id BIGINT PRIMARY KEY, cron_able BIGINT NOT NULL DEFAULT -1, keep_col VARCHAR(20))",
		"INSERT INTO t_db_transfer_task (id, cron_able, keep_col) VALUES (1, 1, 'renamed')",
	)
	runMigrationByID(t, db, batch, "v1.12.0-db-transfer-cron-column-rename")
	require.True(t, migrationx.ColumnExists(db, "t_db_transfer_task", "cron_enabled"))
	require.False(t, migrationx.ColumnExists(db, "t_db_transfer_task", "cron_able"))
	var renamed struct {
		CronEnabled int64  `gorm:"column:cron_enabled"`
		KeepCol     string `gorm:"column:keep_col"`
	}
	require.NoError(t, db.Raw("SELECT cron_enabled, keep_col FROM t_db_transfer_task WHERE id = 1").Scan(&renamed).Error)
	require.Equal(t, int64(1), renamed.CronEnabled, "改名后必须保留旧列数据")
	require.Equal(t, "renamed", renamed.KeepCol)

	// 两列并存：先搬值再删旧列
	dropTableIfExists(t, db, "t_db_transfer_task")
	execAll(t, db,
		"CREATE TABLE t_db_transfer_task (id BIGINT PRIMARY KEY, cron_able BIGINT, cron_enabled BIGINT NOT NULL DEFAULT -1)",
		"INSERT INTO t_db_transfer_task (id, cron_able, cron_enabled) VALUES (1, 1, -1)",
		"INSERT INTO t_db_transfer_task (id, cron_able, cron_enabled) VALUES (2, NULL, 5)",
	)
	runMigrationByID(t, db, batch, "v1.12.0-db-transfer-cron-column-rename")
	require.False(t, migrationx.ColumnExists(db, "t_db_transfer_task", "cron_able"))
	var bothRows []struct {
		Id          uint64 `gorm:"column:id"`
		CronEnabled int64  `gorm:"column:cron_enabled"`
	}
	require.NoError(t, db.Raw("SELECT id, cron_enabled FROM t_db_transfer_task ORDER BY id").Scan(&bothRows).Error)
	require.Len(t, bothRows, 2)
	require.Equal(t, int64(1), bothRows[0].CronEnabled, "并存时旧列值必须搬入新列")
	require.Equal(t, int64(5), bothRows[1].CronEnabled, "并存时不得覆盖新列已有值")
}

func requireLegacyBackfillDbTaskResourceCodes(t *testing.T, db *gorm.DB) {
	t.Helper()
	batch := v112.Migrations()
	for _, table := range []string{"t_db_transfer_task", "t_db_data_sync_task", "t_db"} {
		dropTableIfExists(t, db, table)
	}
	// 旧结构：只有 *_db_id，没有 *_db_code 列；迁移需补列并按 t_db.code 关联回填（相关子查询 UPDATE 三方言通用）
	execAll(t, db,
		"CREATE TABLE t_db (id BIGINT PRIMARY KEY, code VARCHAR(32))",
		"CREATE TABLE t_db_transfer_task (id BIGINT PRIMARY KEY, mode INTEGER NOT NULL DEFAULT 1, src_db_id BIGINT NOT NULL DEFAULT 0, target_db_id BIGINT NOT NULL DEFAULT 0)",
		"CREATE TABLE t_db_data_sync_task (id BIGINT PRIMARY KEY, src_db_id BIGINT NOT NULL DEFAULT 0, target_db_id BIGINT NOT NULL DEFAULT 0)",
		"INSERT INTO t_db (id, code) VALUES (1, 'db_one')",
		"INSERT INTO t_db (id, code) VALUES (2, 'db_two')",
		"INSERT INTO t_db_transfer_task (id, mode, src_db_id, target_db_id) VALUES (1, 1, 1, 2)",
		"INSERT INTO t_db_data_sync_task (id, src_db_id, target_db_id) VALUES (1, 1, 2)",
	)
	runMigrationByID(t, db, batch, "v1.12.5-db-task-backfill-resource-codes")

	type pair struct {
		SrcDbCode    string `gorm:"column:src_db_code"`
		TargetDbCode string `gorm:"column:target_db_code"`
	}
	var transfer pair
	require.NoError(t, db.Raw("SELECT src_db_code, target_db_code FROM t_db_transfer_task WHERE id = 1").Scan(&transfer).Error)
	require.Equal(t, "db_one", transfer.SrcDbCode)
	require.Equal(t, "db_two", transfer.TargetDbCode)
	var syncTask pair
	require.NoError(t, db.Raw("SELECT src_db_code, target_db_code FROM t_db_data_sync_task WHERE id = 1").Scan(&syncTask).Error)
	require.Equal(t, "db_one", syncTask.SrcDbCode)
	require.Equal(t, "db_two", syncTask.TargetDbCode)

	// 幂等重跑
	runMigrationByID(t, db, batch, "v1.12.5-db-task-backfill-resource-codes")
	var transferAgain pair
	require.NoError(t, db.Raw("SELECT src_db_code, target_db_code FROM t_db_transfer_task WHERE id = 1").Scan(&transferAgain).Error)
	require.Equal(t, transfer, transferAgain)
}

func requireLegacyDropDbTaskDisplaySnapshots(t *testing.T, db *gorm.DB) {
	t.Helper()
	batch := v112.Migrations()
	for _, table := range []string{"t_db_transfer_task", "t_db_data_sync_task"} {
		dropTableIfExists(t, db, table)
	}
	execAll(t, db,
		"CREATE TABLE t_db_data_sync_task (id BIGINT PRIMARY KEY, src_tag_path VARCHAR(255), target_tag_path VARCHAR(255), keep_col VARCHAR(20))",
		"CREATE TABLE t_db_transfer_task (id BIGINT PRIMARY KEY, src_tag_path VARCHAR(255), target_tag_path VARCHAR(255), src_inst_name VARCHAR(50), target_inst_name VARCHAR(50), src_db_type VARCHAR(32), keep_col VARCHAR(20))",
		"CREATE INDEX idx_sync_src_path ON t_db_data_sync_task (src_tag_path)",
		"CREATE INDEX idx_sync_keep ON t_db_data_sync_task (keep_col)",
		"CREATE INDEX idx_transfer_src_path ON t_db_transfer_task (src_tag_path)",
		"INSERT INTO t_db_data_sync_task (id, src_tag_path, target_tag_path, keep_col) VALUES (1, 'a/', 'b/', 'sync')",
		"INSERT INTO t_db_transfer_task (id, src_tag_path, target_tag_path, src_inst_name, target_inst_name, src_db_type, keep_col) VALUES (1, 'a/', 'b/', 'i1', 'i2', 'mysql', 'transfer')",
	)
	runMigrationByID(t, db, batch, "v1.12.5-db-task-drop-resource-display-snapshots")

	for _, col := range []string{"src_tag_path", "target_tag_path"} {
		require.False(t, migrationx.ColumnExists(db, "t_db_data_sync_task", col), "旧展示列必须被删除：%s", col)
	}
	for _, col := range []string{"src_tag_path", "target_tag_path", "src_inst_name", "target_inst_name", "src_db_type"} {
		require.False(t, migrationx.ColumnExists(db, "t_db_transfer_task", col), "旧展示列必须被删除：%s", col)
	}
	require.True(t, migrationx.ColumnExists(db, "t_db_data_sync_task", "keep_col"))
	require.True(t, migrationx.ColumnExists(db, "t_db_transfer_task", "keep_col"))
	require.True(t, db.Migrator().HasIndex("t_db_data_sync_task", "idx_sync_keep"), "删列不得丢失其它索引")
	require.False(t, db.Migrator().HasIndex("t_db_data_sync_task", "idx_sync_src_path"))
	require.False(t, db.Migrator().HasIndex("t_db_transfer_task", "idx_transfer_src_path"))
	var keep string
	require.NoError(t, db.Raw("SELECT keep_col FROM t_db_transfer_task WHERE id = 1").Scan(&keep).Error)
	require.Equal(t, "transfer", keep)
}

func requireLegacyResourceTablesKeepTagTreeIndexes(t *testing.T, db *gorm.DB) {
	t.Helper()
	dropTableIfExists(t, db, "t_tag_tree")
	execAll(t, db,
		"CREATE TABLE t_tag_tree (id BIGINT PRIMARY KEY, type SMALLINT NOT NULL DEFAULT -1, code VARCHAR(50) NOT NULL DEFAULT '', code_path VARCHAR(700) NOT NULL DEFAULT '', name VARCHAR(50), remark VARCHAR(255))",
		"CREATE INDEX idx_tag_code ON t_tag_tree (code)",
		"CREATE INDEX idx_tag_code_path ON t_tag_tree (code_path)",
		"INSERT INTO t_tag_tree (id, type, code, code_path, name, remark) VALUES (1, -1, 'tag1', 'tag1/', '旧标签', '')",
	)
	runMigrationByID(t, db, v113.Migrations(), "v1.13.0-resource-tables")
	require.True(t, migrationx.ColumnExists(db, "t_tag_tree", "name"))
	require.True(t, db.Migrator().HasIndex("t_tag_tree", "idx_tag_code"), "扩列不得丢失 idx_tag_code")
	require.True(t, db.Migrator().HasIndex("t_tag_tree", "idx_tag_code_path"), "扩列不得丢失 idx_tag_code_path")
	var name string
	require.NoError(t, db.Raw("SELECT name FROM t_tag_tree WHERE id = 1").Scan(&name).Error)
	require.Equal(t, "旧标签", name)
}
