package persistence

import (
	"context"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type alertInhibitionRepoImpl struct {
	base.RepoImpl[*entity.AlertInhibition]
}

var _ repository.AlertInhibition = (*alertInhibitionRepoImpl)(nil)

func newAlertInhibitionRepo() repository.AlertInhibition {
	return &alertInhibitionRepoImpl{}
}

// alertInhibitionColumns 整表单覆盖式更新的列清单
var alertInhibitionColumns = []string{
	"name", "status", "remark", "source_match", "target_match", "equal",
	"update_time", "modifier_id", "modifier",
}

func (r *alertInhibitionRepoImpl) UpdateAllColumns(ctx context.Context, inhibition *entity.AlertInhibition) error {
	return r.UpdateById(ctx, inhibition, alertInhibitionColumns...)
}

func (r *alertInhibitionRepoImpl) GetAlertInhibitionList(ctx context.Context, condition *entity.AlertInhibitionQuery, orderBy ...string) (*model.PageResult[*entity.AlertInhibition], error) {
	qd := model.NewCond().
		Like("name", condition.Name).
		Eq("status", condition.Status)

	return r.PageByCond(ctx, qd, condition.PageParam)
}

func (r *alertInhibitionRepoImpl) ListEnabled(ctx context.Context) ([]*entity.AlertInhibition, error) {
	return r.SelectByCond(ctx, model.NewCond().Eq("status", entity.AlertInhibitionStatusEnable))
}
