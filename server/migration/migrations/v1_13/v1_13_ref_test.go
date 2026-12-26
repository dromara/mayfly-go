package v1_13

import (
	"mayfly-go/migration/migrations/migtest"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func seedRefFixtures(t *testing.T, db *gorm.DB) {
	t.Helper()
	stmts := []string{
		// machine 子表
		`CREATE TABLE t_machine_file (id INTEGER PRIMARY KEY AUTOINCREMENT, machine_id INTEGER NOT NULL, name TEXT)`,
		`INSERT INTO t_machine_file (id, machine_id, name) VALUES (1, 1, 'f1')`,
		`CREATE TABLE t_machine_script (id INTEGER PRIMARY KEY AUTOINCREMENT, machine_id INTEGER NOT NULL, name TEXT)`,
		`INSERT INTO t_machine_script (id, machine_id, name) VALUES (1, 0, 'public'), (2, 1, 'private')`,
		// mask column / baseline / sql exec / metric sample
		//（v1.12.5 已先按实例解析 db_code，本迁移只做 instance_code 回填与 fail-closed 校验）
		`CREATE TABLE t_db_mask_column (id INTEGER PRIMARY KEY AUTOINCREMENT, instance_id INTEGER NOT NULL, db_code TEXT NOT NULL DEFAULT '', db_name TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO t_db_mask_column (id, instance_id, db_code, db_name) VALUES (1, 1, 'db_a', 'a'), (2, 1, '', '')`,
		`CREATE TABLE t_db_schema_baseline (id INTEGER PRIMARY KEY AUTOINCREMENT, db_id INTEGER NOT NULL, instance_id INTEGER NOT NULL, db TEXT NOT NULL, "table" TEXT NOT NULL)`,
		`INSERT INTO t_db_schema_baseline (id, db_id, instance_id, db, "table") VALUES (1, 1, 1, 'a', 't1')`,
		`CREATE TABLE t_db_sql_exec (id INTEGER PRIMARY KEY AUTOINCREMENT, db_id INTEGER NOT NULL)`,
		`INSERT INTO t_db_sql_exec (id, db_id) VALUES (1, 1)`,
		// 迁移任务：mode=1 双端回填；mode=2 target 允许为空
		`CREATE TABLE t_db_transfer_task (id INTEGER PRIMARY KEY AUTOINCREMENT, mode INTEGER NOT NULL, src_db_id INTEGER NOT NULL, target_db_id INTEGER NOT NULL, src_db_code TEXT NOT NULL DEFAULT '', target_db_code TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO t_db_transfer_task (id, mode, src_db_id, target_db_id) VALUES (1, 1, 1, 2), (2, 2, 1, 0)`,
		// 告警事件：正常 + 孤儿
		`CREATE TABLE t_alert_event (id INTEGER PRIMARY KEY AUTOINCREMENT, resource_type INTEGER NOT NULL, resource_id INTEGER NOT NULL, resource_name TEXT)`,
		`INSERT INTO t_alert_event (id, resource_type, resource_id, resource_name) VALUES (1, 1, 1, 'm1'), (2, 1, 999, 'orphan')`,
		// 告警规则：scope_value 数字 id
		`CREATE TABLE t_alert_rule (id INTEGER PRIMARY KEY AUTOINCREMENT, resource_type INTEGER NOT NULL, scope_type INTEGER NOT NULL, scope_value TEXT)`,
		`INSERT INTO t_alert_rule (id, resource_type, scope_type, scope_value) VALUES (1, 1, 1, '1')`,
		// 标签绑定：同一 label 同时绑定 machine=1 与 redis=1（不同资源表相同数字 id）
		`CREATE TABLE t_label_binding (id INTEGER PRIMARY KEY AUTOINCREMENT, is_deleted INTEGER NOT NULL DEFAULT 0, label_id INTEGER NOT NULL, target_type TEXT NOT NULL, target_id INTEGER NOT NULL, target_code TEXT NOT NULL DEFAULT '')`,
		`CREATE UNIQUE INDEX idx_lb_unique ON t_label_binding (label_id, target_type, target_id)`,
		`INSERT INTO t_label_binding (id, label_id, target_type, target_id) VALUES (1, 3, 'machine', 1), (2, 3, 'redis', 1), (3, 3, 'alert_rule', 1)`,
		// JSON 引用
		`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY AUTOINCREMENT, match_cond TEXT)`,
		`INSERT INTO t_aiops_trigger (id, match_cond) VALUES (1, '{"resourceType":1,"resourceIds":[1],"keep":"x"}')`,
		`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY AUTOINCREMENT, biz_form TEXT)`,
		`INSERT INTO t_flow_procinst (id, biz_form) VALUES (1, '{"id":1,"other":"keep"}')`,
		`CREATE TABLE t_aiops_task (id INTEGER PRIMARY KEY AUTOINCREMENT, extra TEXT)`,
		`INSERT INTO t_aiops_task (id, extra) VALUES (1, '{"instructionSegments":[{"type":"resource","extra":{"id":1,"resourceType":1,"other":"k"}}]}')`,
		`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY AUTOINCREMENT, status TEXT NOT NULL DEFAULT 'pending', params TEXT)`,
		`INSERT INTO t_aiops_proposal (id, status, params) VALUES (1, 'pending', '{"machineId":1,"dbId":2,"keep":"k"}'), (2, 'executed', '{"machineId":1,"machineCode":"m1","keep":"same"}'), (3, 'rejected', '{"machineId":1,"machineCode":"other","keep":"conflict"}')`,
	}
	for _, s := range stmts {
		require.NoError(t, db.Exec(s).Error, s)
	}
}

func TestResourceRefCodeMigration(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	seedRefFixtures(t, db)

	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	// machine 子表：machine_id 已删除、machine_code 回填（脚本 0 → 空串）
	var file struct {
		MachineCode string `gorm:"column:machine_code"`
	}
	require.NoError(t, db.Table("t_machine_file").First(&file).Error)
	require.Equal(t, "m1", file.MachineCode)
	require.False(t, db.Migrator().HasColumn("t_machine_file", "machine_id"))
	var scripts []struct {
		Code string `gorm:"column:machine_code"`
	}
	require.NoError(t, db.Table("t_machine_script").Order("id ASC").Find(&scripts).Error)
	require.Equal(t, "", scripts[0].Code)
	require.Equal(t, "m1", scripts[1].Code)

	// t_db.instance_code
	var dbRow struct {
		InstanceCode string `gorm:"column:instance_code"`
		Code         string `gorm:"column:code"`
	}
	require.NoError(t, db.Table("t_db").Where("code = ?", "db_a").First(&dbRow).Error)
	require.Equal(t, "d1", dbRow.InstanceCode)
	require.False(t, db.Migrator().HasColumn("t_db", "instance_id"))

	// mask column：instance_code 回填，db_code 沿用 v1.12.5 解析结果；通配行 db_code 保持空
	var masks []struct {
		InstanceCode string `gorm:"column:instance_code"`
		DbCode       string `gorm:"column:db_code"`
		DbName       string `gorm:"column:db_name"`
	}
	require.NoError(t, db.Table("t_db_mask_column").Order("id ASC").Find(&masks).Error)
	require.Equal(t, "d1", masks[0].InstanceCode)
	require.Equal(t, "db_a", masks[0].DbCode)
	require.Equal(t, "", masks[1].DbCode)
	require.False(t, db.Migrator().HasColumn("t_db_mask_column", "instance_id"))

	// baseline：instance_code/db_code 回填，旧列删除，新唯一索引存在
	var baseline struct {
		InstanceCode string `gorm:"column:instance_code"`
		DbCode       string `gorm:"column:db_code"`
	}
	require.NoError(t, db.Table("t_db_schema_baseline").First(&baseline).Error)
	require.Equal(t, "d1", baseline.InstanceCode)
	require.Equal(t, "db_a", baseline.DbCode)
	require.False(t, db.Migrator().HasColumn("t_db_schema_baseline", "db_id"))
	require.True(t, db.Migrator().HasIndex("t_db_schema_baseline", "idx_schema_baseline_scope_code"))

	// sql exec
	var execRow struct {
		DbCode string `gorm:"column:db_code"`
	}
	require.NoError(t, db.Table("t_db_sql_exec").First(&execRow).Error)
	require.Equal(t, "db_a", execRow.DbCode)
	require.False(t, db.Migrator().HasColumn("t_db_sql_exec", "db_id"))

	// 迁移任务：mode=1 双端回填；mode=2 target 允许空；旧 id 列删除
	var tasks []struct {
		Mode         int    `gorm:"column:mode"`
		SrcDbCode    string `gorm:"column:src_db_code"`
		TargetDbCode string `gorm:"column:target_db_code"`
	}
	require.NoError(t, db.Table("t_db_transfer_task").Order("id ASC").Find(&tasks).Error)
	require.Equal(t, "db_a", tasks[0].SrcDbCode)
	require.Equal(t, "db_b", tasks[0].TargetDbCode)
	require.Equal(t, "", tasks[1].TargetDbCode)
	require.False(t, db.Migrator().HasColumn("t_db_transfer_task", "src_db_id"))
	require.False(t, db.Migrator().HasColumn("t_db_transfer_task", "target_db_id"))

	// 告警事件：正常映射，孤儿为空
	var events []struct {
		ResourceCode string `gorm:"column:resource_code"`
	}
	require.NoError(t, db.Table("t_alert_event").Order("id ASC").Find(&events).Error)
	require.Equal(t, "m1", events[0].ResourceCode)
	require.Equal(t, "", events[1].ResourceCode)
	require.False(t, db.Migrator().HasColumn("t_alert_event", "resource_id"))

	// 告警规则 scope_value 改写为 code
	var rule struct {
		ScopeValue string `gorm:"column:scope_value"`
	}
	require.NoError(t, db.Table("t_alert_rule").First(&rule).Error)
	require.Equal(t, "m1", rule.ScopeValue)

	// 标签绑定：machine=1 与 redis=1 同 label 不冲突；非资源目标保留十进制 id；旧列删除、新唯一索引存在
	var bindings []struct {
		TargetType string `gorm:"column:target_type"`
		TargetCode string `gorm:"column:target_code"`
	}
	require.NoError(t, db.Table("t_label_binding").Order("id ASC").Find(&bindings).Error)
	require.Equal(t, "resource", bindings[0].TargetType)
	require.Equal(t, "m1", bindings[0].TargetCode)
	require.Equal(t, "resource", bindings[1].TargetType)
	require.Equal(t, "r1", bindings[1].TargetCode)
	require.Equal(t, "alert_rule", bindings[2].TargetType)
	require.Equal(t, "1", bindings[2].TargetCode)
	require.False(t, db.Migrator().HasColumn("t_label_binding", "target_id"))
	require.True(t, db.Migrator().HasIndex("t_label_binding", "idx_lb_unique_code"))

	// JSON：trigger match_cond 改写并保留未知键
	var cond string
	require.NoError(t, db.Raw("SELECT match_cond FROM t_aiops_trigger WHERE id = 1").Scan(&cond).Error)
	require.Contains(t, cond, `"resourceCodes":["m1"]`)
	require.Contains(t, cond, `"keep":"x"`)
	require.NotContains(t, cond, "resourceIds")

	// flow biz_form：redis 命令的 id → code
	var bizForm string
	require.NoError(t, db.Raw("SELECT biz_form FROM t_flow_procinst WHERE id = 1").Scan(&bizForm).Error)
	require.Contains(t, bizForm, `"code":"r1"`)
	require.Contains(t, bizForm, `"other":"keep"`)
	require.NotContains(t, bizForm, `"id"`)

	// task instructionSegments：id → code 且保留其他键
	var extra string
	require.NoError(t, db.Raw("SELECT extra FROM t_aiops_task WHERE id = 1").Scan(&extra).Error)
	require.Contains(t, extra, `"code":"m1"`)
	require.Contains(t, extra, `"other":"k"`)
	require.NotContains(t, extra, `"id"`)

	// 提案 params：machineId/dbId → machineCode/dbCode，保留其他参数
	var params string
	require.NoError(t, db.Raw("SELECT params FROM t_aiops_proposal WHERE id = 1").Scan(&params).Error)
	require.Contains(t, params, `"machineCode":"m1"`)
	require.Contains(t, params, `"dbCode":"db_b"`)
	require.Contains(t, params, `"keep":"k"`)
	require.NotContains(t, params, `"machineId"`)
	require.NotContains(t, params, `"dbId"`)

	// 已存在新键：一致才删旧键，不一致保留两者原样（不覆盖已有新键）
	var sameParams, conflictParams string
	require.NoError(t, db.Raw("SELECT params FROM t_aiops_proposal WHERE id = 2").Scan(&sameParams).Error)
	require.Contains(t, sameParams, `"machineCode":"m1"`)
	require.NotContains(t, sameParams, `"machineId"`)
	require.NoError(t, db.Raw("SELECT params FROM t_aiops_proposal WHERE id = 3").Scan(&conflictParams).Error)
	require.Contains(t, conflictParams, `"machineCode":"other"`)
	require.Contains(t, conflictParams, `"machineId":1`)

	// 旧表已删除（步骤 6）
	for _, table := range []string{"t_machine", "t_db_instance", "t_redis", "t_mongo", "t_es_instance", "t_container", "t_kafka", "t_milvus"} {
		require.False(t, db.Migrator().HasTable(table), "legacy table %s should be dropped", table)
	}
}

func TestAlertRuleUnresolvableFailsClosed(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, db.Exec(`CREATE TABLE t_alert_rule (id INTEGER PRIMARY KEY AUTOINCREMENT, resource_type INTEGER NOT NULL, scope_type INTEGER NOT NULL, scope_value TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_alert_rule (id, resource_type, scope_type, scope_value) VALUES (1, 1, 1, '999')`).Error)
	err := migtest.NewChainMigrator(db, Migrations()).Migrate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "alert rule 1")
	// 失败时不应删除旧表
	require.True(t, db.Migrator().HasTable("t_machine"))
}

