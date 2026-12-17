package entity

import "mayfly-go/pkg/model"

// PolicyQuery 策略配置面的查询条件。
//
// 每个维度都是「传了才过滤」：零值跳过是刻意的（不填即看全量），因此取值域不能把 0 当
// 合法业务值——资源类型从 1 起编号，scopeType=0 天然表示「不限」。
//
// 字段必须成对声明 json 与 form：列表接口走 rc.BindQuery，Gin 只认 form tag，缺了它会
// 静默退回字段名（大小写敏感），条件绑不进来而接口照返 200，界面上的搜索框就成了摆设。
type PolicyQuery struct {
	model.PageParam

	// ScopeType 作用域资源类型（consts.ResourceType*），0 表示不限
	ScopeType int8 `json:"scopeType" form:"scopeType"`
	// ScopeRef 作用域引用，按存储值精确匹配（标签路径策略不做子树展开）
	ScopeRef string `json:"scopeRef" form:"scopeRef"`
	// ObjectKind 对象种类注册键
	ObjectKind string `json:"objectKind" form:"objectKind"`
	// Effect 效果（allow/deny）
	Effect Effect `json:"effect" form:"effect"`
	// SubjectType 主体类型（account/team/role/all）
	SubjectType SubjectType `json:"subjectType" form:"subjectType"`
	// Status 启用/禁用（见 PolicyStatusEnabled / PolicyStatusDisabled），0 表示不限。
	// 取值必须避开零值：否则「只看启用」与「没选状态」无法区分
	Status int8 `json:"status" form:"status"`
	// Keyword 按对象名模式或备注模糊匹配
	Keyword string `json:"keyword" form:"keyword"`
}
