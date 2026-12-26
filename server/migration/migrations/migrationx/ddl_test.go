package migrationx

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDDLTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	return db
}

// TestColumnExistsExactOnSqlite 锁住 SQLite 驱动的模糊匹配缺陷：
// 这些列名都不是表里真实的列，但都是真实列名的子串，精确判断必须全部返回 false。
func TestColumnExistsExactOnSqlite(t *testing.T) {
	db := openDDLTestDB(t)
	require.NoError(t, db.Exec(
		"CREATE TABLE t_tricky (id INTEGER PRIMARY KEY, creator_id INTEGER, src_db_id INTEGER, resource_code TEXT, ciphertext_type INTEGER)",
	).Error)
	for _, col := range []string{"id", "creator_id", "src_db_id", "resource_code", "ciphertext_type"} {
		require.True(t, ColumnExists(db, "t_tricky", col), "真实列必须命中：%s", col)
	}
	for _, col := range []string{"nonexistent", "db_id", "code", "type", "user_id"} {
		require.False(t, ColumnExists(db, "t_tricky", col), "不得被其它列的 SQL 子串误命中：%s", col)
	}
	require.False(t, ColumnExists(db, "t_missing_table", "id"))
}

// TestDropColumnCrossDialectBehaviorOnSqlite 锁住 SQLite 下删列的两条约束：
// 不触发 Migrator().DropColumn 的 panic/重建整表丢索引，只删目标列及其索引、保留其它列与索引，
// 并且重复执行幂等。
func TestDropColumnCrossDialectBehaviorOnSqlite(t *testing.T) {
	db := openDDLTestDB(t)
	require.NoError(t, db.Exec(
		"CREATE TABLE t_ddl (id INTEGER PRIMARY KEY, legacy_col INTEGER, keep_col TEXT)",
	).Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_ddl_legacy ON t_ddl (legacy_col)").Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_ddl_keep ON t_ddl (keep_col)").Error)
	require.NoError(t, db.Exec("INSERT INTO t_ddl (id, legacy_col, keep_col) VALUES (1, 7, 'x')").Error)

	require.NoError(t, DropColumn(db, "t_ddl", "missing_col"))
	require.NoError(t, DropColumn(db, "t_ddl", "legacy_col"))
	require.False(t, ColumnExists(db, "t_ddl", "legacy_col"))
	require.True(t, ColumnExists(db, "t_ddl", "keep_col"))
	require.False(t, db.Migrator().HasIndex("t_ddl", "idx_ddl_legacy"))
	require.True(t, db.Migrator().HasIndex("t_ddl", "idx_ddl_keep"), "删列不得丢失其它索引")

	var row struct {
		KeepCol string `gorm:"column:keep_col"`
	}
	require.NoError(t, db.Raw("SELECT keep_col FROM t_ddl WHERE id = 1").Scan(&row).Error)
	require.Equal(t, "x", row.KeepCol)

	require.NoError(t, DropColumn(db, "t_ddl", "legacy_col"), "重复删列必须幂等")
}

func TestRenameColumnOnSqlite(t *testing.T) {
	db := openDDLTestDB(t)
	require.NoError(t, db.Exec(
		"CREATE TABLE t_rename (id INTEGER PRIMARY KEY, old_col VARCHAR(10) NOT NULL DEFAULT 'd')",
	).Error)
	require.NoError(t, db.Exec("INSERT INTO t_rename (id, old_col) VALUES (1, 'v')").Error)

	require.NoError(t, RenameColumn(db, "t_rename", "old_col", "new_col"))
	require.True(t, ColumnExists(db, "t_rename", "new_col"))
	require.False(t, ColumnExists(db, "t_rename", "old_col"))
	var got string
	require.NoError(t, db.Raw("SELECT new_col FROM t_rename WHERE id = 1").Scan(&got).Error)
	require.Equal(t, "v", got)
}
