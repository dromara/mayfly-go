package persistence

import (
	"context"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type roleRepoImpl struct {
	base.RepoImpl[*entity.Role]
}

var _ repository.Role = (*roleRepoImpl)(nil)

func newRoleRepo() repository.Role {
	return &roleRepoImpl{}
}

func (m *roleRepoImpl) GetPageList(ctx context.Context, condition *entity.RoleQuery, orderBy ...string) (*model.PageResult[*entity.Role], error) {
	qd := model.NewCond().
		Like("name", condition.Name).
		Like("code", condition.Code).
		In("id", condition.Ids).
		NotIn("id", condition.NotIds).
		OrderBy(orderBy...)
	return m.PageByCond(ctx, qd, condition.PageParam)
}

func (m *roleRepoImpl) ListByQuery(ctx context.Context, condition *entity.RoleQuery) ([]*entity.Role, error) {
	qd := model.NewCond().
		Like("name", condition.Name).
		Like("code", condition.Code).
		In("id", condition.Ids).
		NotIn("id", condition.NotIds).
		OrderByDesc("id")
	return m.SelectByCond(ctx, qd)
}
