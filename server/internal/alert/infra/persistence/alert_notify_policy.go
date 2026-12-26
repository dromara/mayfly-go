package persistence

import (
	"context"
	"mayfly-go/internal/alert/domain/entity"
	"mayfly-go/internal/alert/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type alertNotifyPolicyRepoImpl struct {
	base.RepoImpl[*entity.AlertNotifyPolicy]
}

var _ repository.AlertNotifyPolicy = (*alertNotifyPolicyRepoImpl)(nil)

func newAlertNotifyPolicyRepo() repository.AlertNotifyPolicy {
	return &alertNotifyPolicyRepoImpl{}
}

// alertNotifyPolicyColumns 整表单覆盖式更新的列清单（MatchLabels 为 gorm:"-" 瞬态字段不在其中）
var alertNotifyPolicyColumns = []string{
	"name", "status", "channel_ids", "receiver_ids", "repeat_interval", "remark",
	"update_time", "modifier_id", "modifier",
}

func (r *alertNotifyPolicyRepoImpl) UpdateAllColumns(ctx context.Context, policy *entity.AlertNotifyPolicy) error {
	return r.UpdateById(ctx, policy, alertNotifyPolicyColumns...)
}

func (r *alertNotifyPolicyRepoImpl) GetAlertNotifyPolicyList(ctx context.Context, condition *entity.AlertNotifyPolicyQuery, orderBy ...string) (*model.PageResult[*entity.AlertNotifyPolicy], error) {
	qd := alertListCond(condition.Name, condition.Status, condition.Keyword)
	return r.PageByCond(ctx, qd, condition.PageParam)
}

func (r *alertNotifyPolicyRepoImpl) ListEnabled(ctx context.Context) ([]*entity.AlertNotifyPolicy, error) {
	return r.SelectByCond(ctx, model.NewCond().Eq("status", entity.AlertNotifyPolicyStatusEnable))
}
