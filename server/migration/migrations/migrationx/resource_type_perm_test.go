package migrationx

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// openPermDB 建一张最小 t_sys_resource（列与生产一致，够 InsertResource / 复活逻辑使用）
func openPermDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id INTEGER PRIMARY KEY,
		pid INTEGER NOT NULL DEFAULT 0,
		ui_path TEXT,
		type INTEGER NOT NULL DEFAULT 1,
		status INTEGER NOT NULL DEFAULT 1,
		name TEXT,
		code TEXT,
		weight INTEGER NOT NULL DEFAULT 0,
		meta TEXT,
		creator_id INTEGER,
		creator TEXT,
		modifier_id INTEGER,
		modifier TEXT,
		create_time DATETIME,
		update_time DATETIME,
		is_deleted INTEGER NOT NULL DEFAULT 0,
		delete_time DATETIME
	)`).Error)
	return db
}

type permRow struct {
	Id        int64  `gorm:"column:id"`
	Pid       int64  `gorm:"column:pid"`
	UiPath    string `gorm:"column:ui_path"`
	Typ       int8   `gorm:"column:type"`
	Name      string `gorm:"column:name"`
	Code      string `gorm:"column:code"`
	IsDeleted int8   `gorm:"column:is_deleted"`
}

func permRowByCode(t *testing.T, db *gorm.DB, code string) permRow {
	t.Helper()
	var row permRow
	require.NoError(t, db.Table("t_sys_resource").
		Select("id, pid, ui_path, type, name, code, is_deleted").
		Where("code = ?", code).Limit(1).Scan(&row).Error)
	require.NotZero(t, row.Id, "按钮 %s 未写入", code)
	return row
}

func TestEnsureResourceTypePermissionsCreatesAndIsIdempotent(t *testing.T) {
	db := openPermDB(t)
	// 父菜单「我的资源」
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted)
		VALUES (100, 0, 'MyRes/', 1, 1, 'menu.myResource', '/my-resource', 0, 'null', 0)`).Error)

	saveId, delId, err := EnsureResourceTypePermissions(db, "k8s")
	require.NoError(t, err)
	require.Greater(t, saveId, int64(100))
	require.Greater(t, delId, int64(100))
	require.NotEqual(t, saveId, delId)

	save := permRowByCode(t, db, "resource:k8s:save")
	require.Equal(t, int64(100), save.Pid)
	require.Equal(t, "MyRes/resource:k8s:save/", save.UiPath)
	require.Equal(t, int8(2), save.Typ)
	require.Equal(t, "menu.resource.k8s.save", save.Name)
	require.Equal(t, int8(0), save.IsDeleted)

	del := permRowByCode(t, db, "resource:k8s:del")
	require.Equal(t, "menu.resource.k8s.del", del.Name)

	// 幂等：重复执行返回同一对 id，且不产生重复按钮
	saveId2, delId2, err := EnsureResourceTypePermissions(db, "k8s")
	require.NoError(t, err)
	require.Equal(t, saveId, saveId2)
	require.Equal(t, delId, delId2)

	var cnt int64
	require.NoError(t, db.Table("t_sys_resource").Where("code LIKE 'resource:k8s:%'").Count(&cnt).Error)
	require.Equal(t, int64(2), cnt)
}

func TestEnsureResourceTypePermissionsFallsBackToRoot(t *testing.T) {
	db := openPermDB(t)

	saveId, _, err := EnsureResourceTypePermissions(db, "k8s")
	require.NoError(t, err)

	save := permRowByCode(t, db, "resource:k8s:save")
	require.Equal(t, saveId, save.Id)
	require.Equal(t, int64(0), save.Pid)
	require.Equal(t, "resource:k8s:save/", save.UiPath)
}

func TestEnsureResourceTypePermissionsRevivesSoftDeleted(t *testing.T) {
	db := openPermDB(t)
	// 用户曾删掉该按钮：必须复活而不是再插一条（主键唯一性不含 is_deleted，再插会撞 1062）
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted, delete_time)
		VALUES (500, 0, 'Old/', 2, 1, 'menu.resource.k8s.del', 'resource:k8s:del', 0, 'null', 1, NULL)`).Error)

	_, delId, err := EnsureResourceTypePermissions(db, "k8s")
	require.NoError(t, err)
	require.Equal(t, int64(500), delId)

	del := permRowByCode(t, db, "resource:k8s:del")
	require.Equal(t, int8(0), del.IsDeleted)
	require.Equal(t, "menu.resource.k8s.del", del.Name)
}

func TestEnsureResourceTypePermissionsPrefersTypeGroupAnchor(t *testing.T) {
	db := openPermDB(t)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, pid, ui_path, type, status, name, code, weight, meta, is_deleted) VALUES
		(100, 0, 'MyRes/', 1, 1, 'menu.myResource', '/my-resource', 0, 'null', 0),
		(101, 100, 'MyRes/K8sGrp/', 2, 1, 'menu.k8s', 'k8s:base', 1, 'null', 0),
		(102, 100, 'MyRes/Mq/', 2, 1, 'menu.mq', 'mq:base', 1, 'null', 0),
		(103, 102, 'MyRes/Mq/Kafka/', 2, 1, 'menu.mqKafka', 'mq:kafka:base', 1, 'null', 0)`).Error)

	_, _, err := EnsureResourceTypePermissions(db, "k8s")
	require.NoError(t, err)
	save := permRowByCode(t, db, "resource:k8s:save")
	require.Equal(t, int64(101), save.Pid, "存在类型分组节点时必须挂到分组下，而不是平铺在「我的资源」")
	require.Equal(t, "MyRes/K8sGrp/resource:k8s:save/", save.UiPath)

	_, _, err = EnsureResourceTypePermissions(db, "kafka")
	require.NoError(t, err)
	kafkaSave := permRowByCode(t, db, "resource:kafka:save")
	require.Equal(t, int64(103), kafkaSave.Pid, "Kafka 按钮归属历史分组 mq:kafka:base")
	require.Equal(t, "MyRes/Mq/Kafka/resource:kafka:save/", kafkaSave.UiPath)
}

func TestEnsureResourceTypePermissionsRejectsInvalidInput(t *testing.T) {
	db := openPermDB(t)

	_, _, err := EnsureResourceTypePermissions(db, "  ")
	require.Error(t, err, "空类型键必须报错，避免写出 resource::save 这类坏权限码")

	// 缺表必须显式失败：静默跳过会让新资源类型在非管理员角色下完全不可用且无任何信号
	empty, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	_, _, err = EnsureResourceTypePermissions(empty, "k8s")
	require.Error(t, err)
}
