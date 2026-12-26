package persistence

import (
	"context"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type AccountRepoImpl struct {
	base.RepoImpl[*entity.Account]
}

var _ repository.Account = (*AccountRepoImpl)(nil)

func newAccountRepo() repository.Account {
	return &AccountRepoImpl{}
}

func (m *AccountRepoImpl) GetPageList(ctx context.Context, condition *entity.AccountQuery, orderBy ...string) (*model.PageResult[*entity.Account], error) {
	qd := model.NewCond().
		Like("name", condition.Name).
		Like("username", condition.Username).
		In("id", condition.Ids)
	return m.PageByCond(ctx, qd, condition.PageParam)
}
