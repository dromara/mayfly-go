package v1_13

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoveDeadTeamTagSave(t *testing.T) {
	db := setupConsolidateDB(t)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, name, is_deleted) VALUES
		(95, 93, 'Tag/T/', 'teams', 'menu.team', 0),
		(102, 95, 'Tag/T/Oygsq3xg/', 'team:tag:save', 'menu.teamTagSave', 0),
		(97, 95, 'Tag/T/GJslag32/', 'team:save', 'menu.teamSave', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, creator_id, creator, is_deleted) VALUES
		(1, 102, 1, 'admin', 0),
		(2, 102, 1, 'admin', 0),
		(2, 97, 1, 'admin', 0)`).Error)

	require.NoError(t, migrateRemoveDeadTeamTagSave(db))
	// 再跑一次验证幂等
	require.NoError(t, migrateRemoveDeadTeamTagSave(db))

	var alive int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", "team:tag:save").Count(&alive).Error)
	require.Zero(t, alive)
	var del int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ? AND is_deleted = 1", "team:tag:save").Count(&del).Error)
	require.EqualValues(t, 1, del)

	var refs int64
	require.NoError(t, db.Table("t_sys_role_resource").Where("resource_id = ?", 102).Count(&refs).Error)
	require.Zero(t, refs)

	// 同菜单下其它权限（team:save）与授权不受影响
	var saveAlive int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", "team:save").Count(&saveAlive).Error)
	require.EqualValues(t, 1, saveAlive)
	var saveRefs int64
	require.NoError(t, db.Table("t_sys_role_resource").Where("resource_id = ?", 97).Count(&saveRefs).Error)
	require.EqualValues(t, 1, saveRefs)
}
