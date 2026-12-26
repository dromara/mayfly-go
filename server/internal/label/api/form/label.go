package form

import "mayfly-go/pkg/utils/collx"

// LabelForm 标签保存表单
//
// labelKey / labelValue 创建后不可修改（仅用于新增与命中墓碑行时定位），
// 颜色、描述等展示配置放在 extra 中
type LabelForm struct {
	LabelKey   string  `json:"labelKey" binding:"required,max=100" msg:"required=标签键不能为空,max=标签键长度不能超过100个字符"`
	LabelValue string  `json:"labelValue" binding:"required,max=200" msg:"required=标签值不能为空,max=标签值长度不能超过200个字符"`
	Extra      collx.M `json:"extra"`
}

// LabelBindingForm 标签绑定项
// 同一批次的绑定必须使用相同的 targetType / targetCode（由应用层校验）
type LabelBindingForm struct {
	LabelId    uint64 `json:"labelId" binding:"required" msg:"required=标签ID不能为空"`
	TargetType string `json:"targetType" binding:"required,max=50" msg:"required=目标类型不能为空,max=目标类型长度不能超过50个字符"`
	TargetCode string `json:"targetCode" binding:"required,max=64" msg:"required=目标编码不能为空,max=目标编码长度不能超过64个字符"`
}
