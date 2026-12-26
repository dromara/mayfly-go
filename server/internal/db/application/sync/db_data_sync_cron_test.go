package sync

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/model"
)

type stubCronSyncTaskRepo struct {
	*base.RepoImpl[*entity.DataSyncTask]
}

func (s *stubCronSyncTaskRepo) GetPageList(context.Context, *entity.DataSyncTaskQuery, ...string) (*model.PageResult[*entity.DataSyncTask], error) {
	return nil, nil
}

func TestResetStaleRunningTasksKeepsActiveRun(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&entity.DataSyncTask{}))
	prev := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = prev })

	app := &DataSyncAppImpl{AppImpl: base.AppImpl[*entity.DataSyncTask, repository.DataSyncTask]{
		Repo: &stubCronSyncTaskRepo{RepoImpl: &base.RepoImpl[*entity.DataSyncTask]{}},
	}}
	task := &entity.DataSyncTask{TaskName: "active", TaskKey: "active", RunningState: entity.DataSyncTaskRunStateRunning}
	task.FillBaseInfo(nil)
	require.NoError(t, db.Create(task).Error)
	runId, ok := app.runGuard.AcquireWithRunId(task.Id)
	require.True(t, ok)

	require.NoError(t, app.resetStaleRunningTasks(context.Background()))
	var active entity.DataSyncTask
	require.NoError(t, db.First(&active, task.Id).Error)
	require.Equal(t, entity.DataSyncTaskRunStateRunning, active.RunningState)

	app.runGuard.ReleaseWithRunId(task.Id, runId)
	require.NoError(t, app.resetStaleRunningTasks(context.Background()))
	var stale entity.DataSyncTask
	require.NoError(t, db.First(&stale, task.Id).Error)
	require.Equal(t, entity.DataSyncTaskRunStateReady, stale.RunningState)
}
