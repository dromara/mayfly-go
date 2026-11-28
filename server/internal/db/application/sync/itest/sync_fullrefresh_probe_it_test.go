//go:build it

package itest

// 全量刷新的目标保护不变量（真库：mysql 源 → pg 目标）。
//
// 源查询不可读时目标旧数据必须保留；更关键的是“首行可读、后续行失败”时，
// 目标事务内已经 DELETE/INSERT 的中间状态也必须整体回滚。
//
// 第一条用例用“源表不存在”覆盖早失败；第二条用 MySQL JSON_EXTRACT 在第二行报错，
// 稳定覆盖“探针已通过、目标事务已清表并写入首批、源读取中途失败”的真实窗口。

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/domain/entity"
)

func TestITFullRefreshAbortsBeforeClearWhenSourceUnreadable(t *testing.T) {
	app, src, dst := setupMode(t)

	// 目标表预置数据：它是否被清空是本次断言的核心
	mustExec(t, dst, fmt.Sprintf("INSERT INTO %s VALUES (100,'old_data',999)", quote(dst, modeItTgtTable)))
	require.Equal(t, 1, countRows(t, dst, modeItTgtTable))

	task := modeTask(entity.DataSyncModeFullRefresh)
	// 源查询指向不存在的表：探针必须在 TRUNCATE 之前执行并失败
	task.DataSQL = fmt.Sprintf("SELECT id, name, status FROM %s_missing", modeItSrcTable)

	err := app.SyncTask(context.Background(), task, src, dst, &entity.DataSyncLog{}, nil)
	require.Error(t, err, "源查询不可执行时必须失败")
	require.Equal(t, 1, countRows(t, dst, modeItTgtTable),
		"目标表必须未被清空：源不可读时不得开启破坏性清表")
}

// TestITFullRefreshSourceFailureRollsBackTarget 首行探针通过后，源查询在第二行失败。
// 此时目标事务已经执行 DELETE 并可能写入首批，但源失败必须让旧目标数据整体恢复。
func TestITFullRefreshSourceFailureRollsBackTarget(t *testing.T) {
	app, src, dst := setupMode(t)
	mustExec(t, src, fmt.Sprintf("INSERT INTO %s VALUES (1,'one',1),(2,'two',1),(3,'three',1)", modeItSrcTable))
	mustExec(t, dst, fmt.Sprintf("INSERT INTO %s VALUES (100,'old_data',999)", modeItTgtTable))

	task := modeTask(entity.DataSyncModeFullRefresh)
	task.PageSize = 1
	// MySQL JSON_EXTRACT 对非法 JSON 返回运行期错误；LIMIT 1 探针只读首行，
	// 真正查询读到第二行时才失败，稳定覆盖“清表后源中途失败”的窗口。
	task.DataSQL = fmt.Sprintf("SELECT id, name, status, JSON_EXTRACT(CASE WHEN id = 2 THEN '{bad' ELSE '{}' END, '$') AS probe FROM %s WHERE id > 0 ORDER BY id", modeItSrcTable)
	syncLog := &entity.DataSyncLog{}

	err := app.SyncTask(context.Background(), task, src, dst, syncLog, nil)
	require.Error(t, err)
	require.Contains(t, syncLog.RunLog, "已在事务内清空目标表", "用例必须确实进入过目标清表事务")
	require.Equal(t, []int64{100}, queryIds(t, dst, modeItTgtTable), "源中途失败时目标旧行必须整体恢复")
}
