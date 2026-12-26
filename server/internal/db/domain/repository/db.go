package repository

import (
	"context"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type Db interface {
	base.Repo[*entity.Db]

	// GetPageList 分页获取数据信息列表
	GetPageList(ctx context.Context, condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error)

	// GetByCode 按资源编码取库记录（对象级策略以库编码为作用域引用，配置视图需反查 dbId）
	GetByCode(ctx context.Context, code string) (*entity.Db, error)
}
