package mssql

import (
	"mayfly-go/internal/db/dbm/dbi"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestSQLGenerator() *SQLGenerator {
	// 触发mssql列类型注册（TypeEngine注册包含向dbDataTypes的同步）
	dbi.GetTypeEngine(DbTypeMssql)
	meta := dbi.GetBackend(DbTypeMssql)
	return &SQLGenerator{DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: (&MssqlDialect{}).Quoter}, di: &dbi.DbInfo{Type: DbTypeMssql, Backend: meta}}
}

// TestMssqlQuoterUnquoteIdent T-SQL 接受方括号与双引号引用符，Quoter.UnquoteIdent 需覆盖两种形态并还原双写转义
func TestMssqlQuoterUnquoteIdent(t *testing.T) {
	q := (&MssqlDialect{}).Quoter()
	assert.Equal(t, "a]b", q.UnquoteIdent("[a]]b]"))
	assert.Equal(t, `a"b`, q.UnquoteIdent(`"a""b"`))
	assert.Equal(t, "`a`", q.UnquoteIdent("`a`"))
}

func TestMssqlQuoteTableName(t *testing.T) {
	gen := newTestSQLGenerator()
	quote := gen.di.GetDialect().Quoter().Quote

	// 伪连接场景（Database为空）schema为空，不允许生成 [].[table] 形式的坏SQL
	assert.Equal(t, "[t1]", gen.quoteTableName(quote, "t1"))

	// 结构化库位：schema 段落在 di.Schema（由 locator codec 解析而来），表名带 [schema].[table] 前缀
	gen.di.Database = "db1"
	gen.di.Schema = "dbo"
	assert.Equal(t, "[dbo].[t1]", gen.quoteTableName(quote, "t1"))
}

func TestMssqlGenTableDDL(t *testing.T) {
	gen := newTestSQLGenerator()

	table := dbi.Table{TableName: "t_user", TableComment: "用户表"}
	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int", IsPrimaryKey: true, AutoIncrement: true, Nullable: false, ColumnComment: "主键"},
		{ColumnName: "name", DataType: "varchar", CharMaxLength: 50, Nullable: true},
	}

	sqls := gen.GenTableDDL(table, columns, true)
	// [drop, create, 表注释, 列注释]
	assert.Len(t, sqls, 4)
	assert.Equal(t, "DROP TABLE IF EXISTS [t_user]", sqls[0])
	assert.Contains(t, sqls[1], "CREATE TABLE [t_user] (\n")
	assert.Contains(t, sqls[1], " [id] int IDENTITY(1,1) NOT NULL")
	assert.Contains(t, sqls[1], " [name] varchar(50)")
	assert.Contains(t, sqls[1], "PRIMARY KEY CLUSTERED ([id])")
	assert.Equal(t, "EXECUTE sp_addextendedproperty N'MS_Description', N'用户表', N'SCHEMA', N'', N'TABLE', N't_user'", sqls[2])
	assert.Equal(t, "EXECUTE sp_addextendedproperty N'MS_Description', N'主键', N'SCHEMA', N'', N'TABLE', N't_user', N'COLUMN', N'id'", sqls[3])
}

func TestMssqlGenTableDDL_CommentQuoteEscape(t *testing.T) {
	gen := newTestSQLGenerator()
	columns := []dbi.Column{
		{ColumnName: "name", DataType: "varchar", CharMaxLength: 50, Nullable: true, ColumnComment: "含'单引号'注释"},
	}
	sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)
	assert.Contains(t, sqls[len(sqls)-1], "N'含''单引号''注释'")
}

// 默认值含单引号时需双写转义，否则 DDL 语法错误或注入
func TestMssqlGenTableDDL_DefaultQuoteEscape(t *testing.T) {
	gen := newTestSQLGenerator()
	columns := []dbi.Column{
		{ColumnName: "status", DataType: "varchar", CharMaxLength: 10, Nullable: true, ColumnDefault: "it's"},
	}
	sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)
	assert.Contains(t, sqls[0], " DEFAULT 'it''s'")
}

