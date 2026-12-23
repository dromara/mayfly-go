package v1_13

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigPagePermissionCodes(t *testing.T) {
	db := setupConsolidateDB(t)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role (id INTEGER PRIMARY KEY, code TEXT, is_deleted INTEGER DEFAULT 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, code, name, meta, is_deleted) VALUES
		(36, 0, 'dbms23ax/', 1, '/dbms', 'menu.dbms', '{}', 0),
		(93, 0, 'Tag3fhad/', 1, '/tag', 'menu.tag', '{}', 0),
		(150, 36, 'dbms23ax/Sync0Aaa/', 1, 'sync', 'menu.dbDataSync', '{}', 0),
		(1775967930, 36, 'dbms23ax/Ma3kRu1ex/', 1, 'db-mask', 'menu.dbMaskRule', '{"adminOnly":true,"component":"ops/db/component/mask/MaskRuleList","routeName":"DbMaskRuleList"}', 0),
		(1789210000, 93, 'Tag3fhad/AclPo1cy/', 1, 'access-policies', 'menu.accessPolicy', '{"adminOnly":true,"component":"ops/tag/access-policy/AccessPolicyList","routeName":"AccessPolicyList"}', 0),
		(11, 4, 'Xlqig32x/lxqSiae1/', 1, 'roles', 'menu.role', '{"routeName":"RoleList"}', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role (id, code, is_deleted) VALUES
		(1, 'COMMON', 0),
		(2, 'COMMON_EXT', 0),
		(3, 'OPS', 0)`).Error)
	// COMMON：持有 /dbms + db-mask（唯一被授子菜单被撤后 /dbms 变空也删）
	// COMMON_EXT：持有 /dbms + db-mask + sync（还有 sync 子菜单→只删 db-mask，/dbms 保留）
	// OPS：自定义角色持有 access-policies（非公共基线，授权不动）
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, is_deleted) VALUES
		(1, 36, 0), (1, 1775967930, 0),
		(2, 36, 0), (2, 1775967930, 0), (2, 150, 0),
		(3, 1789210000, 0)`).Error)

	require.NoError(t, migrateConfigPagePermissionCodes(db))
	// 再跑一次验证幂等
	require.NoError(t, migrateConfigPagePermissionCodes(db))

	metaOf := func(id int64) string {
		var raw string
		require.NoError(t, db.Table("t_sys_resource").Where("id = ?", id).Pluck("meta", &raw).Error)
		return raw
	}
	// 1. adminOnly 标记被摘掉，其它 meta 字段保留；无关菜单不被动
	for _, id := range []int64{1775967930, 1789210000} {
		m := map[string]any{}
		require.NoError(t, json.Unmarshal([]byte(metaOf(id)), &m))
		require.NotContains(t, m, "adminOnly", "id=%d", id)
		require.NotEmpty(t, m["routeName"], "id=%d", id)
	}
	require.Equal(t, `{"routeName":"RoleList"}`, metaOf(11))

	// 2. 六个按钮码补齐且幂等（不重复插行）
	expectButtons := map[string]struct {
		pid  int64
		path string
		name string
	}{
		"db:mask":            {1775967930, "dbms23ax/Ma3kRu1ex/MaskBase/", "menu.dbMaskRuleBase"},
		"db:mask:save":       {1775967930, "dbms23ax/Ma3kRu1ex/MaskSave/", "menu.dbMaskRuleSave"},
		"db:mask:del":        {1775967930, "dbms23ax/Ma3kRu1ex/MaskDel0/", "menu.dbMaskRuleDelete"},
		"access:policy":      {1789210000, "Tag3fhad/AclPo1cy/AclBase0/", "menu.accessPolicyBase"},
		"access:policy:save": {1789210000, "Tag3fhad/AclPo1cy/AclSave0/", "menu.accessPolicySave"},
		"access:policy:del":  {1789210000, "Tag3fhad/AclPo1cy/AclDel00/", "menu.accessPolicyDelete"},
	}
	for code, want := range expectButtons {
		var rows []struct {
			Pid    int64  `gorm:"column:pid"`
			Type   int    `gorm:"column:type"`
			Status int    `gorm:"column:status"`
			UiPath string `gorm:"column:ui_path"`
			Name   string `gorm:"column:name"`
		}
		require.NoError(t, db.Table("t_sys_resource").
			Select("pid, type, status, ui_path, name").
			Where("code = ? AND is_deleted = 0", code).Scan(&rows).Error)
		require.Len(t, rows, 1, "code=%s 应恰有一条存活行", code)
		require.Equal(t, want.pid, rows[0].Pid, "code=%s", code)
		require.Equal(t, 2, rows[0].Type, "code=%s", code)
		require.Equal(t, 1, rows[0].Status, "code=%s", code)
		require.Equal(t, want.path, rows[0].UiPath, "code=%s", code)
		require.Equal(t, want.name, rows[0].Name, "code=%s", code)
	}

	// 3. COMMON 基线授权被清且空分组被剪；自定义角色不动
	grantsOf := func(roleId int64) []int64 {
		var ids []int64
		require.NoError(t, db.Table("t_sys_role_resource").
			Where("role_id = ? AND is_deleted = 0", roleId).
			Order("resource_id").Pluck("resource_id", &ids).Error)
		return ids
	}
	require.Empty(t, grantsOf(1), "COMMON 的 /dbms 与 db-mask 都要清")
	require.Equal(t, []int64{36, 150}, grantsOf(2), "COMMON_EXT 还有 sync 子菜单，/dbms 要保留")
	require.Equal(t, []int64{1789210000}, grantsOf(3), "自定义角色对授权策略的授权不得被改动")
}

func TestConfigPagePermissionCodesToleratesMissingData(t *testing.T) {
	// 空库/菜单已被人工删除：不得报错，也不得把按钮挂到不存在的父节点上
	db := setupConsolidateDB(t)
	require.NoError(t, migrateConfigPagePermissionCodes(db))
	var count int64
	require.NoError(t, db.Table("t_sys_resource").Count(&count).Error)
	require.Zero(t, count)

	// 只存在 access-policies 菜单：只补它自己的三个按钮
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, code, name, meta, is_deleted) VALUES
		(1789210000, 93, 'Tag3fhad/AclPo1cy/', 1, 'access-policies', 'menu.accessPolicy', '{}', 0)`).Error)
	require.NoError(t, migrateConfigPagePermissionCodes(db))
	var codes []string
	require.NoError(t, db.Table("t_sys_resource").Where("type = 2 AND is_deleted = 0").Order("code").Pluck("code", &codes).Error)
	require.Equal(t, []string{"access:policy", "access:policy:del", "access:policy:save"}, codes)
}
