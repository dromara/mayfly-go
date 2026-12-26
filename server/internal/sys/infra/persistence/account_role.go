package persistence

import (
	"context"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
)

type accountRoleRepoImpl struct {
	base.RepoImpl[*entity.AccountRole]
}

var _ repository.AccountRole = (*accountRoleRepoImpl)(nil)

func newAccountRoleRepo() repository.AccountRole {
	return &accountRoleRepoImpl{}
}

func (m *accountRoleRepoImpl) GetPageList(ctx context.Context, condition *entity.RoleAccountQuery, orderBy ...string) (*model.PageResult[*entity.AccountRolePO], error) {
	qd := gormx.NewQueryWithTableName("t_sys_account_role t").
		Joins("JOIN t_sys_account a ON t.account_id = a.id AND a.status = 1").
		WithCond(model.NewCond().Columns("t.creator, t.create_time, a.username, a.name AS account_name, a.status AS account_status, a.id AS account_id").
			EqStrict("a.is_deleted", model.ModelUndeleted).
			EqStrict("t.is_deleted", model.ModelUndeleted).
			RLike("a.username", condition.Username).
			RLike("a.name", condition.Name).
			Eq("t.role_id", condition.RoleId).
			OrderByDesc("t.id"))

	var res []*entity.AccountRolePO
	return qd.PageQuery(ctx, condition.PageParam, res)
}
