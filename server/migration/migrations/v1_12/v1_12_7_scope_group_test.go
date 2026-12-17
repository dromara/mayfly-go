package v112

import (
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// v1.12.7-policy-scope-group：一条规则要能挂多个资源节点，存储拆行后靠分组与代表行聚合。
// 迁移必须同时做两件事——加列、将历史记录回填成各自一组并保证每组有代表行。

func newScopeGroupDb(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	return db
}

// createLegacyPolicyTable 建一张「升级前」的策略表：没有分组与代表行两列。
// 用 AutoMigrate 建表会直接带上新列，测不到加列这一步。
func createLegacyPolicyTable(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE TABLE t_resource_policy (
		id integer PRIMARY KEY AUTOINCREMENT, is_deleted integer default 0, delete_time datetime,
		create_time datetime, creator_id integer, creator text,
		update_time datetime, modifier_id integer, modifier text,
		scope_type integer not null default 0, scope_ref text not null,
		object_kind text not null, pattern text not null, filter text, matcher text,
		subject_type text not null, subject_ids text, actions text, effect text not null, remark text
	)`).Error)
}

func TestV1127PolicyScopeGroupAddsColumnsAndBackfills(t *testing.T) {
	db := newScopeGroupDb(t)
	createLegacyPolicyTable(t, db)

	// 两条历史记录：一条挂在库上、一条挂在实例上，都属于「只挂一个节点」的旧形态
	require.NoError(t, db.Exec(`INSERT INTO t_resource_policy (id, is_deleted, scope_type, scope_ref, object_kind, pattern, subject_type, effect)
		VALUES (11, 0, 2, 'default/2|inst/', 'db.table', 't_order', 'all', 'allow'),
		(12, 0, 2, 'default/2|inst/22|db1/', 'db.column', 't_order.phone', 'all', 'allow')`).Error)

	migration := v1127Migration(t, "v1.12.7-policy-scope-group")
	require.NoError(t, migration.Migrate(db))

	require.True(t, db.Migrator().HasColumn(&accessentity.PolicyRecord{}, "ScopeGroup"))
	require.True(t, db.Migrator().HasColumn(&accessentity.PolicyRecord{}, "ScopeHead"))

	// 本用例只跑分组迁移，pattern 还是迁移前的扁平串：只读分组相关列（不经过 PatternFields 的 JSON 反序列化）
	type groupRow struct {
		Id         uint64
		ScopeGroup string
		ScopeHead  int8
	}
	load := func() []groupRow {
		var rows []groupRow
		require.NoError(t, db.Table("t_resource_policy").Select("id", "scope_group", "scope_head").Order("id").Scan(&rows).Error)
		return rows
	}
	records := load()
	require.Len(t, records, 2)
	// 各自成一组：并成一组会让两条互不相干的规则在列表里显示成一条挂两个节点
	require.NotEmpty(t, records[0].ScopeGroup)
	require.NotEqual(t, records[0].ScopeGroup, records[1].ScopeGroup)
	// 每组必须有代表行，否则按规则分页的列表看不见它
	require.EqualValues(t, 1, records[0].ScopeHead)
	require.EqualValues(t, 1, records[1].ScopeHead)

	// 幂等：重跑不报错也不改已回填的值
	require.NoError(t, migration.Migrate(db))
	again := load()
	require.Equal(t, records[0].ScopeGroup, again[0].ScopeGroup)
	require.EqualValues(t, 1, again[0].ScopeHead)
	require.EqualValues(t, 1, again[1].ScopeHead)
}

// 同批的数据搬迁迁移是幂等的，重跑时部分行会因「已存在」跳过插入，可能留下整组无代表行
// 或一组多代表行；本迁移必须把不变式修回来，否则规则会在列表里看不见或出现两次。
func TestV1127PolicyScopeGroupRepairsHeadInvariant(t *testing.T) {
	db := newScopeGroupDb(t)
	createLegacyPolicyTable(t, db)
	require.NoError(t, db.Exec(`ALTER TABLE t_resource_policy ADD COLUMN scope_group text NOT NULL DEFAULT ''`).Error)
	require.NoError(t, db.Exec(`ALTER TABLE t_resource_policy ADD COLUMN scope_head integer NOT NULL DEFAULT 0`).Error)

	// 一组三个节点：代表行被误删（全无 head）；另一组两个 head：同一条规则会在列表里出现两次
	require.NoError(t, db.Exec(`INSERT INTO t_resource_policy (id, is_deleted, scope_type, scope_ref, scope_group, scope_head, object_kind, pattern, subject_type, effect) VALUES
		(21, 0, 1, 'default/1|m1/', 'mc1-0', 0, 'machine.command', 'rm', 'all', 'deny'),
		(22, 0, 1, 'default/1|m1/5|c1/', 'mc1-0', 0, 'machine.command', 'rm', 'all', 'deny'),
		(23, 0, 1, 'default/1|m2/', 'mc1-0', 0, 'machine.command', 'rm', 'all', 'deny'),
		(31, 0, 1, 'default/1|m3/', 'mc2-0', 1, 'machine.command', 'shutdown', 'all', 'deny'),
		(32, 0, 1, 'default/1|m4/', 'mc2-0', 1, 'machine.command', 'shutdown', 'all', 'deny')`).Error)

	migration := v1127Migration(t, "v1.12.7-policy-scope-group")
	require.NoError(t, migration.Migrate(db))

	type row struct {
		Id   uint64
		Grp  string
		Head int8
	}
	var rows []row
	// 别名不能用 group：它是 SQL 保留字（sqlite 直接语法错）
	require.NoError(t, db.Table("t_resource_policy").Select("id", "scope_group as grp", "scope_head as head").Order("id").Find(&rows).Error)

	heads := map[string]int{}
	for _, r := range rows {
		heads[r.Grp] += int(r.Head)
	}
	require.Equal(t, 2, len(heads), "两个分组都要被处理")
	for group, count := range heads {
		require.Equal(t, 1, count, "分组 %s 必须恰好一个代表行", group)
	}
	// 代表行取组内最小 id
	require.EqualValues(t, 21, rows[0].Id)
	require.EqualValues(t, 1, rows[0].Head)
	require.EqualValues(t, 31, rows[3].Id)
	require.EqualValues(t, 1, rows[3].Head)
}
