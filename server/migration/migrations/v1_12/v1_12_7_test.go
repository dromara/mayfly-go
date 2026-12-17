package v112

import (
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"

	"github.com/glebarez/sqlite"
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func v1127Migration(t *testing.T, id string) *gormigrate.Migration {
	t.Helper()
	for _, migration := range v1127() {
		if migration.ID == id {
			return migration
		}
	}
	t.Fatalf("迁移不存在: %s", id)
	return nil
}

func TestV1127MigrationIdsAreUniqueAndPrefixed(t *testing.T) {
	seen := make(map[string]struct{})
	for _, migration := range v1127() {
		require.NotEmpty(t, migration.ID)
		require.Contains(t, migration.ID, "v1.12.7-", "批次内迁移 ID 前缀必须与版本一致")
		_, dup := seen[migration.ID]
		require.False(t, dup, "迁移 ID 重复: %s", migration.ID)
		seen[migration.ID] = struct{}{}
	}
}

// createLegacyAclTables 按**真实列结构**建两张旧 ACL 表。
//
// 表级有 effect、没有 column_name；列级有 column_name、没有 effect。
// 迁移若用同一个行结构体读两张表，GORM 会把不存在的列也发进 SELECT 而报 Unknown column，
// 升级直接失败——本函数按真实列建表就是那道回归锁。
func createLegacyAclTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE TABLE t_db (
		id integer PRIMARY KEY, code text, is_deleted integer default 0
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_table_acl (
		id integer PRIMARY KEY AUTOINCREMENT, db_id integer, table_name text, effect integer,
		role_ids text, remark text, is_deleted integer default 0
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_db_column_acl (
		id integer PRIMARY KEY AUTOINCREMENT, db_id integer, table_name text, column_name text,
		role_ids text, remark text, is_deleted integer default 0
	)`).Error)
}

func TestV1127AccessResourcePolicyCreatesTableWithFilterColumn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)

	migration := v1127Migration(t, "v1.12.7-access-resource-policy")
	require.NoError(t, migration.Migrate(db))
	require.NoError(t, migration.Migrate(db), "重复执行必须幂等")

	require.True(t, db.Migrator().HasTable("t_resource_policy"))
	require.True(t, db.Migrator().HasColumn("t_resource_policy", "filter"), "行级谓词列随建表一次到位")

	var count int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM t_resource_policy`).Scan(&count).Error)
	require.Zero(t, count, "迁移不得预置任何策略：预置会在升级瞬间改变存量环境的授权面")
}

func TestV1127UnifyDbAclIntoAccessPolicy(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createLegacyAclTables(t, db)
	require.NoError(t, v1127Migration(t, "v1.12.7-access-resource-policy").Migrate(db))

	require.NoError(t, db.Exec(`INSERT INTO t_db (id, code, is_deleted) VALUES (1, 'DBCODE1', 0), (2, 'DBCODE2', 0)`).Error)
	// 表级：deny / allow / 角色主体 / 软删行（不该搬）
	require.NoError(t, db.Exec(`INSERT INTO t_db_table_acl (db_id, table_name, effect, role_ids, remark, is_deleted) VALUES
		(1, 'PUBLIC.T_ORDER', 1, '[]', '保护订单表', 0),
		(1, 't_pay', 2, '[2,3]', '白名单', 0),
		(1, 't_gone', 1, '[]', '已软删', 1),
		(999, 't_orphan', 1, '[]', '库不存在', 0)`).Error)
	// 列级：只有 deny
	require.NoError(t, db.Exec(`INSERT INTO t_db_column_acl (db_id, table_name, column_name, role_ids, remark, is_deleted) VALUES
		(1, 't_order', 'PHONE', '[]', '手机号', 0)`).Error)

	migration := v1127Migration(t, "v1.12.7-db-acl-into-access-policy")
	require.NoError(t, migration.Migrate(db), "两张列不同构的表必须都能读出来")

	type policyRow struct {
		ScopeRef    string
		ObjectKind  string
		Pattern     string
		Effect      string
		SubjectType string
		SubjectIds  string
		Remark      string
	}
	var rows []policyRow
	require.NoError(t, db.Raw(`SELECT scope_ref, object_kind, pattern, effect, subject_type, COALESCE(subject_ids,'') AS subject_ids, remark
		FROM t_resource_policy ORDER BY object_kind, pattern`).Scan(&rows).Error)
	require.Equal(t, []policyRow{
		{ScopeRef: "DBCODE1", ObjectKind: "db.column", Pattern: `{"column":"phone","table":"t_order"}`, Effect: "deny", SubjectType: "all", SubjectIds: "", Remark: "手机号"},
		{ScopeRef: "DBCODE1", ObjectKind: "db.table", Pattern: `{"table":"t_order"}`, Effect: "deny", SubjectType: "all", SubjectIds: "", Remark: "保护订单表"},
		{ScopeRef: "DBCODE1", ObjectKind: "db.table", Pattern: `{"table":"t_pay"}`, Effect: "allow", SubjectType: "role", SubjectIds: "[2,3]", Remark: "白名单"},
	}, rows, "软删行与库不存在的行不得搬迁；模式按数据面口径归一化后以结构化 JSON 写入")

	require.False(t, db.Migrator().HasTable("t_db_table_acl"), "搬迁完成必须删除旧表：规则不留第二份存储")
	require.False(t, db.Migrator().HasTable("t_db_column_acl"))
	require.NoError(t, migration.Migrate(db), "旧表已删后重跑必须直接跳过")
}

