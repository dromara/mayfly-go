package repository

import (
	"context"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type DbTransferTask interface {
	base.Repo[*entity.DbTransferTask]

	// 分页获取数据迁移任务列表
	GetPageList(ctx context.Context, condition *entity.DbTransferTaskQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferTask], error)
}

// DbTransferCheckpoint 迁移断点续传检查点仓储
type DbTransferCheckpoint interface {
	base.Repo[*entity.DbTransferCheckpoint]

	// GetByTaskId 获取指定任务的检查点，不存在返回nil
	GetByTaskId(ctx context.Context, taskId uint64) (*entity.DbTransferCheckpoint, error)
}

// DbTransferLog 迁移任务执行日志仓储
type DbTransferLog interface {
	base.Repo[*entity.DbTransferLog]

	// GetPageList 分页获取指定任务的日志列表
	GetPageList(ctx context.Context, condition *entity.DbTransferLogQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferLog], error)
}