// SQL Server的 object_definition 返回带最外层括号的定义原文（('abc')、(3)），
// 旧实现按“含括号则为不支持的函数”整体丢弃，导致结构迁移时所有默认值静默丢失
func TestMssqlGenTableDDL_ColumnDefault(t *testing.T) {
	kases := []struct {
		name     string
		dataType string
		defVal   string
		expected string
	}{
		{"字符串字面量剥括号", "varchar", "('abc')", ` DEFAULT 'abc'`},
		{"含单引号的字面量", "varchar", "('it''s')", ` DEFAULT 'it''s'`},
		{"数字默认值不加引号", "int", "(3)", " DEFAULT 3"},
		{"异构源原始值", "varchar", "abc", ` DEFAULT 'abc'`},
		// SQL Server的(object_definition)对getdate()这类当前日期时间表达式带外层括号呈现，
		// 旧实现直接当不支持的函数丢弃，使「创建时间默认取当前」语义静默丢失，现按分量归一为标准关键字
		{"getdate()归一为标准关键字", "datetime", "(getdate())", " DEFAULT CURRENT_TIMESTAMP"},
		{"无法确定语义的函数定义仍省略", "datetime", "(convert(date,getdate()))", ""},
		{"多列表达式剪碎后省略", "int", "(1)+(2)", ""},
	}

	for _, k := range kases {
		t.Run(k.name, func(t *testing.T) {
			gen := newTestSQLGenerator()
			columns := []dbi.Column{{ColumnName: "c1", DataType: k.dataType, CharMaxLength: 10, Nullable: true, ColumnDefault: k.defVal}}
			sqls := gen.GenTableDDL(dbi.Table{TableName: "t1"}, columns, false)
			if k.expected == "" {
				assert.NotContains(t, sqls[0], "DEFAULT")
				return
			}
			assert.Contains(t, sqls[0], k.expected)
		})
	}
}

func TestMssqlGenIndexDDL(t *testing.T) {
	gen := newTestSQLGenerator()
	table := dbi.Table{TableName: "t1"}

	sqls, err := gen.GenIndexDDL(table, []dbi.Index{
		{IndexName: "idx_name", ColumnName: "name", IsUnique: true},
	})
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Equal(t, "create unique NONCLUSTERED index [idx_name] on [t1]([name])", sqls[0])
}

func TestMssqlGenInsert_Simple(t *testing.T) {
	gen := newTestSQLGenerator()

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}, {2, "it's"}}

	// None策略：字面值插入（字符串类值必须为N'...'Unicode字面量，见mssqlSQLValueString）
	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyNone, nil)
	assert.Len(t, sqls, 1)
	assert.Equal(t, " insert into [t1] ([id], [name]) VALUES \n(1, N'a'),\n(2, N'it''s')", sqls[0])

	// Ignore策略但无唯一键元信息：只生成insert，不生成IGNORE_DUP_KEY约束
	sqls = gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyIgnore, nil)
	assert.Len(t, sqls, 1)
	assert.Equal(t, " insert into [t1] ([id], [name]) VALUES \n(1, N'a'),\n(2, N'it''s')", sqls[0])
}

func TestMssqlGenInsert_IgnoreWithMeta(t *testing.T) {
	gen := newTestSQLGenerator()

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}}

	// Ignore策略且有唯一键元信息：前加IGNORE_DUP_KEY=ON约束，后加OFF恢复
	meta := &dbi.TargetTableMeta{UniqueColumns: []string{"id"}}
	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyIgnore, meta)
	assert.Len(t, sqls, 3)
	assert.Equal(t, "ALTER TABLE [t1] ADD CONSTRAINT uniqueRows UNIQUE (id) WITH (IGNORE_DUP_KEY = ON)", sqls[0])
	assert.Contains(t, sqls[1], "insert into [t1]")
	assert.Equal(t, "ALTER TABLE [t1] ADD CONSTRAINT uniqueRows UNIQUE (id) WITH (IGNORE_DUP_KEY = OFF)", sqls[2])
}

func TestMssqlGenInsert_Merge(t *testing.T) {
	gen := newTestSQLGenerator()

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int", IsPrimaryKey: true},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}, {2, "b"}}

	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, nil)
	assert.Len(t, sqls, 1)

	sql := sqls[0]
	// INSERT子句必须带VALUES关键字
	assert.Contains(t, sql, "WHEN NOT MATCHED THEN INSERT ([id],[name]) VALUES (T2.[id],T2.[name])")
	// 多行值：每行的select只包含本行的值，且以UNION ALL连接
	assert.Contains(t, sql, "USING (select 1 [id], N'a' [name] UNION ALL select 2 [id], N'b' [name]) T2")
	assert.Contains(t, sql, "MERGE INTO [t1] T1")
	assert.Contains(t, sql, "ON  T1.[id] = T2.[id] ")
	// 非自增列均生成update子句（含主键列自身，按columns顺序）
	assert.Contains(t, sql, "WHEN MATCHED THEN UPDATE SET T1.[id] = T2.[id],T1.[name] = T2.[name]")
	assert.True(t, strings.HasSuffix(sql, "WHEN MATCHED THEN UPDATE SET T1.[id] = T2.[id],T1.[name] = T2.[name];"))
}

