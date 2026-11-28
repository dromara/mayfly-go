//go:build it

package sync

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
)

// TestITSchemaEvolveAutoSkipsMissingTargetColumn 覆盖真实 MySQL -> PostgreSQL 执行链：
// 目标缺列时必须同时从字段映射和目标 INSERT 列集中剔除，不能只记录 Schema 变更后仍写原列。
func TestITSchemaEvolveAutoSkipsMissingTargetColumn(t *testing.T) {
	src := lcConn(t, &dbi.DbInfo{Type: "mysql", Host: "127.0.0.1", Port: 3306, Username: "root", Password: "111049", Database: "mayfly_dbm_it"})
	dst := lcConn(t, &dbi.DbInfo{Type: "postgres", Host: "127.0.0.1", Port: 5432, Username: "postgres", Password: "postgres", Database: "mayfly_pg_it"})
	t.Cleanup(func() { src.Close(); dst.Close() })

	lcExec(t, src, "DROP TABLE IF EXISTS it_schema_evolve_src")
	lcExec(t, dst, "DROP TABLE IF EXISTS it_schema_evolve_tgt")
	t.Cleanup(func() {
		lcExec(t, src, "DROP TABLE IF EXISTS it_schema_evolve_src")
		lcExec(t, dst, "DROP TABLE IF EXISTS it_schema_evolve_tgt")
	})
	lcExec(t, src, "CREATE TABLE it_schema_evolve_src (id INT PRIMARY KEY, name VARCHAR(64), amount DECIMAL(12,2))")
	lcExec(t, src, "INSERT INTO it_schema_evolve_src VALUES (1,'one',10.50),(2,'two',20.75)")
	lcExec(t, dst, "CREATE TABLE it_schema_evolve_tgt (id INT PRIMARY KEY, name VARCHAR(64), amount NUMERIC(12,2))")

	// 先预热跨请求元数据缓存，再模拟其他会话直接 ALTER TABLE。
	// DbConn.Exec 会主动失效缓存，这里故意走底层连接池，复现外部 DDL 后的陈旧列结构。
	cachedColumns, err := dst.Metadata().GetColumns("it_schema_evolve_tgt")
	require.NoError(t, err)
	require.Len(t, cachedColumns, 3)
	_, err = dst.GetDb().ExecContext(context.Background(), "ALTER TABLE it_schema_evolve_tgt DROP COLUMN amount")
	require.NoError(t, err)
	staleColumns, err := dst.Metadata().GetColumns("it_schema_evolve_tgt")
	require.NoError(t, err)
	require.Len(t, staleColumns, 3, "测试前置必须确实制造陈旧元数据缓存")

	app := &DataSyncAppImpl{Repo: &fakeDataSyncRepo{}}
	const taskID = uint64(9951)
	runID, ok := app.runGuard.AcquireWithRunId(taskID)
	require.True(t, ok)
	t.Cleanup(func() { app.runGuard.ReleaseWithRunId(taskID, runID) })

	task := &entity.DataSyncTask{
		Id:               taskID,
		TaskName:         "it-schema-evolve-auto",
		SyncMode:         entity.DataSyncModeIncrementalAppend,
		SchemaEvolveMode: entity.SchemaEvolveAuto,
		TargetTableName:  "it_schema_evolve_tgt",
		PageSize:         2,
		UpdField:         "id",
		UpdFieldVal:      "0",
		FieldMap:         `[{"src":"id","target":"id"},{"src":"name","target":"name"},{"src":"amount","target":"amount"}]`,
	}
	plan := newSyncQueryPlan("SELECT id, name, amount FROM it_schema_evolve_src", "where 1=1", "", "order by id asc")
	syncLog := &entity.DataSyncLog{RunId: runID}

	err = app.doDataSync(context.Background(), plan, task, src, dst, syncLog, &SyncMetrics{})
	require.NoError(t, err, syncLog.RunLog)
	assert.Equal(t, 1, syncLog.SchemaChanges)
	assert.Contains(t, syncLog.RunLog, "Schema自动适配: 跳过 1 个列映射")
	assert.Equal(t, 2, lcCount(t, dst, "it_schema_evolve_tgt"))
	assert.Equal(t, "2", task.UpdFieldVal)

	_, rows, err := dst.Query("SELECT id, name FROM it_schema_evolve_tgt ORDER BY id")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "one", rows[0]["name"])
	assert.Equal(t, "two", rows[1]["name"])
}
