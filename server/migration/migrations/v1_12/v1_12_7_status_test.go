package v112

// v1.12.7-access-policy-status：策略表加启用/禁用列，并把「未指定」(0) 回填成显式启用。
//
// 迁移必须自己补列，不能指望同批首条迁移的 AutoMigrate：gormigrate 按 ID 记账，已经跑过建表
// 迁移的存量库不会再跑一次 AutoMigrate，缺列会让升级后的每一条策略查询直接报错。

import (
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"

	"github.com/stretchr/testify/require"
)

func TestV1127PolicyStatusAddsColumnAndBackfills(t *testing.T) {
	db := newScopeGroupDb(t)
	createLegacyPolicyTable(t, db)
	// 先跑分组迁移，得到「升级前最后一版」的表形态（有组列、无状态列）
	require.NoError(t, v1127Migration(t, "v1.12.7-policy-scope-group").Migrate(db))

	require.NoError(t, db.Exec(`INSERT INTO t_resource_policy (id, is_deleted, scope_type, scope_ref, scope_group, scope_head, object_kind, pattern, subject_type, effect) VALUES
		(41, 0, 1, 'default/1|m1/', 'gs1', 1, 'machine.command', 'rm', 'all', 'deny'),
		(42, 0, 1, 'default/1|m1/5|c1/', 'gs1', 0, 'machine.command', 'rm', 'all', 'deny'),
		(43, 0, 2, 'db1', 'gs2', 1, 'db.table', 't_order', 'all', 'allow')`).Error)

	migration := v1127Migration(t, "v1.12.7-access-policy-status")
	require.NoError(t, migration.Migrate(db))

	require.True(t, db.Migrator().HasColumn(&accessentity.PolicyRecord{}, "Status"), "缺列会让升级后的策略查询全部报错")

	// 本用例只跑状态迁移，pattern 还是迁移前的扁平串：按原始列读取，不经过 PatternFields 的 JSON 反序列化
	type statusRow struct {
		Id     uint64
		Status int8
	}
	load := func() []statusRow {
		var rows []statusRow
		require.NoError(t, db.Table("t_resource_policy").Select("id", "status").Order("id").Scan(&rows).Error)
		return rows
	}
	records := load()
	require.Len(t, records, 3)
	for _, record := range records {
		require.Equal(t, accessentity.PolicyStatusEnabled, record.Status, "升级不得改变任何一条规则的生效状态：%d", record.Id)
	}
	require.Equal(t, records[0].Status, records[1].Status, "同组两行必须同一个状态：整组状态是「一条规则」的属性")

	// 列自带默认值：迁移后新写入的行（数据面直接 INSERT 不填状态）也不会落成 0
	require.NoError(t, db.Exec(`INSERT INTO t_resource_policy (id, is_deleted, scope_type, scope_ref, scope_group, scope_head, object_kind, pattern, subject_type, effect) VALUES
		(44, 0, 1, 'default/1|m9/', 'gs3', 1, 'machine.command', 'shutdown', 'all', 'deny')`).Error)
	var freshStatus int8
	require.NoError(t, db.Table("t_resource_policy").Select("status").Where("id = ?", 44).Scan(&freshStatus).Error)
	require.Equal(t, accessentity.PolicyStatusEnabled, freshStatus)

	// 幂等：重跑不报错，也不得把已显式禁用的行改回启用
	require.NoError(t, db.Table("t_resource_policy").Where("id = ?", 43).
		Update("status", accessentity.PolicyStatusDisabled).Error)
	// 补一列默认值兜不住的行：显式落成「未指定」(0) 的历史行只能靠回填就回到启用，
	// 否则它一边参与裁决（读成启用），一边在状态列里是空白
	require.NoError(t, db.Table("t_resource_policy").Where("id = ?", 41).Update("status", 0).Error)
	require.NoError(t, migration.Migrate(db))
	after := load()
	require.Equal(t, accessentity.PolicyStatusDisabled, after[2].Status, "回填只处理未指定(0)的行")
	require.Equal(t, accessentity.PolicyStatusEnabled, after[0].Status, "零值行必须被回填成启用")
	require.Equal(t, accessentity.PolicyStatusEnabled, after[3].Status)
}

// 新装库由本批首条迁移的 AutoMigrate 建表（已带 status 列）：状态迁移重跑必须无副作用
func TestV1127PolicyStatusSkipsOnFreshInstall(t *testing.T) {
	db := newScopeGroupDb(t)
	require.NoError(t, db.AutoMigrate(&accessentity.PolicyRecord{}))
	require.True(t, db.Migrator().HasColumn(&accessentity.PolicyRecord{}, "Status"))

	// 新装库里已经配好一条被停用的规则（走实体写入，审计列由基座补齐）
	disabled := &accessentity.PolicyRecord{
		ScopeType: 1, ScopeRef: "default/1|m1/", ScopeGroup: "gs9", ScopeHead: 1,
		ObjectKind: "machine.command", Pattern: accessentity.PatternFields{"regex": "rm"}, SubjectType: "all", Effect: accessentity.EffectDeny,
		Status: accessentity.PolicyStatusDisabled,
	}
	disabled.FillBaseInfo(nil)
	require.NoError(t, db.Create(disabled).Error)

	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-status").Migrate(db))

	var record accessentity.PolicyRecord
	require.NoError(t, db.Model(&accessentity.PolicyRecord{}).Where("scope_group = ?", "gs9").First(&record).Error)
	require.Equal(t, accessentity.PolicyStatusDisabled, record.Status, "已有列的库只回填零值行，不碰已配好的状态")
}
