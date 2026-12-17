package v112

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// createSysResourceTable 按 InsertResource 实际写到的列建表（含软删列）。
//
// InsertResource 的存在性判定必须能读到软删行，缺 is_deleted 列时迁移会直接报错，
// 本表就是「菜单种子可重复升级」的回归锁。
func createSysResourceTable(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id bigint PRIMARY KEY, is_deleted integer default 0, delete_time datetime,
		create_time datetime, creator_id integer, creator text,
		update_time datetime, modifier_id integer, modifier text,
		pid integer, ui_path text, type integer, status integer,
		code text, name text, weight integer, meta text
	)`).Error)
}

func sysResourceRow(t *testing.T, db *gorm.DB, id int64) map[string]any {
	t.Helper()
	var rows []map[string]any
	require.NoError(t, db.Raw(`SELECT * FROM t_sys_resource WHERE id = ?`, id).Scan(&rows).Error)
	require.Len(t, rows, 1)
	return rows[0]
}

// 策略配置页此前没有任何菜单入口（只能从表编辑器的访问控制弹窗或直链进入）：
// 本迁移把菜单行补进「资源」（pid=93），meta 里的 routeName 供前端路由注册表查找组件。
func TestV1127AccessPolicyMenuSeeded(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createSysResourceTable(t, db)

	migration := v1127Migration(t, "v1.12.7-access-policy-menu")
	require.NoError(t, migration.Migrate(db))
	require.NoError(t, migration.Migrate(db), "重复执行必须幂等")

	row := sysResourceRow(t, db, 1789210000)
	require.EqualValues(t, 93, row["pid"], "必须挂在资源（menu.tag）下：策略作用域是资源树节点，对象种类来自各资源域")
	require.Equal(t, "Tag3fhad/AclPo1cy/", row["ui_path"], "子菜单 ui_path 必须落在资源菜单前缀 Tag3fhad/ 下")
	require.EqualValues(t, 20000001, row["weight"], "排在资源目录已有条目之后")
	require.EqualValues(t, 1, row["type"], "必须是菜单节点")
	require.Equal(t, "menu.accessPolicy", row["name"])
	require.Equal(t, "access-policies", row["code"], "code 是路由 path 段")
	require.Contains(t, row["meta"], `"routeName":"AccessPolicyList"`)
	require.Contains(t, row["meta"], `"component":"ops/tag/access-policy/AccessPolicyList"`)
	require.EqualValues(t, 0, row["is_deleted"])
}

// 管理员曾在界面上删掉该菜单时（软删行已存在），升级必须复活它而不是撞主键：
// 只按「未删除」判存在会在这种库上走 INSERT 分支撞 1062，把整条迁移链卡死。
func TestV1127AccessPolicyMenuRevivesSoftDeleted(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createSysResourceTable(t, db)

	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta,
		creator_id, creator, modifier_id, modifier, create_time, update_time, is_deleted, delete_time)
		VALUES (1789210000, 4, 'old/path/', 1, 0, 'menu.accessPolicy', 'old', 0, '{}',
		1, 'admin', 1, 'admin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 1, CURRENT_TIMESTAMP)`).Error)

	migration := v1127Migration(t, "v1.12.7-access-policy-menu")
	require.NoError(t, migration.Migrate(db))

	row := sysResourceRow(t, db, 1789210000)
	require.EqualValues(t, 0, row["is_deleted"], "软删行必须复活")
	require.EqualValues(t, 93, row["pid"], "复活时字段刷新为本次声明的形态")
	require.Equal(t, "Tag3fhad/AclPo1cy/", row["ui_path"], "复活时 ui_path 也刷新为资源目录下的位置")
	require.Equal(t, "access-policies", row["code"], "复活时字段刷新为本次声明的形态")
	require.Contains(t, row["meta"], `"routeName":"AccessPolicyList"`)
}

