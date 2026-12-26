package transfer

import (
	"context"
	"time"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/scheduler"
	"mayfly-go/pkg/taskx"
)

// 迁移任务的定时调度与运行态控制。

func (app *DbTransferAppImpl) Stop(ctx context.Context, taskId uint64) error {
	task, err := app.GetById(ctx, taskId)
	if err != nil {
		return errorx.NewBiz("task not found")
	}

	running, err := app.runGuard.IsRunning(taskId)
	if err != nil {
		return err
	}
	if !running {
		return errorx.NewBiz("the task is not being executed")
	}
	// 先发停止意图，再落任务状态：Redis 无法确认时不能把任务标成“已停止”。
	if err := app.runGuard.RequestStop(taskId); err != nil {
		return err
	}
	task.RunningState = entity.DbTransferTaskRunStateStop
	return app.UpdateById(ctx, task)
}

func (d *DbTransferAppImpl) TimerDeleteTransferFile() {
	ctx := contextx.WithTraceId(context.Background())
	logx.DebugContext(ctx, "start deleting transfer files periodically...")
	if _, err := scheduler.AddFun("@every 100m", func() {
		defer gox.Recover()
		dts, err := d.ListByCond(ctx, model.NewCond().Eq("mode", entity.DbTransferTaskModeFile).Ge("file_save_days", 1))
		if err != nil {
			logx.ErrorfContext(ctx, "the task to periodically get database transfer to file failed: %s", err.Error())
			return
		}
		for _, dt := range dts {
			needDelFiles, err := d.transferFileApp.ListByCond(ctx, model.NewCond().Eq("task_id", dt.Id).Le("create_time", time.Now().AddDate(0, 0, -dt.FileSaveDays)))
			if err != nil {
				logx.ErrorfContext(ctx, "failed to obtain the transfer file periodically: %s", err.Error())
				continue
			}
			for _, nf := range needDelFiles {
				if err := d.transferFileApp.Delete(context.Background(), nf.Id); err != nil {
					logx.ErrorfContext(ctx, "failed to delete transfer files periodically: %s", err.Error())
				}
			}
		}
	}); err != nil {
		logx.ErrorTraceContext(ctx, "add transfer file cleanup cron job failed", err)
	}
}

// transferTaskScheduled 迁移任务是否会被注册为定时任务：需同时满足任务启用与开启定时调度。
// 保存前的表达式校验与 addCronJob 的绑定判定共用此函数，避免两处口径漂移。
func transferTaskScheduled(taskEntity *entity.DbTransferTask) bool {
	return taskEntity.Status == entity.DbTransferTaskStatusEnable && taskEntity.CronEnabled == entity.DbTransferTaskCronEnabled
}

func (app *DbTransferAppImpl) addCronJob(ctx context.Context, taskEntity *entity.DbTransferTask) {
	key := taskEntity.TaskKey
	if !transferTaskScheduled(taskEntity) {
		taskx.UnbindCronTask(key)
		return
	}

	taskId := taskEntity.Id
	// 统一内核：移除旧绑定后按状态注册新任务
	if err := taskx.BindCronTask(key, taskEntity.Cron, true, func() {
		runCtx := contextx.WithLoginAccount(context.WithoutCancel(ctx), &model.LoginAccount{Id: taskEntity.CreatorId, Username: taskEntity.Creator})
		logx.InfofContext(runCtx, "start the transfer task: %d", taskId)
		if _, err := app.Run(runCtx, taskId); err != nil {
			logx.WarnContext(ctx, err.Error())
		}
	}); err != nil {
		logx.ErrorTraceContext(ctx, "add db transfer cron job failed", err)
	}
}

// IsRunning 判断任务是否执行中（供api层查询展示）
func (app *DbTransferAppImpl) IsRunning(taskId uint64) (bool, error) {
	return app.runGuard.IsRunning(taskId)
}
