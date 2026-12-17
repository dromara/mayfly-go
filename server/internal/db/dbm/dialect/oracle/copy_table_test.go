package oracle

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRewriteOracleIndexDDL(t *testing.T) {
	const fbi = `  CREATE INDEX "MAYFLY"."IDX_PROBE_FBI" ON "MAYFLY"."T_PROBE" (UPPER("NAME"))
  PCTFREE 10 INITRANS 2 MAXTRANS 255 COMPUTE STATISTICS
  STORAGE(INITIAL 65536 NEXT 1048576 MINEXTENTS 1 MAXEXTENTS 2147483645)
  TABLESPACE "USERS"`

	got, err := rewriteOracleIndexDDL(fbi, "NEW_IDX", "NEW_TABLE")
	require.NoError(t, err)
	assert.Contains(t, got, `CREATE INDEX "MAYFLY"."NEW_IDX" ON "MAYFLY"."NEW_TABLE" (UPPER("NAME"))`)
	assert.Contains(t, got, `TABLESPACE "USERS"`, "表达式与存储参数必须原样保留")
	assert.NotContains(t, got, "IDX_PROBE_FBI")
	assert.NotContains(t, got, `ON "MAYFLY"."T_PROBE"`)

	// 非限定形态 + UNIQUE + BITMAP 索引类型均保留，仅替换名称末段
	got, err = rewriteOracleIndexDDL(`CREATE UNIQUE INDEX idx_a ON t_a ("col")`, "NEW_IDX", "NEW_T")
	require.NoError(t, err)
	assert.Equal(t, `CREATE UNIQUE INDEX "NEW_IDX" ON "NEW_T" ("col")`, got)

	got, err = rewriteOracleIndexDDL(`CREATE BITMAP INDEX "S"."IDX_BM" ON "S"."T_BM" ("A")`, "NEW_IDX", "NEW_T")
	require.NoError(t, err)
	assert.Equal(t, `CREATE BITMAP INDEX "S"."NEW_IDX" ON "S"."NEW_T" ("A")`, got)

	// 表达式/列名中出现 ON 等关键字不得影响 ON 子句定位（ON 在名称之后）
	got, err = rewriteOracleIndexDDL(`CREATE INDEX "S"."IDX_ON" ON "S"."T_ON" ("ON")`, "NEW_IDX", "NEW_T")
	require.NoError(t, err)
	assert.Equal(t, `CREATE INDEX "S"."NEW_IDX" ON "S"."NEW_T" ("ON")`, got)
}

func TestRewriteOracleIndexDDL_Malformed(t *testing.T) {
	_, err := rewriteOracleIndexDDL(`CREATE TABLE "T" ("A" NUMBER)`, "IDX", "T2")
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)

	_, err = rewriteOracleIndexDDL(`CREATE INDEX "S"."IDX" ("A")`, "IDX2", "T2")
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)

	_, err = rewriteOracleIndexDDL(`CREATE INDEX "S"."IDX" ON ("A")`, "IDX2", "T2")
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)
}

