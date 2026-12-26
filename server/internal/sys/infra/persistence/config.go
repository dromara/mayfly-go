package persistence

import (
	"context"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
)

type configRepoImpl struct {
	base.RepoImpl[*entity.Config]
}

var _ repository.Config = (*configRepoImpl)(nil)

func newConfigRepo() repository.Config {
	return &configRepoImpl{}
}

func (m *configRepoImpl) GetPageList(ctx context.Context, condition *entity.Config, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.Config], error) {
	qd := model.NewCond().
		Like(gormx.QuoteIdent(gormx.DB(context.Background()), "key"), condition.Key).
		And("permission = 'all' OR LOWER(permission) LIKE LOWER(?)", "%"+condition.Permission+",%").
		OrderBy(orderBy...)
	return m.PageByCond(ctx, qd, pageParam)
}
