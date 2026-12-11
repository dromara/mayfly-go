package persistence

import (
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

func (r *alertNotifyPolicyRepoImpl) GetAlertNotifyPolicyList(condition *entity.AlertNotifyPolicyQuery, orderBy ...string) (*model.PageResult[*entity.AlertNotifyPolicy], error) {
	qd := model.NewCond().
		Like("name", condition.Name).
		Eq("status", condition.Status)

	keyword := condition.Keyword
	if keyword != "" {
		keyword = "%" + keyword + "%"
		qd.And("name like ? or remark like ?", keyword, keyword)
	}
	return r.PageByCond(qd, condition.PageParam)
}

func (r *alertNotifyPolicyRepoImpl) ListEnabled() ([]*entity.AlertNotifyPolicy, error) {
	return r.SelectByCond(model.NewCond().Eq("status", entity.AlertNotifyPolicyStatusEnable))
}
