package v112

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// v1.12.7-policy-pattern-json：对象名模式从扁平字符串升级为结构化 JSON。
//
// 迁移跑在资源模块注册种类之前（starter 先迁移后 InitIoc），所以拆分规则必须是
// 本批历史形态的固定快照、不能依赖注册表 codec。本用例同时钉住三件事：
//   - 每种已知历史种类按自己的字段构成拆成 JSON（db.column 无表名时只剩 column）；
//   - 已是合法 JSON 对象的行与空模式原样保留（幂等）；
//   - 重跑不改变任何一行。
func TestV1127PolicyPatternJSONConversion(t *testing.T) {
	db := newScopeGroupDb(t)
	require.NoError(t, db.Exec(`CREATE TABLE t_resource_policy (
		id bigint PRIMARY KEY, is_deleted integer default 0,
		object_kind text not null, pattern varchar(255) not null
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_resource_policy (id, object_kind, pattern) VALUES
		(1, 'db.table', 't_order'),
		(2, 'db.row', 't_pay'),
		(3, 'db.column', 't_order.phone'),
		(4, 'db.column', 'phone'),
		(5, 'mongo.collection', 'app.users'),
		(6, 'mongo.collection', 'users'),
		(7, 'machine.command', 'rm\s+-rf'),
		(8, 'legacy.custom', 'foo'),
		(9, 'db.table', '{"table":"already_json"}'),
		(10, 'db.table', '  '),
		(11, 'db.column', 'schema.t_order.phone'),
		(12, 'mongo.collection', 'app.events.2024'),
		(13, 'db.table', '{}')
	`).Error)

	migration := v1127Migration(t, "v1.12.7-policy-pattern-json")
	require.NoError(t, migration.Migrate(db))
	require.NoError(t, migration.Migrate(db), "重跑必须幂等")

	var rows []struct {
		Id      uint64
		Pattern string
	}
	require.NoError(t, db.Table("t_resource_policy").Select("id", "pattern").Order("id").Scan(&rows).Error)
	got := make(map[uint64]string, len(rows))
	for _, row := range rows {
		got[row.Id] = row.Pattern
	}
	require.Equal(t, map[uint64]string{
		1:  `{"table":"t_order"}`,
		2:  `{"table":"t_pay"}`,
		3:  `{"column":"phone","table":"t_order"}`,
		4:  `{"column":"phone"}`,
		5:  `{"collection":"users","database":"app"}`,
		6:  `{"collection":"users"}`,
		7:  `{"regex":"rm\\s+-rf"}`,
		8:  `{"value":"foo"}`,
		9:  `{"table":"already_json"}`,
		10: `  `,
		11: `{"column":"phone","table":"schema.t_order"}`,
		12: `{"collection":"events.2024","database":"app"}`,
		13: `{}`,
	}, got, "旧串按种类拆成结构化 JSON；已是 JSON 对象（含空对象）与空模式保持原样；Mongo 集合名含点按首点拆库")
}

// 新装库在迁移执行时还没有策略表（或已由前序迁移建好）：两种情形都不得报错。
func TestV1127PolicyPatternJSONSkipsWhenTableAbsent(t *testing.T) {
	db := newScopeGroupDb(t)
	require.NoError(t, v1127Migration(t, "v1.12.7-policy-pattern-json").Migrate(db))
}
