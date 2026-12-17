package sqlite

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRewriteCopyStatement(t *testing.T) {
	sd := &SQLiteDialect{}
	const newTable = "t_copy_1"

	tests := []struct {
		name        string
		stmt        string
		want        string
		wantInclude bool
	}{
		{
			name:        "双引号表名",
			stmt:        `CREATE TABLE "t" (id INTEGER PRIMARY KEY, name TEXT)`,
			want:        `CREATE TABLE "t_copy_1" (id INTEGER PRIMARY KEY, name TEXT)`,
			wantInclude: true,
		},
		{
			name:        "裸表名且含 IF NOT EXISTS",
			stmt:        `CREATE TABLE IF NOT EXISTS t (id INTEGER, t TEXT)`,
			want:        `CREATE TABLE IF NOT EXISTS "t_copy_1" (id INTEGER, t TEXT)`,
			wantInclude: true,
		},
		{
			name:        "反引号表名",
			stmt:        "CREATE TABLE `t` (id INTEGER)",
			want:        `CREATE TABLE "t_copy_1" (id INTEGER)`,
			wantInclude: true,
		},
		{
			name:        "方括号表名且保留多行结构",
			stmt:        "CREATE TABLE [t] (\n  id INTEGER,\n  body TEXT\n)",
			want:        "CREATE TABLE \"t_copy_1\" (\n  id INTEGER,\n  body TEXT\n)",
			wantInclude: true,
		},
		{
			name:        "普通索引改名并替换 ON 后表名",
			stmt:        `CREATE INDEX "idx_name" ON "t" (name)`,
			want:        `CREATE INDEX "t_copy_1_idx_name" ON "t_copy_1" (name)`,
			wantInclude: true,
		},
		{
			name:        "唯一索引含 IF NOT EXISTS 与部分索引 WHERE 保留",
			stmt:        `CREATE UNIQUE INDEX IF NOT EXISTS idx_code ON t(code) WHERE code IS NOT NULL`,
			want:        `CREATE UNIQUE INDEX IF NOT EXISTS "t_copy_1_idx_code" ON "t_copy_1"(code) WHERE code IS NOT NULL`,
			wantInclude: true,
		},
		{
			name:        "表达式索引保留表达式中的表名无关标识符",
			stmt:        `CREATE INDEX idx_expr ON t(lower(name), t.age)`,
			want:        `CREATE INDEX "t_copy_1_idx_expr" ON "t_copy_1"(lower(name), t.age)`,
			wantInclude: true,
		},
		{
			name:        "触发器跳过",
			stmt:        `CREATE TRIGGER trg_t AFTER INSERT ON t BEGIN INSERT INTO log VALUES (1); END`,
			want:        "",
			wantInclude: false,
		},
		{
			name:        "非 CREATE 语句原样返回",
			stmt:        `COMMIT`,
			want:        `COMMIT`,
			wantInclude: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, include := sd.rewriteCopyStatement(tt.stmt, newTable)
			assert.Equal(t, tt.wantInclude, include)
			if tt.wantInclude {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}
