package entity

import "mayfly-go/pkg/model"

// LabelQuery 标签查询条件
type LabelQuery struct {
	model.PageParam

	LabelKey string `json:"labelKey" form:"labelKey"` // 标签键过滤
}
