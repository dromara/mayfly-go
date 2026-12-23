package sync

import (
	"context"
	"strings"
	"testing"

	_ "mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/domain/entity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parseSelect 用 mysql 方言解析 SQL，返回顶层 SELECT 供 singleTableForIndex 探测。
func parseSelect(t *testing.T, sql string) *sqlstmt.SelectStmt {
	t.Helper()
	dialect := dbi.GetDialect("mysql")
	require.NotNil(t, dialect, "mysql dialect must be registered via blank import of dbm")
	stmt, err := dialect.GetSQLParser().Parse(sql)
	require.NoError(t, err)
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	require.True(t, ok, "not a SELECT stmt: %T", stmt)
	return sel
}

func TestSingleTableForIndex(t *testing.T) {
	cases := []struct {
		name       string
		sql        string
		wantOk     bool
		wantSchema string
		wantTable  string
	}{
		{"plain single table", "SELECT * FROM users", true, "", "users"},
		{"schema qualified", "SELECT * FROM mydb.users", true, "mydb", "users"},
		{"with alias", "SELECT * FROM users u", true, "", "users"},
		{"JOIN rejected", "SELECT * FROM a JOIN b ON a.id=b.id", false, "", ""},
		{"multi-table FROM rejected", "SELECT * FROM a, b", false, "", ""},
		{"UNION rejected", "SELECT * FROM a UNION SELECT * FROM b", false, "", ""},
		{"subquery FROM rejected", "SELECT * FROM (SELECT 1) t", false, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sel := parseSelect(t, c.sql)
			schema, table, ok := singleTableForIndex(sel)
			assert.Equal(t, c.wantOk, ok)
			assert.Equal(t, c.wantSchema, schema)
			assert.Equal(t, c.wantTable, table)
		})
	}
}

// TestSetSkipIndexValidation 校验逃生阀的 Extra 读写语义：
// false 应清 key（保持 Extra 干净，与默认行为等价），true 写入 bool true。
func TestSetSkipIndexValidation(t *testing.T) {
	task := &entity.DataSyncTask{}
	assert.False(t, task.GetSkipIndexValidation(), "空 Extra 默认 false")

	task.SetSkipIndexValidation(true)
	assert.True(t, task.GetSkipIndexValidation())
	assert.Equal(t, true, task.Extra[entity.ExtraKeySkipIndexValidation])

	task.SetSkipIndexValidation(false)
	assert.False(t, task.GetSkipIndexValidation())
	_, existed := task.Extra[entity.ExtraKeySkipIndexValidation]
	assert.False(t, existed, "false 时必须清除 key，避免脏数据留在 Extra")
}

func TestValidateRejectsFullRefreshWithBidirectional(t *testing.T) {
	dialect := dbi.GetDialect("mysql")
	require.NotNil(t, dialect)
	task := &entity.DataSyncTask{
		DataSQL:             "select * from t",
		SyncMode:            entity.DataSyncModeFullRefresh,
		BiDirEnabled:        true,
		BiDirTimestampField: "updated_at",
	}
	err := validateDataSyncSQL(context.Background(), dialect, task)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "全量刷新")

	task.BiDirEnabled = false
	require.NoError(t, validateDataSyncSQL(context.Background(), dialect, task))
}

// TestValidateRejectsFilterWithDeleteReconcile 过滤条件 × 删除对账不可共存。
//
// 删除对账发的是 `DELETE ... WHERE 唯一键 NOT IN (本次同步到的键)`；被过滤掉的源行不进这个集合，
// 会被判定为「目标侧多余」而删除。过滤器的本意是"只同步子集"，实际会变成"删除子集之外的一切"，
// 且任务报成功。保存阶段必须直接拒绝。
func TestValidateRejectsFilterWithDeleteReconcile(t *testing.T) {
	for _, mode := range []entity.DataSyncMode{entity.DataSyncModeIncrementalSoftDel, entity.DataSyncModeIncrementalHardDel} {
		task := &entity.DataSyncTask{FilterCondition: "status = 1", SyncMode: mode}
		if err := validateDataSyncSQL(context.Background(), nil, task); err == nil {
			t.Fatalf("mode=%d 配置过滤条件时应拒绝，实际通过", mode)
		}
	}
	// 对照组：无过滤条件时不应被这条守卫拦下（其它校验可能因字段缺失报错，这里只要求不是该守卫）
	task := &entity.DataSyncTask{SyncMode: entity.DataSyncModeIncrementalHardDel}
	err := validateDataSyncSQL(context.Background(), nil, task)
	if err != nil && strings.Contains(err.Error(), "不能同时配置过滤条件") {
		t.Fatal("无过滤条件时不应命中该守卫")
	}
}