func TestMssqlGenInsert_MergeWithoutPKDegenerate(t *testing.T) {
	gen := newTestSQLGenerator()

	// 无主键无法生成merge，退化为简单插入
	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int"},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}}

	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, nil)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "insert into [t1]")
}

func TestMssqlGenInsert_MergeWithIdentity(t *testing.T) {
	gen := newTestSQLGenerator()

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int", IsPrimaryKey: true, AutoIncrement: true},
		{ColumnName: "name", DataType: "varchar"},
	}
	values := [][]any{{1, "a"}}

	// 含自增列：merge前加SET IDENTITY_INSERT ... ON
	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyUpdate, nil)
	assert.Len(t, sqls, 1)
	assert.True(t, strings.HasPrefix(sqls[0], "SET IDENTITY_INSERT [t1] ON\nMERGE INTO"))
}

func TestMssqlGenInsert_BatchSizeLimit(t *testing.T) {
	gen := newTestSQLGenerator()

	columns := []dbi.Column{
		{ColumnName: "id", DataType: "int"},
		{ColumnName: "name", DataType: "varchar"},
	}
	// 每行2个参数，1500行=3000参数 > 2000，应拆分为多批
	values := make([][]any, 0, 1500)
	for i := 0; i < 1500; i++ {
		values = append(values, []any{i, "name"})
	}

	sqls := gen.GenInsert("t1", columns, values, dbi.DuplicateStrategyNone, nil)
	// 每批最多1000行（2000/2），1500行应拆为2批
	assert.Len(t, sqls, 2)
	totalRows := strings.Count(sqls[0], "'name')") + strings.Count(sqls[1], "'name')")
	assert.Equal(t, 1500, totalRows)
}

// ========== GenTruncate / GenBatchDelete 测试 ==========

func TestMssqlGenTruncate(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenTruncate("t_user")
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "TRUNCATE TABLE")
	assert.Contains(t, sqls[0], "t_user")
}

func TestMssqlGenBatchDelete_SinglePK(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenBatchDelete("t_user", []string{"id"}, [][]any{{1}, {2}, {3}}, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "DELETE FROM")
	assert.Contains(t, sqls[0], "[id] NOT IN ('1', '2', '3')")
}

// TestMssqlGenBatchDelete_NoSplit 大量主键必须保持**单条** NOT IN 语句：
// 「删除目标中 NOT IN 源主键集」的对账语义一旦按参数上限拆成多条独立 DELETE，逐条执行会把
// 真实存在于源库、但落在其它批次的行误删（仅所有批次交集能存活）——静默大规模数据丢失。
// 值为内联字面量而非绑定参数，2100 参数上限不约束字面量 IN 列表，故不得拆分。
func TestMssqlGenBatchDelete_NoSplit(t *testing.T) {
	gen := newTestSQLGenerator()
	// 3000 行单列主键：仍应为 1 条语句，且首尾主键都出现在同一 NOT IN 列表内
	values := make([][]any, 3000)
	for i := range values {
		values[i] = []any{i + 1}
	}
	sqls, err := gen.GenBatchDelete("t_user", []string{"id"}, values, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1, "删除对账语义要求单条 NOT IN，绝不可按批次拆分")
	assert.Contains(t, sqls[0], "'1'")
	assert.Contains(t, sqls[0], "'3000'")
	assert.Equal(t, 1, strings.Count(sqls[0], "DELETE FROM"), "单条语句内不得出现第二条 DELETE")
}

// TestMssqlGenBatchDelete_CompositePK 复合主键通过 VALUES 派生表反连接，不使用行值 NOT IN。
func TestMssqlGenBatchDelete_CompositePK(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenBatchDelete("t_user", []string{"k1", "k2"}, [][]any{{1, "a"}, {2, "b"}}, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "NOT EXISTS")
	assert.Contains(t, sqls[0], "VALUES ('1', N'a'), ('2', N'b')")
	assert.Contains(t, sqls[0], "retained.[k0] = target.[k1] AND retained.[k1] = target.[k2]")
	assert.NotContains(t, sqls[0], "([k1], [k2]) NOT IN")
}

func TestMssqlGenBatchDelete_EmptyInput(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenBatchDelete("t", nil, nil, nil)
	require.NoError(t, err)
	assert.Nil(t, sqls)
	sqls, err = gen.GenBatchDelete("t", []string{"id"}, [][]any{}, nil)
	require.NoError(t, err)
	assert.Nil(t, sqls)
}
