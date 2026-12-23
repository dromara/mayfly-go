package persistence

import (
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
)

func InitIoc() {
	ioc.Register(newAlertRuleRepo())
	ioc.Register(newAlertEventRepo())
	ioc.Register(newAlertSilenceRepo())
	ioc.Register(newAlertEscalationRepo())
	ioc.Register(newAlertInhibitionRepo())
	ioc.Register(newAlertNotifyPolicyRepo())
	ioc.Register(newAlertNotifyLogRepo())
}

// alertListCond 告警配置类分页查询的公共条件：名称模糊、状态精确、关键字忽略大小写匹配名称/备注。
// rule/silence/escalation/notifyPolicy 共用同一口径，避免各仓储各写一份后过滤语义漂移。
func alertListCond(name string, status int8, keyword string) *model.QueryCond {
	qd := model.NewCond().
		Like("name", name).
		Eq("status", status)
	if keyword != "" {
		like := "%" + keyword + "%"
		qd.And("LOWER(name) LIKE LOWER(?) OR LOWER(remark) LIKE LOWER(?)", like, like)
	}
	return qd
}
