package persistence

import (
	"context"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type alertEscalationRepoImpl struct {
	base.RepoImpl[*entity.AlertEscalation]
}

var _ repository.AlertEscalation = (*alertEscalationRepoImpl)(nil)

func newAlertEscalationRepo() repository.AlertEscalation {
	return &alertEscalationRepoImpl{}
}

// alertEscalationColumns 整表单覆盖式更新的列清单（MatchLabels 为 gorm:"-" 瞬态字段不在其中）
var alertEscalationColumns = []string{
	"name", "status", "rules", "remark",
	"update_time", "modifier_id", "modifier",
}

func (r *alertEscalationRepoImpl) UpdateAllColumns(ctx context.Context, escalation *entity.AlertEscalation) error {
	return r.UpdateById(ctx, escalation, alertEscalationColumns...)
}

func (r *alertEscalationRepoImpl) GetAlertEscalationList(ctx context.Context, condition *entity.AlertEscalationQuery, orderBy ...string) (*model.PageResult[*entity.AlertEscalation], error) {
	qd := alertListCond(condition.Name, condition.Status, condition.Keyword)
	return r.PageByCond(ctx, qd, condition.PageParam)
}

func (r *alertEscalationRepoImpl) ListEnabled(ctx context.Context) ([]*entity.AlertEscalation, error) {
	return r.SelectByCond(ctx, model.NewCond().Eq("status", entity.AlertEscalationStatusEnable))
}