// 存量库上菜单已被上一版种子插在「系统管理」下（gormigrate 已记账，不会重跑种子）：
// 位置迁移必须按旧位置精确匹配后把它挪到「资源」下，且重复执行无副作用。
func TestV1127AccessPolicyMenuRelocatesFromSystem(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createSysResourceTable(t, db)

	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta,
		creator_id, creator, modifier_id, modifier, create_time, update_time, is_deleted, delete_time)
		VALUES (1789210000, 4, 'Xlqig32x/AclPo1cy/', 1, 1, 'menu.accessPolicy', 'access-policies', 15000000,
		'{"component":"system/access-policy/AccessPolicyList","icon":"Lock","isKeepAlive":true,"routeName":"AccessPolicyList"}',
		1, 'admin', 1, 'admin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 0, NULL)`).Error)

	relocate := v1127Migration(t, "v1.12.7-access-policy-menu-relocate")
	require.NoError(t, relocate.Migrate(db))

	row := sysResourceRow(t, db, 1789210000)
	require.EqualValues(t, 93, row["pid"], "必须从系统管理（pid=4）挪到资源（pid=93）")
	require.Equal(t, "Tag3fhad/AclPo1cy/", row["ui_path"], "ui_path 前缀必须随父节点改为 Tag3fhad/")
	require.EqualValues(t, 20000001, row["weight"])
	require.Equal(t, "access-policies", row["code"], "只改位置，不碰路由标识")
	require.Contains(t, row["meta"], `"routeName":"AccessPolicyList"`, "只改位置，不碰组件与 routeName")

	require.NoError(t, relocate.Migrate(db), "重复执行必须幂等")
	again := sysResourceRow(t, db, 1789210000)
	require.EqualValues(t, 93, again["pid"])
	require.Equal(t, "Tag3fhad/AclPo1cy/", again["ui_path"])
}

// 只挪「仍在旧种子位置且未删除」的行：管理员手工挪走或删掉（软删）的已是用户选择，
// 全新库（种子已直接写到资源下）也不该被这条迁移扰动。
func TestV1127AccessPolicyMenuRelocateLeavesOtherStatesAlone(t *testing.T) {
	cases := []struct {
		name      string
		pid       int64
		uiPath    string
		isDeleted int
	}{
		{name: "管理员手工挪到别处", pid: 555, uiPath: "Custom01/AclPo1cy/", isDeleted: 0},
		{name: "管理员删掉了（软删）", pid: 4, uiPath: "Xlqig32x/AclPo1cy/", isDeleted: 1},
		{name: "全新库种子已在资源下", pid: 93, uiPath: "Tag3fhad/AclPo1cy/", isDeleted: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
			require.NoError(t, err)
			createSysResourceTable(t, db)

			require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta,
				creator_id, creator, modifier_id, modifier, create_time, update_time, is_deleted, delete_time)
				VALUES (1789210000, ?, ?, 1, 1, 'menu.accessPolicy', 'access-policies', 15000000, '{}',
				1, 'admin', 1, 'admin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, ?, NULL)`,
				tc.pid, tc.uiPath, tc.isDeleted).Error)

			relocate := v1127Migration(t, "v1.12.7-access-policy-menu-relocate")
			require.NoError(t, relocate.Migrate(db))

			row := sysResourceRow(t, db, 1789210000)
			require.EqualValues(t, tc.pid, row["pid"], "不在旧种子位置的行不得被改")
			require.Equal(t, tc.uiPath, row["ui_path"])
			require.EqualValues(t, tc.isDeleted, row["is_deleted"])
			require.EqualValues(t, 15000000, row["weight"], "权重也不得被顺手刷新")
		})
	}
}

// 授权策略是超管配置面（接口 requireAdmin）：菜单迁移不得顺手把入口发给 COMMON 角色，
// 否则普通账号会看到一条点了就被 requireAdmin 拒绝的菜单。
func TestV1127AccessPolicyMenuGrantsNoRole(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createSysResourceTable(t, db)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (
		role_id integer, resource_id integer, creator_id integer, creator text,
		create_time datetime, is_deleted integer default 0, delete_time datetime
	)`).Error)

	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-menu").Migrate(db))
	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-menu-relocate").Migrate(db))

	var count int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_sys_role_resource WHERE resource_id = 1789210000`).Scan(&count).Error)
	require.Zero(t, count, "菜单行不得授予任何角色")
}

