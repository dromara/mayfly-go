package entity

import (
	"mayfly-go/pkg/model"
)

// LabelBinding 标签绑定关系表
// 通过 label_id 关联 t_label，绑定到各类目标实体（运维资源、告警规则等）。
//
// 目标标识统一使用 target_code 字符串（旧数字 target_id 已在 v1_13 迁移中删除）：
//   - 运维资源：target_type='resource'，target_code=统一资源 code
//   - 非资源目标（告警规则等）：保留各自 target_type，target_code=十进制 id 字符串
//
// 唯一约束 idx_lb_unique_code(label_id, target_type, target_code) 对墓碑行同样生效。
type LabelBinding struct {
	model.Model

	LabelId    uint64 `json:"labelId" gorm:"not null;index:idx_lb_label;uniqueIndex:idx_lb_unique_code;comment:标签 ID"`
	TargetType string `json:"targetType" gorm:"size:50;not null;uniqueIndex:idx_lb_unique_code;comment:目标类型"`
	TargetCode string `json:"targetCode" gorm:"size:64;not null;default:'';index:idx_lb_target;uniqueIndex:idx_lb_unique_code;comment:目标编码"`
}

func (l *LabelBinding) TableName() string {
	return "t_label_binding"
}

// 目标类型常量
const (
	// LabelTargetResource 运维资源（统一资源模型；target_code 为资源 code）
	LabelTargetResource = "resource"

	LabelTargetAlertRule             = "alert_rule"
	LabelTargetAlertSilence          = "alert_silence"
	LabelTargetAlertInhibition       = "alert_inhibition"
	LabelTargetAlertInhibitionSource = "alert_inhibition_source"
	LabelTargetAlertInhibitionTarget = "alert_inhibition_target"
	LabelTargetAlertEscalation       = "alert_escalation"
	LabelTargetAlertNotifyPolicy     = "alert_notify_policy"
)
