package persistence

import (
	"context"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
)

type dbRepoImpl struct {
	base.RepoImpl[*entity.Db]
}

var _ repository.Db = (*dbRepoImpl)(nil)

func newDbRepo() repository.Db {
	return &dbRepoImpl{}
}

// GetPageList 分页获取数据库信息列表
// GetByCode 按 code 精确查询库资源：code 是业务唯一身份，命中多条属数据不一致，
// 必须返回业务错误并记录告警，不得取首条（设计约束）
func (d *dbRepoImpl) GetByCode(ctx context.Context, code string) (*entity.Db, error) {
	if code == "" {
		return nil, nil
	}
	dbs, err := d.SelectByCond(ctx, model.NewCond().Eq("code", code))
	if err != nil {
		return nil, err
	}
	if len(dbs) == 0 {
		return nil, nil
	}
	if len(dbs) > 1 {
		logx.Warnf("db code %q matched %d rows, data inconsistent", code, len(dbs))
		return nil, errorx.NewBizf("db code %q matched multiple rows", code)
	}
	return dbs[0], nil
}

func (d *dbRepoImpl) GetPageList(ctx context.Context, condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error) {
	pd := model.NewCond().Eq("instance_code", condition.InstanceCode).Eq("code", condition.Code).In("code", condition.Codes).Eq("id", condition.Id)
	list := []*entity.DbListPO{}
	return gormx.PageByCond(ctx, d.GetModel(), pd, condition.PageParam, list)
}