func TestRewriteOracleForeignKeyDDL(t *testing.T) {
	const parentFK = `  ALTER TABLE "MAYFLY"."T_CHILD" ADD CONSTRAINT "FK_CHILD_PARENT" FOREIGN KEY ("PARENT_ID")
          REFERENCES "MAYFLY"."T_PROBE" ("ID") ON DELETE CASCADE ENABLE`
	got, err := rewriteOracleForeignKeyDDL(parentFK, "NEW_CHILD_FK_CHILD_PARENT", "NEW_CHILD", false)
	require.NoError(t, err)
	assert.Equal(t, `  ALTER TABLE "MAYFLY"."NEW_CHILD" ADD CONSTRAINT "NEW_CHILD_FK_CHILD_PARENT" FOREIGN KEY ("PARENT_ID")
          REFERENCES "MAYFLY"."T_PROBE" ("ID") ON DELETE CASCADE ENABLE`, got, "非自引用外键的引用目标必须保持源表不变")

	const selfFK = `  ALTER TABLE "MAYFLY"."T_CHILD" ADD CONSTRAINT "FK_CHILD_SELF" FOREIGN KEY ("PID")
          REFERENCES "MAYFLY"."T_CHILD" ("CID") DEFERRABLE INITIALLY DEFERRED ENABLE`
	got, err = rewriteOracleForeignKeyDDL(selfFK, "NEW_CHILD_FK_SELF", "NEW_CHILD", true)
	require.NoError(t, err)
	assert.Equal(t,
		`  ALTER TABLE "MAYFLY"."NEW_CHILD" ADD CONSTRAINT "NEW_CHILD_FK_SELF" FOREIGN KEY ("PID")
          REFERENCES "MAYFLY"."NEW_CHILD" ("CID") DEFERRABLE INITIALLY DEFERRED ENABLE`, got, "自引用外键必须改绑到新表")
	assert.NotContains(t, got, `"T_CHILD"`)

	// 未限定表名
	got, err = rewriteOracleForeignKeyDDL(`ALTER TABLE T ADD CONSTRAINT FK_SELF FOREIGN KEY (PID) REFERENCES T (ID) ON DELETE SET NULL`, "NEW_FK", "NEW_T", true)
	require.NoError(t, err)
	assert.Equal(t, `ALTER TABLE "NEW_T" ADD CONSTRAINT "NEW_FK" FOREIGN KEY (PID) REFERENCES "NEW_T" (ID) ON DELETE SET NULL`, got)
}

func TestRewriteOracleForeignKeyDDL_Malformed(t *testing.T) {
	_, err := rewriteOracleForeignKeyDDL(`CREATE INDEX "IDX" ON "T" ("A")`, "NEW_FK", "NEW_T", true)
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)

	_, err = rewriteOracleForeignKeyDDL(`ALTER TABLE "T" ADD FOREIGN KEY (A) REFERENCES "P" (ID)`, "NEW_FK", "NEW_T", false)
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)

	_, err = rewriteOracleForeignKeyDDL(`ALTER TABLE "T" ADD CONSTRAINT "FK" FOREIGN KEY (A)`, "NEW_FK", "NEW_T", true)
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)
}

func TestOracleIdentifierLimit(t *testing.T) {
	assert.Equal(t, 30, oracleIdentifierLimit(DbVersionOracle11))
	assert.Equal(t, 128, oracleIdentifierLimit(""))
	assert.Equal(t, 128, oracleIdentifierLimit("12"))
}

func TestOracleConstraintStateClauses(t *testing.T) {
	assert.Equal(t, " ENABLE VALIDATE",
		oracleConstraintStateClauses("ENABLED", "VALIDATED", "NOT DEFERRABLE", "IMMEDIATE"))
	assert.Equal(t, " DISABLE NOVALIDATE",
		oracleConstraintStateClauses("DISABLED", "NOT VALIDATED", "NOT DEFERRABLE", "IMMEDIATE"))
	assert.Equal(t, " DEFERRABLE INITIALLY DEFERRED ENABLE VALIDATE",
		oracleConstraintStateClauses("ENABLED", "VALIDATED", "DEFERRABLE", "DEFERRED"))
	assert.Equal(t, " DEFERRABLE INITIALLY IMMEDIATE DISABLE VALIDATE",
		oracleConstraintStateClauses("DISABLED", "VALIDATED", "DEFERRABLE", "IMMEDIATE"))
	// 小写/空白归一同口径
	assert.Equal(t, " DEFERRABLE INITIALLY DEFERRED ENABLE NOVALIDATE",
		oracleConstraintStateClauses(" enabled ", "not validated", "deferrable", "deferred"))
}

