package persistence

import (
	"context"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type dbAiTermRepoImpl struct {
	base.RepoImpl[*entity.DbAiTerm]
}

var _ repository.DbAiTerm = (*dbAiTermRepoImpl)(nil)

func newDbAiTermRepo() repository.DbAiTerm {
	return &dbAiTermRepoImpl{}
}

// ListByDb 取某库资源的全部词典条目
func (r *dbAiTermRepoImpl) ListByDb(ctx context.Context, dbCode string) ([]*entity.DbAiTerm, error) {
	return r.SelectByCond(ctx, model.NewCond().Eq("db_code", dbCode).OrderByAsc("term"))
}
