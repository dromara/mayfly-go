package migration

import (
	"mayfly-go/migration/migrations/migtest"
	"mayfly-go/migration/migrations/v1_13"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func seedGateReadyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := migtest.OpenSqlite(t)
	require.NoError(t, db.Exec(`CREATE TABLE t_resource (id INTEGER PRIMARY KEY, code TEXT)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_resource_type_state (resource_type INTEGER PRIMARY KEY, state INTEGER NOT NULL)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE migrations (id TEXT PRIMARY KEY)`).Error)
	for _, m := range v1_13.Migrations() {
		require.NoError(t, db.Exec(`INSERT INTO migrations (id) VALUES (?)`, m.ID).Error)
	}
	return db
}

func TestVerifyUpgradeReady(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		db := seedGateReadyDB(t)
		require.NoError(t, db.Exec(`INSERT INTO t_resource_type_state (resource_type, state) VALUES (1, 1), (2, 1)`).Error)
		require.NoError(t, VerifyUpgradeReady(db))
	})
	t.Run("empty type state defaults ready", func(t *testing.T) {
		db := seedGateReadyDB(t)
		require.NoError(t, VerifyUpgradeReady(db))
	})
	t.Run("legacy table remains", func(t *testing.T) {
		db := seedGateReadyDB(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_machine (id INTEGER PRIMARY KEY)`).Error)
		err := VerifyUpgradeReady(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "upgrade gate rejected startup")
		require.Contains(t, err.Error(), "legacy tables still exist: t_machine")
	})
	t.Run("v1.13 migration not recorded", func(t *testing.T) {
		db := seedGateReadyDB(t)
		require.NoError(t, db.Exec(`DELETE FROM migrations WHERE id = ?`, "v1.13.0-resource-drop-legacy").Error)
		err := VerifyUpgradeReady(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "v1.13.0-resource-drop-legacy")
	})
	t.Run("type state not ready", func(t *testing.T) {
		db := seedGateReadyDB(t)
		require.NoError(t, db.Exec(`INSERT INTO t_resource_type_state (resource_type, state) VALUES (1, 1), (3, 2), (7, 3)`).Error)
		err := VerifyUpgradeReady(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "resource type state not ready: type=3 state=2, type=7 state=3")
	})
	t.Run("new table missing", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec(`CREATE TABLE migrations (id TEXT PRIMARY KEY)`).Error)
		for _, m := range v1_13.Migrations() {
			require.NoError(t, db.Exec(`INSERT INTO migrations (id) VALUES (?)`, m.ID).Error)
		}
		err := VerifyUpgradeReady(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_resource is missing")
		require.Contains(t, err.Error(), "t_resource_type_state is missing")
	})
}
