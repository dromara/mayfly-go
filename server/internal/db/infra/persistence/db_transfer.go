package persistence

import (
	"context"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"strings"
)

type dbTransferTaskRepoImpl struct {
	base.RepoImpl[*entity.DbTransferTask]
}

var _ repository.DbTransferTask = (*dbTransferTaskRepoImpl)(nil)

func newDbTransferTaskRepo() repository.DbTransferTask {
	return &dbTransferTaskRepoImpl{}
}

// 分页获取数据迁移任务列表
func (d *dbTransferTaskRepoImpl) GetPageList(ctx context.Context, condition *entity.DbTransferTaskQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferTask], error) {
	qd := model.NewCond().
		Like("task_name", condition.Name).
		Eq("status", condition.Status).
		Eq("cron_enabled", condition.CronEnabled)
	if len(condition.AccessibleDbCodes) > 0 {
		// DB→File 只要求源库可达；历史文件任务 target_db_code 可能为空，仍按模式而不是该字段判定。
		// DB→DB 才要求两侧都可达，避免目标库无权时整条任务从列表消失。
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(condition.AccessibleDbCodes)), ",")
		args := make([]any, 0, len(condition.AccessibleDbCodes))
		for _, code := range condition.AccessibleDbCodes {
			args = append(args, code)
		}
		qd.In("src_db_code", condition.AccessibleDbCodes).
			And("(mode = ? OR target_db_code = '' OR target_db_code IN ("+placeholders+"))", append([]any{entity.DbTransferTaskModeFile}, args...)...)
	}
	return d.PageByCond(ctx, qd, condition.PageParam)
}

type dbTransferCheckpointRepoImpl struct {
	base.RepoImpl[*entity.DbTransferCheckpoint]
}

var _ repository.DbTransferCheckpoint = (*dbTransferCheckpointRepoImpl)(nil)

func newDbTransferCheckpointRepo() repository.DbTransferCheckpoint {
	return &dbTransferCheckpointRepoImpl{}
}

// GetByTaskId 获取指定任务的检查点，不存在返回nil
func (d *dbTransferCheckpointRepoImpl) GetByTaskId(ctx context.Context, taskId uint64) (*entity.DbTransferCheckpoint, error) {
	list, err := d.SelectByCond(ctx, model.NewCond().Eq("task_id", taskId))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

type dbTransferLogRepoImpl struct {
	base.RepoImpl[*entity.DbTransferLog]
}

var _ repository.DbTransferLog = (*dbTransferLogRepoImpl)(nil)

func newDbTransferLogRepo() repository.DbTransferLog {
	return &dbTransferLogRepoImpl{}
}

// transferLogListColumns 迁移执行日志列表需要查询的列，不含 run_log。
// 运行日志为追加式 text，单次执行可达数百 KB，列表页只需状态与指标，日志内容由调用方按日志 id 单独获取。
var transferLogListColumns = []string{
	"id", "create_time", "task_id", "mode", "purpose", "target_file", "err_text",
	"status", "duration_ms", "total_rows", "table_count",
}

// GetPageList 分页获取指定任务的日志列表
func (d *dbTransferLogRepoImpl) GetPageList(ctx context.Context, condition *entity.DbTransferLogQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferLog], error) {
	// task_id 用 EqStrict：调用方未传 taskId（零值）时按 task_id = 0 过滤返回空集，
	// 用 Eq 会因零值被忽略而不加条件，退化成跨任务的全量查询
	qd := model.NewCond().EqStrict("task_id", condition.TaskId).OrderBy(orderBy...)
	return d.PageByCond(ctx, qd, condition.PageParam, transferLogListColumns...)
}
