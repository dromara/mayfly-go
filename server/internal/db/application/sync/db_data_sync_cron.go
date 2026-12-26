package sync

import (
	"context"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
)

func (app *DataSyncAppImpl) InitCronJob() {
	ctx := contextx.WithTraceId(context.Background())

	defer func() {
		if err := recover(); err != nil {
			logx.ErrorTraceContext(ctx, "the data synchronization task failed to initialize", err)
		}
	}()

	// 仅复位确认无人持有的任务；其他实例仍在运行的任务必须保留 Running 状态。
	if err := app.resetStaleRunningTasks(ctx); err != nil {
		logx.ErrorfContext(ctx, "failed to reset running data sync tasks on startup: %s", err.Error())
	}

	// 把进程重启前遗留的「执行中」同步日志置为失败：执行协程随进程退出，无人收尾的日志会永远停留在「执行中」
	if err := app.ResetStaleRunningSyncLogs(ctx); err != nil {
		logx.ErrorfContext(ctx, "failed to reset running sync logs on startup: %s", err.Error())
	}

	if err := app.CursorByCond(ctx, &entity.DataSyncTaskQuery{Status: entity.DataSyncTaskStatusEnable}, func(dst *entity.DataSyncTask) error {
		app.addCronJob(ctx, dst)
		return nil
	}); err != nil {
		logx.ErrorTraceContext(ctx, "the db data sync task failed to initialize: %v", err)
	}
}

func (app *DataSyncAppImpl) resetStaleRunningTasks(ctx context.Context) error {
	return app.CursorByCond(ctx, &entity.DataSyncTask{RunningState: entity.DataSyncTaskRunStateRunning}, func(task *entity.DataSyncTask) error {
		running, err := app.runGuard.IsRunning(task.Id)
		if err != nil {
			logx.ErrorfContext(ctx, "cannot confirm data sync task [%d] ownership on startup, keep state: %s", task.Id, err.Error())
			return nil
		}
		if running {
			return nil
		}
		upd := &entity.DataSyncTask{Id: task.Id, RunningState: entity.DataSyncTaskRunStateReady}
		return app.UpdateById(ctx, upd)
	})
}

// syncTaskScheduled 同步任务是否会被注册为定时任务：非启用态只解绑。
// 保存前的表达式校验与 addCronJob 的绑定判定共用此函数，避免两处口径漂移。
func syncTaskScheduled(taskEntity *entity.DataSyncTask) bool {
	return taskEntity.Status == entity.DataSyncTaskStatusEnable
}

func (app *DataSyncAppImpl) addCronJob(ctx context.Context, taskEntity *entity.DataSyncTask) {
	key := taskEntity.TaskKey
	if !syncTaskScheduled(taskEntity) {
		taskx.UnbindCronTask(key)
		return
	}

	taskId := taskEntity.Id
	logx.InfofContext(ctx, "start add the data sync task job: %s, cron[%s]", taskEntity.TaskName, taskEntity.TaskCron)
	if err := taskx.BindCronTask(key, taskEntity.TaskCron, true, func() {
		runCtx := contextx.WithLoginAccount(context.WithoutCancel(ctx), &model.LoginAccount{Id: taskEntity.CreatorId, Username: taskEntity.Creator})
		if err := app.Run(runCtx, taskId); err != nil {
			logx.ErrorfContext(ctx, "the data sync task failed to execute at a scheduled time: %s", err.Error())
		}
	}); err != nil {
		logx.ErrorTraceContext(ctx, "add db data sync job failed", err)
	}
}
