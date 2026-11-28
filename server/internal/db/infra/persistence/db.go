package persistence

import (
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/gormx"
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
func (d *dbRepoImpl) GetPageList(condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error) {
	pd := model.NewCond().Eq("instance_id", condition.InstanceId).Eq("code", condition.Code).In("code", condition.Codes).Eq("id", condition.Id)
	list := []*entity.DbListPO{}
	return gormx.PageByCond(d.GetModel(), pd, condition.PageParam, list)
}