// 早期 v1.12.7 开发库可能已跑过建表迁移（策略表缺分组/状态列）：
// db ACL 搬迁写入带分组列，必须在搬迁前补齐表结构，否则启动升级直接失败。
func TestV1127UnifyDbAclWorksOnEarlierSchema(t *testing.T) {
	db := newScopeGroupDb(t)
	createLegacyPolicyTable(t, db)
	createLegacyAclTables(t, db)

	require.NoError(t, db.Exec(`INSERT INTO t_db (id, code, is_deleted) VALUES (1, 'DBCODE1', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_table_acl (db_id, table_name, effect, role_ids, remark, is_deleted) VALUES
		(1, 't_order', 1, '[]', '早期库保护', 0)`).Error)

	require.NoError(t, v1127Migration(t, "v1.12.7-db-acl-into-access-policy").Migrate(db))
	require.NoError(t, v1127Migration(t, "v1.12.7-policy-scope-group").Migrate(db))
	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-status").Migrate(db))

	var record accessentity.PolicyRecord
	require.NoError(t, db.Where("object_kind = ?", "db.table").First(&record).Error)
	require.Equal(t, "DBCODE1", record.ScopeRef)
	require.Equal(t, accessentity.EffectDeny, record.Effect)
	require.NotEmpty(t, record.ScopeGroup)
	require.EqualValues(t, 1, record.ScopeHead)
	require.Equal(t, accessentity.PolicyStatusEnabled, record.Status)
}

// 已存在的同模式策略不得重复插入：无脑插会让同一张表出现多条等价规则，
// 冲突裁决的结果从此取决于 id 顺序。
func TestV1127UnifySkipsAlreadyMigratedPolicy(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createLegacyAclTables(t, db)
	require.NoError(t, v1127Migration(t, "v1.12.7-access-resource-policy").Migrate(db))

	require.NoError(t, db.Exec(`INSERT INTO t_db (id, code, is_deleted) VALUES (1, 'DBCODE1', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_table_acl (db_id, table_name, effect, role_ids, remark, is_deleted) VALUES
		(1, 't_order', 1, '[]', '旧规则', 0)`).Error)
	existing := &accessentity.PolicyRecord{
		ScopeType:   22,
		ScopeRef:    "DBCODE1",
		ObjectKind:  "db.table",
		Pattern:     accessentity.PatternFields{"table": "t_order"},
		Matcher:     accessentity.MatchExact,
		SubjectType: string(accessentity.SubjectAll),
		Effect:      accessentity.EffectDeny,
		Remark:      "已存在的规则",
	}
	existing.FillBaseInfo(nil)
	require.NoError(t, db.Create(existing).Error)

	require.NoError(t, v1127Migration(t, "v1.12.7-db-acl-into-access-policy").Migrate(db))

	var rows []struct {
		Remark string
	}
	require.NoError(t, db.Raw(`SELECT remark FROM t_resource_policy WHERE pattern = '{"table":"t_order"}'`).Scan(&rows).Error)
	require.Equal(t, []struct{ Remark string }{{Remark: "已存在的规则"}}, rows, "同模式策略已存在时不得覆盖或重复插入")
}