// 页面源码目录与菜单归属对齐（views/system/access-policy → views/ops/tag/access-policy）：
// 存量库的 meta.component 必须跟着改到当前目录，否则后来人按声明找不到页面。
func TestV1127AccessPolicyMenuComponentRewritten(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createSysResourceTable(t, db)

	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta,
		creator_id, creator, modifier_id, modifier, create_time, update_time, is_deleted, delete_time)
		VALUES (1789210000, 93, 'Tag3fhad/AclPo1cy/', 1, 1, 'menu.accessPolicy', 'access-policies', 20000001,
		'{"component":"system/access-policy/AccessPolicyList","icon":"Lock","isKeepAlive":true,"routeName":"AccessPolicyList"}',
		1, 'admin', 1, 'admin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 0, NULL)`).Error)

	migration := v1127Migration(t, "v1.12.7-access-policy-menu-component")
	require.NoError(t, migration.Migrate(db))

	row := sysResourceRow(t, db, 1789210000)
	require.Contains(t, row["meta"], `"component":"ops/tag/access-policy/AccessPolicyList"`)
	require.NotContains(t, row["meta"], "system/access-policy", "旧目录声明必须清掉")
	require.Contains(t, row["meta"], `"routeName":"AccessPolicyList"`, "只改组件声明，routeName 是前端取组件的真源")
	require.Contains(t, row["meta"], `"icon":"Lock"`)
	require.Contains(t, row["meta"], `"isKeepAlive":true`)
	require.Equal(t, "access-policies", row["code"], "路由标识不受影响")

	require.NoError(t, migration.Migrate(db), "重复执行必须幂等")
	again := sysResourceRow(t, db, 1789210000)
	require.Equal(t, row["meta"], again["meta"], "重跑不得再改 meta")
}

// 只认精确旧值：已经是新路径、被管理员改成别的组件、meta 非法或行已软删的，都不该被动。
func TestV1127AccessPolicyMenuComponentLeavesOtherStatesAlone(t *testing.T) {
	cases := []struct {
		name      string
		meta      string
		isDeleted int
	}{
		{name: "已是新目录", meta: `{"component":"ops/tag/access-policy/AccessPolicyList","icon":"Lock","isKeepAlive":true,"routeName":"AccessPolicyList"}`},
		{name: "管理员换了组件", meta: `{"component":"custom/MyPage","routeName":"AccessPolicyList"}`},
		{name: "meta 无 component", meta: `{"icon":"Lock"}`},
		{name: "meta 非法 JSON", meta: `not-json`},
		{name: "行已软删", meta: `{"component":"system/access-policy/AccessPolicyList","routeName":"AccessPolicyList"}`, isDeleted: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
			require.NoError(t, err)
			createSysResourceTable(t, db)

			require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta,
				creator_id, creator, modifier_id, modifier, create_time, update_time, is_deleted, delete_time)
				VALUES (1789210000, 93, 'Tag3fhad/AclPo1cy/', 1, 1, 'menu.accessPolicy', 'access-policies', 20000001, ?,
				1, 'admin', 1, 'admin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, ?, NULL)`, tc.meta, tc.isDeleted).Error)

			require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-menu-component").Migrate(db))

			row := sysResourceRow(t, db, 1789210000)
			require.Equal(t, tc.meta, row["meta"], "不命中精确旧值时不得改写 meta")
			require.EqualValues(t, tc.isDeleted, row["is_deleted"])
		})
	}
}

// 全新库跑完整两条菜单迁移：种子已直接写当前声明，目录对齐迁移是幂等空操作，
// 最终态必须与存量库升级后的最终态一致。
func TestV1127AccessPolicyMenuFreshDbEndsAtNewComponent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createSysResourceTable(t, db)

	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-menu").Migrate(db))
	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-menu-component").Migrate(db))

	row := sysResourceRow(t, db, 1789210000)
	require.Contains(t, row["meta"], `"component":"ops/tag/access-policy/AccessPolicyList"`)
	require.Contains(t, row["meta"], `"routeName":"AccessPolicyList"`)
}
