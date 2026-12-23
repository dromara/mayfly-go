package transfer

// 任务保存与启停回归：保存按模式归一目标身份，启停更新不能复用 Save 的连接探测逻辑。

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
)

type statusTestDbApp struct {
	DbApp
}

func (statusTestDbApp) GetDbConn(context.Context, string, string) (*dbi.DbConn, error) {
	return nil, errors.New("database unavailable")
}

type saveTestDbApp struct {
	DbApp
	codes map[string]bool
	types map[string]dbi.DbType
}

func (f saveTestDbApp) GetDbConn(_ context.Context, dbCode string, _ string) (*dbi.DbConn, error) {
	if !f.codes[dbCode] {
		return nil, errors.New("database not found")
	}
	return &dbi.DbConn{Info: &dbi.DbInfo{DbCode: dbCode, Type: f.types[dbCode]}}, nil
}

func TestResetStaleRunningTasksKeepsActiveRun(t *testing.T) {
	db := setupTransferLogDb(t)
	app := newLogTestApp()
	task := newTestTask(t, db)
	runId, ok := app.runGuard.AcquireWithRunId(task.Id)
	require.True(t, ok)

	require.NoError(t, app.resetStaleRunningTasks(context.Background()))
	var active entity.DbTransferTask
	require.NoError(t, db.First(&active, task.Id).Error)
	require.Equal(t, entity.DbTransferTaskRunStateRunning, active.RunningState)

	app.runGuard.ReleaseWithRunId(task.Id, runId)
	require.NoError(t, app.resetStaleRunningTasks(context.Background()))
	var stale entity.DbTransferTask
	require.NoError(t, db.First(&stale, task.Id).Error)
	require.Equal(t, entity.DbTransferTaskRunStateStop, stale.RunningState)
}

func TestStopUsesGuardWhenPersistedStateIsStale(t *testing.T) {
	db := setupTransferLogDb(t)
	app := newLogTestApp()
	task := newTestTask(t, db)
	require.NoError(t, db.Model(task).Update("running_state", entity.DbTransferTaskRunStateStop).Error)
	runId, ok := app.runGuard.AcquireWithRunId(task.Id)
	require.True(t, ok)
	defer app.runGuard.ReleaseWithRunId(task.Id, runId)

	require.NoError(t, app.Stop(context.Background(), task.Id))
	stopped, err := app.runGuard.IsStopRequested(task.Id, runId)
	require.NoError(t, err)
	require.True(t, stopped)
}

func TestChangeStatusDoesNotProbeDatabase(t *testing.T) {
	db := setupTransferLogDb(t)
	app := newLogTestApp()
	app.dbApp = statusTestDbApp{}

	now := time.Now()
	task := &entity.DbTransferTask{
		TaskName: "broken", TaskKey: "broken-status-test", SrcDbCode: "db_src", SrcDbName: "src",
		TargetDbCode: "db_dst", TargetDbName: "dst", TargetDbType: "postgres", Status: entity.DbTransferTaskStatusEnable,
		CreateTime: &now, UpdateTime: &now,
	}
	require.NoError(t, db.Create(task).Error)
	task.Status = entity.DbTransferTaskStatusDisable

	require.NoError(t, app.ChangeStatus(context.Background(), task))
	var persisted entity.DbTransferTask
	require.NoError(t, db.First(&persisted, task.Id).Error)
	require.Equal(t, entity.DbTransferTaskStatusDisable, persisted.Status)
}

func TestSaveDbTransferTaskDbModePersistsResourceCodes(t *testing.T) {
	db := setupTransferLogDb(t)
	app := newLogTestApp()
	app.dbApp = saveTestDbApp{
		codes: map[string]bool{"src-real": true, "target-real": true},
		types: map[string]dbi.DbType{"src-real": "mysql", "target-real": "pgsql"},
	}

	task := &entity.DbTransferTask{
		TaskName: "db-mode", Mode: entity.DbTransferTaskModeDb,
		SrcDbCode: "src-real", SrcDbName: "src",
		TargetDbCode: "target-real", TargetDbName: "dst", TargetDbType: "forged-type",
		Status: entity.DbTransferTaskStatusDisable, CronEnabled: entity.DbTransferTaskCronDisabled,
	}
	require.NoError(t, app.Save(context.Background(), task))

	var persisted entity.DbTransferTask
	require.NoError(t, db.First(&persisted, task.Id).Error)
	require.Equal(t, "src-real", persisted.SrcDbCode)
	require.Equal(t, "target-real", persisted.TargetDbCode)
	require.Equal(t, "pgsql", persisted.TargetDbType)
	require.NotEmpty(t, persisted.TaskKey)
}

func TestSaveDbTransferTaskFileModeClearsStaleTarget(t *testing.T) {
	db := setupTransferLogDb(t)
	app := newLogTestApp()
	app.dbApp = saveTestDbApp{codes: map[string]bool{"src-real": true, "target-real": true}}

	task := &entity.DbTransferTask{
		TaskName: "switch-to-file", TaskKey: "existing-key", Mode: entity.DbTransferTaskModeDb,
		SrcDbCode: "src-real", SrcDbName: "src",
		TargetDbCode: "target-real", TargetDbName: "dst", TargetDbType: "pgsql",
		Status: entity.DbTransferTaskStatusDisable, CronEnabled: entity.DbTransferTaskCronDisabled,
	}
	now := time.Now()
	task.CreateTime = &now
	task.UpdateTime = &now
	task.FillBaseInfo(nil)
	require.NoError(t, db.Create(task).Error)

	task.Mode = entity.DbTransferTaskModeFile
	task.TargetFileDbType = "mysql"
	task.SrcDbCode = "src-real"
	require.NoError(t, app.Save(context.Background(), task))

	var persisted entity.DbTransferTask
	require.NoError(t, db.First(&persisted, task.Id).Error)
	require.Equal(t, "src-real", persisted.SrcDbCode)
	require.Empty(t, persisted.TargetDbCode)
	require.Empty(t, persisted.TargetDbName)
	require.Empty(t, persisted.TargetDbType)
	require.Equal(t, "existing-key", persisted.TaskKey)
}

func TestSaveDbTransferTaskRejectsDbModeWithoutTarget(t *testing.T) {
	db := setupTransferLogDb(t)
	app := newLogTestApp()
	app.dbApp = saveTestDbApp{codes: map[string]bool{"src-real": true}}

	task := &entity.DbTransferTask{
		TaskName: "missing-target", Mode: entity.DbTransferTaskModeDb,
		SrcDbCode: "src-real", SrcDbName: "src", Status: entity.DbTransferTaskStatusDisable,
	}
	err := app.Save(context.Background(), task)
	require.ErrorContains(t, err, "target db is required")

	var count int64
	require.NoError(t, db.Model(&entity.DbTransferTask{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestSaveDbTransferTaskRejectsMissingResourceCode(t *testing.T) {
	setupTransferLogDb(t)
	app := newLogTestApp()
	app.dbApp = saveTestDbApp{codes: map[string]bool{}}

	task := &entity.DbTransferTask{
		TaskName: "missing-code", Mode: entity.DbTransferTaskModeFile, TargetFileDbType: "mysql",
		SrcDbCode: "src-real", SrcDbName: "src", Status: entity.DbTransferTaskStatusDisable,
	}
	err := app.Save(context.Background(), task)
	require.ErrorContains(t, err, "failed to connect to the source database")
}