func TestOracleIsNotNullCheck(t *testing.T) {
	assert.True(t, oracleIsNotNullCheck(`"ID" IS NOT NULL`))
	assert.True(t, oracleIsNotNullCheck("id is not null"))
	assert.True(t, oracleIsNotNullCheck(`  "B"   IS   NOT NULL  `))
	assert.True(t, oracleIsNotNullCheck(`"A""B" IS NOT NULL`), "标识符内双写双引号按字面匹配")
	assert.False(t, oracleIsNotNullCheck(`A > 0`))
	assert.False(t, oracleIsNotNullCheck(`"ID" IS NULL`))
	assert.False(t, oracleIsNotNullCheck(`"ID" IS NOT NULL AND "A" > 0`))
	assert.False(t, oracleIsNotNullCheck(""))
}

func TestGenTableDDLCopy(t *testing.T) {
	gen := newTestSQLGenerator()
	columns := []dbi.Column{
		{ColumnName: "ID", DataType: "NUMBER", AutoIncrement: true, IsPrimaryKey: true, PrimaryKeyOrdinal: 1, Nullable: false},
		{ColumnName: "NAME", DataType: "VARCHAR2", CharMaxLength: 50, ColumnDefault: "'x'", Nullable: false, ColumnComment: "名称"},
		{ColumnName: "D", DataType: "DATE", Nullable: true, ColumnDefault: "SYSDATE"},
		{ColumnName: "GEN", DataType: "NUMBER", Nullable: true, ColumnDefault: `"NAME"*2`},
	}
	dbi.MarkGeneratedColumn(&columns[3], string(DbTypeOracle), `"NAME"*2`, dbi.GenerationVirtual)

	sqls := gen.GenTableDDLCopy(dbi.Table{TableName: "T_COPY", TableComment: "复制表"}, columns, map[string]int64{"ID": 101}, "NEW_PK")
	joined := strings.Join(sqls, "\n")
	assert.Contains(t, joined, `"ID" NUMBER generated by default as IDENTITY (START WITH 101)`)
	assert.Contains(t, joined, `"NAME" VARCHAR2(50) DEFAULT 'x' NOT NULL`)
	assert.Contains(t, joined, `"D" DATE DEFAULT SYSDATE`, "同方言复制保留原始默认值表达式")
	assert.Contains(t, joined, `"GEN" NUMBER GENERATED ALWAYS AS ("NAME"*2) VIRTUAL`)
	assert.NotContains(t, joined, `"GEN" NUMBER DEFAULT`, "虚拟列的表达式不得被当成 DEFAULT 输出")
	assert.Contains(t, joined, `CONSTRAINT "NEW_PK" PRIMARY KEY ("ID")`)
	assert.Contains(t, joined, `COMMENT ON TABLE "T_COPY" is '复制表'`)
	assert.Contains(t, joined, `COMMENT ON COLUMN "T_COPY"."NAME" IS '名称'`)
}

func TestGenTableDDLCopy_11gIdentityStart(t *testing.T) {
	dbi.GetTypeEngine(DbTypeOracle)
	gen := &SQLGenerator{
		DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: (&OracleDialect{}).Quoter},
		Dialect:             &OracleDialect{},
		version:             DbVersionOracle11,
	}
	columns := []dbi.Column{
		{ColumnName: "ID", DataType: "NUMBER", AutoIncrement: true, IsPrimaryKey: true},
		{ColumnName: "NAME", DataType: "VARCHAR2", CharMaxLength: 20, Nullable: true},
	}
	joined := strings.Join(gen.GenTableDDLCopy(dbi.Table{TableName: "T_COPY"}, columns, map[string]int64{"ID": 8}, ""), "\n")
	assert.NotContains(t, joined, "IDENTITY")
	assert.Contains(t, joined, "CREATE SEQUENCE T_COPY_ID_seq START WITH 8 INCREMENT BY 1")
	assert.Contains(t, joined, "CREATE OR REPLACE TRIGGER T_COPY_ID_trg BEFORE INSERT ON \"T_COPY\"")
}
