package itest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

// TestITPgCopyTableFidelity 连库验证 PostgreSQL CopyTable 的结构保真度：
// identity 起始值、生成列、注释、主键/唯一/检查/自引用与外键、表达式/部分/INCLUDE/DESC 索引、
// “触发器有意不复制”；源 serial 序列重建由 TestITPgCopyTable 覆盖。
func TestITPgCopyTableFidelity(t *testing.T) {
	conn := pgConn(t)
	defer conn.Close()

	table := "it_pg_copy_fid"
	parentTable := "it_pg_copy_fid_parent"
	triggerFn := "it_pg_copy_fid_trg_fn"
	copyPrefix := table + "_copy_"
	quote := conn.GetDialect().Quoter().Quote
	for _, name := range []string{parentTable, table} {
		mustExec(t, conn, "DROP TABLE IF EXISTS "+quote(name)+" CASCADE")
	}
	mustExec(t, conn, "DROP FUNCTION IF EXISTS "+quote(triggerFn)+"() CASCADE")

	dropCopies := func() {
		_, staleRes, qerr := conn.Query("SELECT tablename FROM pg_tables WHERE schemaname = current_schema() AND tablename LIKE $1", copyPrefix+"%")
		if qerr == nil {
			for _, re := range staleRes {
				_, _ = conn.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE", quote(fmt.Sprintf("%v", re["tablename"]))))
			}
		}
		_, _ = conn.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE", quote(table)))
		_, _ = conn.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE", quote(parentTable)))
		_, _ = conn.Exec("DROP FUNCTION IF EXISTS " + quote(triggerFn) + "() CASCADE")
	}
	defer dropCopies() // 注册于 defer conn.Close() 之后 → 返回时先清理（连接仍在）

	mustExec(t, conn, fmt.Sprintf(`CREATE TABLE %s (id bigint PRIMARY KEY, label text)`, quote(parentTable)))
	mustExec(t, conn, fmt.Sprintf(`CREATE TABLE %s (
		id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
		parent_id bigint,
		ext_parent_id bigint,
		name text NOT NULL DEFAULT 'x',
		a int,
		b int,
		g int GENERATED ALWAYS AS (a * 2) STORED,
		CONSTRAINT uq_fid_name UNIQUE (name, b),
		CONSTRAINT ck_fid_a CHECK (a >= 0)
	)`, quote(table)))
	mustExec(t, conn, fmt.Sprintf(`ALTER TABLE %s ADD CONSTRAINT fk_fid_self FOREIGN KEY (parent_id) REFERENCES %s(id)`,
		quote(table), quote(table)))
	mustExec(t, conn, fmt.Sprintf(`ALTER TABLE %s ADD CONSTRAINT fk_fid_ext FOREIGN KEY (ext_parent_id) REFERENCES %s(id) ON DELETE SET NULL`,
		quote(table), quote(parentTable)))
	mustExec(t, conn, fmt.Sprintf("COMMENT ON TABLE %s IS 'pg fidelity source table'", quote(table)))
	mustExec(t, conn, fmt.Sprintf("COMMENT ON COLUMN %s.%s IS 'name column comment'", quote(table), quote("name")))
	mustExec(t, conn, fmt.Sprintf(`CREATE INDEX idx_fid_b ON %s (b)`, quote(table)))
	mustExec(t, conn, fmt.Sprintf(`CREATE INDEX idx_fid_expr_partial ON %s (lower(name)) WHERE a >= 0`, quote(table)))
	mustExec(t, conn, fmt.Sprintf(`CREATE INDEX idx_fid_include_desc ON %s (a DESC) INCLUDE (name) WHERE a >= 0`, quote(table)))
	mustExec(t, conn, fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END; $$`, quote(triggerFn)))
	mustExec(t, conn, fmt.Sprintf(`CREATE TRIGGER trg_fid BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION %s()`,
		quote(table), quote(triggerFn)))
	mustExec(t, conn, fmt.Sprintf(`INSERT INTO %s (id, label) VALUES (100, 'p')`, quote(parentTable)))
	mustExec(t, conn, fmt.Sprintf(`INSERT INTO %s (parent_id, ext_parent_id, name, a, b) VALUES (NULL, 100, 'n1', 1, 10)`, quote(table)))
	mustExec(t, conn, fmt.Sprintf(`INSERT INTO %s (parent_id, ext_parent_id, name, a, b) VALUES (1, NULL, 'n2', 2, 20)`, quote(table)))

	require.NoError(t, conn.GetDialect().CopyTable(&dbi.DbCopyTable{TableName: table, CopyData: true}))

	_, res, err := conn.Query("SELECT tablename FROM pg_tables WHERE schemaname = current_schema() AND tablename LIKE $1", copyPrefix+"%")
	require.NoError(t, err)
	require.Len(t, res, 1, "copy table not found")
	copyName := fmt.Sprintf("%v", res[0]["tablename"])
	require.NotEqual(t, table, copyName)

	// 数据与生成列：生成列不显式写入，新表按表达式重算
	rows := readAllRows(t, conn, copyName, "id")
	require.Len(t, rows, 2)
	assertCell(t, "id", 1, rows[0]["id"])
	assertCell(t, "name", "n1", rows[0]["name"])
	assertCell(t, "g", 2, rows[0]["g"])
	assertCell(t, "parent_id", nil, rows[0]["parent_id"])
	assertCell(t, "ext_parent_id", 100, rows[0]["ext_parent_id"])
	assertCell(t, "id", 2, rows[1]["id"])
	assertCell(t, "g", 4, rows[1]["g"])
	assertCell(t, "parent_id", 1, rows[1]["parent_id"])

	// identity 起始值同步到源表最大值之后：下一条隐式插入应得 3 而非撞主键
	mustExec(t, conn, fmt.Sprintf(`INSERT INTO %s (name, a, b) VALUES ('n3', 3, 30)`, quote(copyName)))
	rows = readAllRows(t, conn, copyName, "id")
	require.Len(t, rows, 3)
	assertCell(t, "id", 3, rows[2]["id"])
	assertCell(t, "name", "n3", rows[2]["name"])
	assertCell(t, "g", 6, rows[2]["g"])

	// 列元数据：identity/生成列/注释/默认值
	cols, err := conn.Metadata().GetColumns(copyName)
	require.NoError(t, err)
	byName := make(map[string]dbi.Column, len(cols))
	for _, c := range cols {
		byName[c.ColumnName] = c
	}
	assert.True(t, byName["id"].AutoIncrement)
	assert.True(t, byName["id"].IsPrimaryKey)
	assert.True(t, byName["g"].IsGenerated)
	assert.NotEmpty(t, dbi.GeneratedColumnExpr(byName["g"]))
	assert.Equal(t, "name column comment", byName["name"].ColumnComment)
	assert.False(t, byName["name"].Nullable)

	// 表注释与列注释
	tableComment := fmt.Sprintf("%v", querySingleValue(t, conn, `SELECT COALESCE(obj_description(c.oid), '') FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = $1`, copyName))
	assert.Equal(t, "pg fidelity source table", tableComment)
	colComment := fmt.Sprintf("%v", querySingleValue(t, conn, `SELECT COALESCE(col_description(c.oid, a.attnum), '') FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'name'
WHERE n.nspname = current_schema() AND c.relname = $1`, copyName))
	assert.Equal(t, "name column comment", colComment)

	// 约束：主键/唯一/检查随 LIKE 复制；两个外键独立复制，自引用外键必须改绑新表
	_, constraints, err := conn.Query(`SELECT conname AS "name", contype::text AS "type", pg_get_constraintdef(oid) AS "def"
FROM pg_constraint
WHERE conrelid = (SELECT c.oid FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                  WHERE n.nspname = current_schema() AND c.relname = $1)
ORDER BY contype, conname`, copyName)
	require.NoError(t, err)
	byConstraint := make(map[string]map[string]any, len(constraints))
	for _, row := range constraints {
		byConstraint[fmt.Sprintf("%v", row["name"])] = row
	}
	// LIKE INCLUDING ALL 复制的主键/唯一约束/索引由 PG 自动分配新名，按定义与类型断言
	var hasPK, hasUnique, hasCheck bool
	for _, row := range constraints {
		typeName := fmt.Sprintf("%v", row["type"])
		def := fmt.Sprintf("%v", row["def"])
		switch {
		case typeName == "p" && strings.Contains(def, "PRIMARY KEY (id)"):
			hasPK = true
		case typeName == "u" && strings.Contains(def, "UNIQUE (name, b)"):
			hasUnique = true
		case typeName == "c" && strings.Contains(def, "a >= 0"):
			hasCheck = true
		}
	}
	assert.True(t, hasPK, "主键约束应保留")
	assert.True(t, hasUnique, "唯一约束应保留")
	assert.True(t, hasCheck, "检查约束应保留")
	require.Contains(t, byConstraint, "fk_fid_self")
	require.Contains(t, byConstraint, "fk_fid_ext")
	selfDef := fmt.Sprintf("%v", byConstraint["fk_fid_self"]["def"])
	assert.Contains(t, selfDef, copyName, "自引用外键应指向新表")
	assert.NotContains(t, selfDef, "REFERENCES "+table+"(")
	extDef := fmt.Sprintf("%v", byConstraint["fk_fid_ext"]["def"])
	assert.Contains(t, extDef, parentTable, "非自引用外键保持引用原目标表")
	assert.Contains(t, extDef, "ON DELETE SET NULL")

	// 索引：普通/表达式/部分/INCLUDE/DESC 索引均由 LIKE INCLUDING ALL 保留
	_, indexRows, err := conn.Query(`SELECT indexname AS "name", indexdef AS "def" FROM pg_indexes
WHERE schemaname = current_schema() AND tablename = $1 ORDER BY indexname`, copyName)
	require.NoError(t, err)
	var allDefs []string
	var hasExprPartial, hasIncludeDesc bool
	for _, row := range indexRows {
		def := fmt.Sprintf("%v", row["def"])
		allDefs = append(allDefs, def)
		if strings.Contains(def, "lower(name)") && strings.Contains(def, "WHERE") {
			hasExprPartial = true
		}
		if strings.Contains(def, "INCLUDE (name)") && strings.Contains(def, "DESC") && strings.Contains(def, "WHERE") {
			hasIncludeDesc = true
		}
	}
	assert.Len(t, indexRows, 5, "主键/唯一约束索引 + 3 个自定义索引")
	assert.True(t, hasExprPartial, "表达式/部分索引应保留，实际: %v", allDefs)
	assert.True(t, hasIncludeDesc, "INCLUDE/DESC/部分索引应保留，实际: %v", allDefs)

	// 触发器有意不复制（源表有用户触发器，复制表不得有）
	srcTriggers := querySingleValue(t, conn, `SELECT COUNT(*) FROM pg_trigger t
JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = $1 AND NOT t.tgisinternal`, table)
	copyTriggers := querySingleValue(t, conn, `SELECT COUNT(*) FROM pg_trigger t
JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = $1 AND NOT t.tgisinternal`, copyName)
	assertCell(t, "srcTriggers", 1, srcTriggers)
	assertCell(t, "copyTriggers", 0, copyTriggers)
}

// querySingleValue 执行只返回单行单列的查询并取出该值（测试辅助）。
func querySingleValue(t *testing.T, conn *dbi.DbConn, query string, args ...any) any {
	t.Helper()
	_, rows, err := conn.Query(query, args...)
	require.NoError(t, err)
	require.Len(t, rows, 1, "query should return exactly one row")
	require.Len(t, rows[0], 1, "query should return exactly one column")
	for _, value := range rows[0] {
		return value
	}
	return nil
}