// 同模式但效果/主体不同的策略不得被去重吞掉：存量可能同时存在 deny(all) 与 allow(role)。
func TestV1127UnifyKeepsDistinctEffectAndSubject(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createLegacyAclTables(t, db)
	require.NoError(t, v1127Migration(t, "v1.12.7-access-resource-policy").Migrate(db))

	require.NoError(t, db.Exec(`INSERT INTO t_db (id, code, is_deleted) VALUES (1, 'DBCODE1', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_table_acl (db_id, table_name, effect, role_ids, remark, is_deleted) VALUES
		(1, 't_order', 1, '[]', '全员禁止', 0),
		(1, 't_order', 2, '[2,3]', '角色白名单', 0)`).Error)

	require.NoError(t, v1127Migration(t, "v1.12.7-db-acl-into-access-policy").Migrate(db))

	var count int64
	require.NoError(t, db.Table("t_resource_policy").
		Where("object_kind = ? AND pattern = ?", "db.table", `{"table":"t_order"}`).
		Count(&count).Error)
	require.EqualValues(t, 2, count, "同模式不同效果/主体的策略必须各自保留")
}

func TestV1127UnifySkipsWhenLegacyTablesAbsent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, v1127Migration(t, "v1.12.7-access-resource-policy").Migrate(db))

	require.NoError(t, v1127Migration(t, "v1.12.7-db-acl-into-access-policy").Migrate(db), "新装库没有旧 ACL 表，必须直接跳过")
}

// 主体清单脏数据不得把白名单扩成全员：allow 行跳过（fail-closed），
// deny 行按全员拒绝迁移（宁严勿松）；标识符剥离与数据面保持同一口径。
func TestV1127UnifyMalformedRoleIdsFailClosed(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createLegacyAclTables(t, db)
	require.NoError(t, v1127Migration(t, "v1.12.7-access-resource-policy").Migrate(db))

	require.NoError(t, db.Exec(`INSERT INTO t_db (id, code, is_deleted) VALUES (1, 'DBCODE1', 0)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_db_table_acl (db_id, table_name, effect, role_ids, remark, is_deleted) VALUES
		(1, '''PUBLIC''.''T_ORDER''', 1, 'not-json', '坏主体deny', 0),
		(1, 't_allow_bad', 2, 'not-json', '坏主体allow', 0)`).Error)
	require.NoError(t, db.Exec("INSERT INTO t_db_column_acl (db_id, table_name, column_name, role_ids, remark, is_deleted) VALUES\n\t\t(1, '`t_order`', '''PHONE''', 'not-json', '坏主体列规则', 0)").Error)

	require.NoError(t, v1127Migration(t, "v1.12.7-db-acl-into-access-policy").Migrate(db))

	type policyRow struct {
		ObjectKind  string
		Pattern     string
		Effect      string
		SubjectType string
		Remark      string
	}
	var rows []policyRow
	require.NoError(t, db.Raw(`SELECT object_kind, pattern, effect, subject_type, remark
		FROM t_resource_policy ORDER BY object_kind, pattern`).Scan(&rows).Error)
	require.Equal(t, []policyRow{
		{ObjectKind: "db.column", Pattern: `{"column":"phone","table":"t_order"}`, Effect: "deny", SubjectType: "all", Remark: "坏主体列规则"},
		{ObjectKind: "db.table", Pattern: `{"table":"t_order"}`, Effect: "deny", SubjectType: "all", Remark: "坏主体deny"},
	}, rows, "坏主体 allow 行不得扩大成全员放行；deny 行按全员拒绝迁移；单引号标识符与数据面同样剥离")
}