func TestResourcePermissionsMigration(t *testing.T) {
	db := setupLegacyDB(t)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (id INTEGER PRIMARY KEY AUTOINCREMENT, pid INTEGER, ui_path TEXT, type INTEGER, status INTEGER, name TEXT, code TEXT, weight INTEGER, meta TEXT, creator_id INTEGER, creator TEXT, modifier_id INTEGER, modifier TEXT, create_time DATETIME, update_time DATETIME, is_deleted INTEGER, delete_time DATETIME)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (role_id INTEGER NOT NULL, resource_id INTEGER NOT NULL, creator_id INTEGER, creator TEXT, create_time DATETIME, is_deleted INTEGER, delete_time DATETIME)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, is_deleted) VALUES (100, 0, '', 'machine:update', 0), (101, 0, 'MR1/', '/my-resource', 0), (102, 0, 'Tag1/', '/tag', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (role_id, resource_id, is_deleted) VALUES (2, 100, 0), (3, 100, 0)`).Error)

	ms := Migrations()
	require.NoError(t, ms[4].Migrate(db))

	// 不新增资源管理菜单：资源维护入口保持在资源-资源树各类型页签
	var manageCnt int64
	db.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", "/resource-manage").Count(&manageCnt)
	require.Zero(t, manageCnt)
	// 属性管理菜单挂在「资源」目录（/tag）下
	var attrMenu struct {
		Pid  int64  `gorm:"column:pid"`
		Code string `gorm:"column:code"`
		Meta string `gorm:"column:meta"`
	}
	require.NoError(t, db.Table("t_sys_resource").Where("name = ? AND is_deleted = 0", "menu.resourceAttrManage").First(&attrMenu).Error)
	require.Equal(t, int64(102), attrMenu.Pid)
	require.Equal(t, "/resource-attr", attrMenu.Code)
	require.Contains(t, attrMenu.Meta, `"routeName":"ResourceAttrManage"`)
	// 属性管理查看权限码 resource:attr:base 作为按钮存在并授予 COMMON 角色
	var attrBaseId int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:attr:base").Pluck("id", &attrBaseId).Error)
	require.NotZero(t, attrBaseId)
	var role1AttrBase int64
	db.Table("t_sys_role_resource").Where("role_id = 1 AND resource_id = ? AND is_deleted = 0", attrBaseId).Count(&role1AttrBase)
	require.Equal(t, int64(1), role1AttrBase)
	// 资源写按钮挂在「我的资源」菜单下
	var saveId, savePid int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:machine:save").Select("id").Scan(&saveId).Error)
	require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:machine:save").Select("pid").Scan(&savePid).Error)
	require.NotZero(t, saveId)
	require.Equal(t, int64(101), savePid)
	// 拥有旧 machine:update 的角色获得 resource:machine:save
	var role2 int64
	db.Table("t_sys_role_resource").Where("role_id = 2 AND resource_id = ? AND is_deleted = 0", saveId).Count(&role2)
	require.Equal(t, int64(1), role2)
	var role3 int64
	db.Table("t_sys_role_resource").Where("role_id = 3 AND resource_id = ? AND is_deleted = 0", saveId).Count(&role3)
	require.Equal(t, int64(1), role3)
	// 未拥有旧删除码的角色不获得 resource:machine:del
	var delId int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:machine:del").Pluck("id", &delId).Error)
	var role2Del int64
	db.Table("t_sys_role_resource").Where("role_id = 2 AND resource_id = ? AND is_deleted = 0", delId).Count(&role2Del)
	require.Zero(t, role2Del)
	// 属性定义写权限授予拥有旧资源写码的角色
	var attrSaveId int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:attr:save").Pluck("id", &attrSaveId).Error)
	var role2AttrSave int64
	db.Table("t_sys_role_resource").Where("role_id = 2 AND resource_id = ? AND is_deleted = 0", attrSaveId).Count(&role2AttrSave)
	require.Equal(t, int64(1), role2AttrSave)
	// 幂等重跑不重复创建
	require.NoError(t, ms[4].Migrate(db))
	var total int64
	db.Table("t_sys_resource").Where("code LIKE 'resource:%'").Count(&total)
	require.Equal(t, int64(16+3), total)
	var attrMenuCnt int64
	db.Table("t_sys_resource").Where("name = ? AND is_deleted = 0", "menu.resourceAttrManage").Count(&attrMenuCnt)
	require.Equal(t, int64(1), attrMenuCnt)
	// 哨兵存在性必须含软删行：管理员删掉 resource:attr:base 后重放迁移，不得再插一套重复菜单/按钮
	require.NoError(t, db.Exec("UPDATE t_sys_resource SET is_deleted = 1 WHERE code = ?", "resource:attr:base").Error)
	require.NoError(t, ms[4].Migrate(db))
	var totalAfterSoftDelete int64
	db.Table("t_sys_resource").Where("code LIKE 'resource:%'").Count(&totalAfterSoftDelete)
	require.Equal(t, int64(16+3), totalAfterSoftDelete)
	var attrMenuCntAfter int64
	db.Table("t_sys_resource").Where("name = ? AND is_deleted = 0", "menu.resourceAttrManage").Count(&attrMenuCntAfter)
	require.Equal(t, int64(1), attrMenuCntAfter)
}
func TestResourcePermissionsPrefersTypeAnchor(t *testing.T) {
	db := setupLegacyDB(t)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (id INTEGER PRIMARY KEY AUTOINCREMENT, pid INTEGER, ui_path TEXT, type INTEGER, status INTEGER, name TEXT, code TEXT, weight INTEGER, meta TEXT, creator_id INTEGER, creator TEXT, modifier_id INTEGER, modifier TEXT, create_time DATETIME, update_time DATETIME, is_deleted INTEGER, delete_time DATETIME)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (role_id INTEGER NOT NULL, resource_id INTEGER NOT NULL, creator_id INTEGER, creator TEXT, create_time DATETIME, is_deleted INTEGER, delete_time DATETIME)`).Error)
	// 101「我的资源」 / 102「资源」目录 / 103 类型分组节点 machine:base
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, code, is_deleted) VALUES
		(101, 0, 'MR1/', '/my-resource', 0),
		(102, 0, 'Tag1/', '/tag', 0),
		(103, 101, 'MR1/machine:base/', 'machine:base', 0)`).Error)

	ms := Migrations()
	require.NoError(t, ms[4].Migrate(db))

	var savePid int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = ?", "resource:machine:save").Select("pid").Scan(&savePid).Error)
	require.Equal(t, int64(103), savePid, "分组锚点存在时按钮应直接挂到锚点下")
}

func TestLabelBindingDedupesSoftDeletedDuplicates(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, db.Exec(`CREATE TABLE t_label_binding (id INTEGER PRIMARY KEY AUTOINCREMENT, is_deleted INTEGER NOT NULL DEFAULT 0, label_id INTEGER NOT NULL, target_type TEXT NOT NULL, target_id INTEGER NOT NULL, target_code TEXT NOT NULL DEFAULT '')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_label_binding (id, is_deleted, label_id, target_type, target_id) VALUES
		(1, 0, 1, 'alert_silence', 10),
		(2, 1, 1, 'alert_silence', 10),
		(3, 1, 1, 'alert_silence', 11),
		(4, 1, 1, 'alert_silence', 11),
		(5, 0, 1, 'alert_silence', 12)`).Error)

	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	var ids []uint64
	require.NoError(t, db.Table("t_label_binding").Order("id ASC").Pluck("id", &ids).Error)
	require.ElementsMatch(t, []uint64{1, 3, 5}, ids, "alive row kept, duplicate soft-deleted rows collapsed")
	require.True(t, db.Migrator().HasIndex("t_label_binding", "idx_lb_unique_code"))
}

func TestLabelBindingAliveConflictFailsClosed(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, db.Exec(`CREATE TABLE t_label_binding (id INTEGER PRIMARY KEY AUTOINCREMENT, is_deleted INTEGER NOT NULL DEFAULT 0, label_id INTEGER NOT NULL, target_type TEXT NOT NULL, target_id INTEGER NOT NULL, target_code TEXT NOT NULL DEFAULT '')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_label_binding (id, is_deleted, label_id, target_type, target_id) VALUES (1, 0, 1, 'alert_silence', 10), (2, 0, 1, 'alert_silence', 10)`).Error)

	err := migtest.NewChainMigrator(db, Migrations()).Migrate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "label binding conflict after migration")
	require.True(t, db.Migrator().HasTable("t_machine"), "failed migration must not drop legacy tables")
}

// db_name 非空但 db_code 为空时必须失败关闭：不能用 db_name 匹配 t_db.name 冒充物理库名
// （v1.12.5 已确立语义：物理库名只能按实例的库名访问配置解析）。
func TestMaskColumnUnresolvedDbCodeFailsClosed(t *testing.T) {
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_mask_column (id INTEGER PRIMARY KEY AUTOINCREMENT, instance_id INTEGER NOT NULL, db_code TEXT NOT NULL DEFAULT '', db_name TEXT NOT NULL DEFAULT '')`).Error)
	// 这里 db_name='a' 与 t_db.name 相同：若按 db_name 匹配 t_db.name 回填会把 db_a 错当成该行物理库
	require.NoError(t, db.Exec(`INSERT INTO t_db_mask_column (id, instance_id, db_code, db_name) VALUES (1, 1, '', 'a')`).Error)
	err := migrateMaskColumn(db)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unresolved db_code")
	require.True(t, db.Migrator().HasColumn("t_db_mask_column", "instance_id"), "失败关闭时不得删旧列")
}
