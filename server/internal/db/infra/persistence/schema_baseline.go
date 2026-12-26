package persistence

import (
	"context"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type schemaBaselineRepoImpl struct {
	base.RepoImpl[*entity.DbSchemaBaseline]
}

var _ repository.SchemaBaseline = (*schemaBaselineRepoImpl)(nil)

func newSchemaBaselineRepo() repository.SchemaBaseline {
	return &schemaBaselineRepoImpl{}
}

func (s *schemaBaselineRepoImpl) ListByDb(ctx context.Context, dbCode string, dbName string) ([]*entity.DbSchemaBaseline, error) {
	return s.SelectByCond(ctx, &entity.DbSchemaBaseline{DbCode: dbCode, Db: dbName})
}

// ListDbKeys 只取巡检定位与身份重建所需的列（基线行可能上千条，不拉指纹与明细）；
// 去重由调用方做，不在 SQL 里拼 DISTINCT，避开把原始片段塞进 Select 子句
func (s *schemaBaselineRepoImpl) ListDbKeys(ctx context.Context) ([]*entity.DbSchemaBaseline, error) {
	return s.SelectByCond(ctx, model.NewCond().Columns("db_code", "db", "instance_code", "creator_id", "creator"))
}

func (s *schemaBaselineRepoImpl) DriftStat(ctx context.Context, instanceCode string) (int64, int64, error) {
	baselineRows, err := s.CountByCond(ctx, model.NewCond().Eq("instance_code", instanceCode))
	if err != nil {
		return 0, 0, err
	}
	driftedRows, err := s.CountByCond(ctx, model.NewCond().Eq("instance_code", instanceCode).Eq("drifted", true))
	if err != nil {
		return 0, 0, err
	}
	return baselineRows, driftedRows, nil
}

func (s *schemaBaselineRepoImpl) DeleteByDb(ctx context.Context, dbCode string, dbName string) error {
	return s.DeleteByCond(ctx, model.NewCond().Eq("db_code", dbCode).Eq("db", dbName))
}
