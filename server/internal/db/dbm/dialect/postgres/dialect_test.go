package postgres

import (
	"mayfly-go/internal/db/dbm/dbi"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestSQLGenerator(dbType dbi.DbType) *SQLGenerator {
	// 触发postgres列类型注册（TypeEngine注册包含向dbDataTypes的同步）
	dbi.GetTypeEngine(dbType)
	return &SQLGenerator{
		DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: (&PgsqlDialect{}).Quoter},
		dialect:             &PgsqlDialect{},
		di:                  &dbi.DbInfo{Type: dbType},
	}
}

func TestPostgresGenTableDDL(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)

	table := dbi.Table{TableName: "t_user", TableComment: "用户表"}
	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int8", IsPrimaryKey: true, Nullable: false, ColumnComment: "主键"},
		{ColumnName: "name", DataType: "varchar", CharMaxLength: 50, Nullable: true},
		{ColumnName: "created_at", DataType: "timestamp", AutoIncrement: false, Nullable: true, ColumnDefault: "now()"},
	}

	sqls := gen.GenTableDDL(table, columns, true)
	// [drop, create, 表注释, 列注释]
	assert.Len(t, sqls, 4)
	assert.Equal(t, "DROP TABLE IF EXISTS \"t_user\"", sqls[0])
	assert.Contains(t, sqls[1], "CREATE TABLE \"t_user\" (\n")
	assert.Contains(t, sqls[1], " \"id\" int8 NOT NULL")
	assert.Contains(t, sqls[1], " \"name\" varchar(50)")
	// 日期时间列的 now() 与 CURRENT_TIMESTAMP 等价，归一为标准关键字输出，避免默认值静默丢失
	assert.Contains(t, sqls[1], "DEFAULT CURRENT_TIMESTAMP")
	assert.Contains(t, sqls[1], "PRIMARY KEY (\"id\")")
	assert.Equal(t, "COMMENT ON TABLE \"t_user\" IS '用户表'", sqls[2])
	assert.Equal(t, "COMMENT ON COLUMN \"t_user\".\"id\" IS '主键'", sqls[3])
}

func TestPostgresGenTableDDL_AutoIncrementToSerial(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int4", AutoIncrement: true},
		{ColumnName: "big_id", DataType: "int8", AutoIncrement: true},
		{ColumnName: "small_id", DataType: "int2", AutoIncrement: true},
	}
	sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)
	assert.Contains(t, sqls[0], " \"id\" serial NOT NULL")
	assert.Contains(t, sqls[0], " \"big_id\" bigserial NOT NULL")
	assert.Contains(t, sqls[0], " \"small_id\" smallserial NOT NULL")
}

func TestPostgresGenTableDDL_CommentQuoteEscape(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	columns := []dbi.Column{
		{ColumnName: "name", DataType: "varchar", CharMaxLength: 50, Nullable: true, ColumnComment: "含'单引号'注释"},
	}
	sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)
	assert.Contains(t, sqls[len(sqls)-1], "IS '含''单引号''注释'")
}

// 默认值含单引号时需双写转义，否则 DDL 语法错误或注入
func TestPostgresGenTableDDL_DefaultQuoteEscape(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	columns := []dbi.Column{
		{ColumnName: "status", DataType: "varchar", CharMaxLength: 10, Nullable: true, ColumnDefault: "it's"},
		{ColumnName: "num", DataType: "int8", Nullable: true, ColumnDefault: "0"},
	}
	sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)
	assert.Contains(t, sqls[0], " DEFAULT 'it''s'")
	// 数字默认值不走引号包裹，原样输出
	assert.Contains(t, sqls[0], " DEFAULT 0")
}

