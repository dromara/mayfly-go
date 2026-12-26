package persistence

import (
	"context"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"time"
)

type alertSilenceRepoImpl struct {
	base.RepoImpl[*entity.AlertSilence]
}

var _ repository.AlertSilence = (*alertSilenceRepoImpl)(nil)

func newAlertSilenceRepo() repository.AlertSilence {
	return &alertSilenceRepoImpl{}
}

// alertSilenceColumns 整表单覆盖式更新的列清单（MatchLabels 为 gorm:"-" 瞬态字段不在其中）
var alertSilenceColumns = []string{
	"name", "status", "start_time", "end_time", "remark",
	"update_time", "modifier_id", "modifier",
}

func (r *alertSilenceRepoImpl) UpdateAllColumns(ctx context.Context, silence *entity.AlertSilence) error {
	return r.UpdateById(ctx, silence, alertSilenceColumns...)
}

func (r *alertSilenceRepoImpl) GetAlertSilenceList(ctx context.Context, condition *entity.AlertSilenceQuery, orderBy ...string) (*model.PageResult[*entity.AlertSilence], error) {
	qd := alertListCond(condition.Name, condition.Status, condition.Keyword)
	return r.PageByCond(ctx, qd, condition.PageParam)
}

func (r *alertSilenceRepoImpl) ListActive(ctx context.Context) ([]*entity.AlertSilence, error) {
	now := time.Now()
	return r.SelectByCond(ctx, model.NewCond().
		Eq("status", entity.AlertSilenceStatusEnable).
		And("start_time <= ?", now).
		And("end_time >= ?", now))
}