// 日期时间类型默认值：无括号函数形式统一写为CURRENT_TIMESTAMP（不带引号），
// 字面量保持带引号（原实现无条件改写会生成非法的 DEFAULT 'CURRENT_TIMESTAMP'）
func TestPostgresGenTableDDL_DateDefault(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	columns := []dbi.Column{
		{ColumnName: "created_at", DataType: "timestamp", Nullable: false, ColumnDefault: "CURRENT_TIMESTAMP"},
		{ColumnName: "updated_at", DataType: "timestamp", Nullable: false, ColumnDefault: "now"},
		// 字面量默认值必须保留引号形式
		{ColumnName: "start_date", DataType: "date", Nullable: false, ColumnDefault: "2020-01-01"},
	}
	sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)

	assert.Contains(t, sqls[0], " \"created_at\" timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP")
	assert.Contains(t, sqls[0], " \"updated_at\" timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP")
	assert.Contains(t, sqls[0], " \"start_date\" date NOT NULL DEFAULT '2020-01-01'")
}

func TestPostgresGeneratedColumnAcrossCompatibleDialect(t *testing.T) {
	generated := dbi.Column{ColumnName: "total", DataType: "int8", Nullable: true}
	dbi.MarkGeneratedColumn(&generated, string(DbTypePostgres), "(price * qty)", dbi.GenerationStored)
	columns := []dbi.Column{
		{ColumnName: "price", DataType: "int8"},
		{ColumnName: "qty", DataType: "int8"},
		generated,
	}

	gen := newTestSQLGenerator(DbTypeVastbase)
	gen.generatedColumnsKnown = true
	gen.generatedColumnsSupported = false
	ddls := gen.GenTableDDL(dbi.Table{TableName: "t_order"}, columns, false)
	require.NotEmpty(t, ddls)
	assert.NotContains(t, ddls[0], "GENERATED ALWAYS", "目标实例不支持生成列时必须退化为普通列")

	inserts := gen.GenInsert("t_order", columns, [][]any{{10, 2, 20}}, dbi.DuplicateStrategyNone, nil)
	require.Len(t, inserts, 1)
	assert.Contains(t, inserts[0], `"total"`, "目标为普通列时必须插入源值，不能静默丢成 NULL")
	assert.Contains(t, inserts[0], "(10, 2, 20)")
}

func TestPostgresGeneratedColumnWhenTargetSupports(t *testing.T) {
	generated := dbi.Column{ColumnName: "total", DataType: "int8", Nullable: true}
	dbi.MarkGeneratedColumn(&generated, string(DbTypePostgres), "(price * qty)", dbi.GenerationStored)
	columns := []dbi.Column{{ColumnName: "price", DataType: "int8"}, {ColumnName: "qty", DataType: "int8"}, generated}
	gen := newTestSQLGenerator(DbTypePostgres)
	gen.generatedColumnsKnown = true
	gen.generatedColumnsSupported = true

	ddls := gen.GenTableDDL(dbi.Table{TableName: "t_order"}, columns, false)
	require.NotEmpty(t, ddls)
	assert.Contains(t, ddls[0], `"total" int8 GENERATED ALWAYS AS (price * qty) STORED`)
	inserts := gen.GenInsert("t_order", columns, [][]any{{10, 2, 20}}, dbi.DuplicateStrategyNone, nil)
	require.Len(t, inserts, 1)
	assert.NotContains(t, inserts[0], `"total"`, "目标已重建生成列，INSERT 必须剔除该列")
	assert.Contains(t, inserts[0], "(10, 2)")
}

func TestPostgresGenIndexDDL(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	table := dbi.Table{TableName: "t1"}

	sqls, err := gen.GenIndexDDL(table, []dbi.Index{
		{IndexName: "idx_name", ColumnName: "name", IsUnique: true, IndexComment: "姓名索引"},
	})
	require.NoError(t, err)
	assert.Len(t, sqls, 3)
	// 伪连接（无schema）时不带schema前缀
	assert.Equal(t, "DROP INDEX IF EXISTS \"idx_name\"", sqls[0])
	assert.Equal(t, "CREATE unique INDEX \"idx_name\" ON \"t1\"(\"name\")", sqls[1])
	assert.Equal(t, "COMMENT ON INDEX \"idx_name\" IS '姓名索引'", sqls[2])
}

func TestPostgresGenInsert_None(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int8"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}, {2, "it's"}}

	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyNone, nil)
	assert.Len(t, sqls, 1)
	assert.Equal(t, "INSERT INTO \"t1\" (\"id\", \"name\") VALUES \n(1, 'a'),\n(2, 'it''s')", sqls[0])

	// Update策略但无元信息：不带on conflict后缀（退化为直接插入）
	sqls = gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, nil)
	assert.Equal(t, sqls[0], "INSERT INTO \"t1\" (\"id\", \"name\") VALUES \n(1, 'a'),\n(2, 'it''s')")
}

func TestPostgresGenInsert_Ignore(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int8"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}}

	// on conflict do nothing 无需指定冲突列，可匹配任意唯一约束
	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyIgnore, nil)
	assert.Len(t, sqls, 1)
	assert.Equal(t, "INSERT INTO \"t1\" (\"id\", \"name\") VALUES \n(1, 'a') \n on conflict do nothing", sqls[0])
}

func TestPostgresGenInsert_OnConflictUpdate(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int8"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}}

	meta := &dbi.TargetTableMeta{UniqueColumns: []string{"id"}}
	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, meta)
	assert.Len(t, sqls, 1)
	// 单个on conflict子句，且不更新冲突键列自身
	expected := "INSERT INTO \"t1\" (\"id\", \"name\") VALUES \n(1, 'a')" +
		" \n on conflict (\"id\") do update set \"name\" = excluded.\"name\" \n"
	assert.Equal(t, expected, sqls[0])
}

func TestPostgresGenInsert_OnConflictUpdateAllUniqueDegenerate(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)

	// 所有列均为冲突键列：退化为do nothing
	columns := []dbi.Column{{ColumnName: "id", DataType: "int8"}}
	values := [][]any{{1}}

	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, &dbi.TargetTableMeta{UniqueColumns: []string{"id"}})
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], " on conflict do nothing")
}

func TestPostgresGenInsert_Gauss(t *testing.T) {
	gen := newTestSQLGenerator(DbTypeGauss)

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int8"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}}

	// 高斯db的ignore策略
	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyIgnore, nil)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], " \n ON DUPLICATE KEY UPDATE NOTHING")

	// 高斯db的update策略：ON DUPLICATE KEY UPDATE，排除唯一键列自身
	meta := &dbi.TargetTableMeta{UniqueColumns: []string{"id"}}
	sqls = gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, meta)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], " \n ON DUPLICATE KEY UPDATE \"name\" = excluded.\"name\"")

	// 高斯db的update策略但无元信息：无后缀
	sqls = gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, nil)
	assert.Len(t, sqls, 1)
	assert.NotContains(t, sqls[0], "ON DUPLICATE")
}

// ========== GenTruncate / GenBatchDelete 测试 ==========

func TestPostgresGenTruncate(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	sqls, err := gen.GenTruncate("t_user")
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Equal(t, "TRUNCATE TABLE \"t_user\"", sqls[0])
}

func TestPostgresGenBatchDelete_SinglePK(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	sqls, err := gen.GenBatchDelete("t_user", []string{"id"}, [][]any{{1}, {2}, {3}}, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "DELETE FROM \"t_user\" WHERE")
	assert.Contains(t, sqls[0], "\"id\" NOT IN ('1', '2', '3')")
}

func TestPostgresGenBatchDelete_CompositePK(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	sqls, err := gen.GenBatchDelete("t_user", []string{"k1", "k2"}, [][]any{{1, "a"}, {2, "b"}}, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "(\"k1\", \"k2\") NOT IN (('1', 'a'), ('2', 'b'))")
}

func TestPostgresGenBatchDelete_EmptyInput(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	sqls, err := gen.GenBatchDelete("t", nil, nil, nil)
	require.NoError(t, err)
	assert.Nil(t, sqls)
	sqls, err = gen.GenBatchDelete("t", []string{"id"}, [][]any{}, nil)
	require.NoError(t, err)
	assert.Nil(t, sqls)
}
