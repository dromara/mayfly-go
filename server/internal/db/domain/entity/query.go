package entity

import "mayfly-go/pkg/model"

type DataSyncTaskQuery struct {
	model.PageParam

	Name   string             `json:"name" form:"name"`
	Status DataSyncTaskStatus `json:"status" form:"status"`
	// AccessibleDbCodes 由 API 按当前账号可达库集合注入；源与目标都必须落在集合内。
	// gorm:"-"：该字段不是表列，且切片字段会让 GORM 的结构体条件解析报错
	// （Where(&DataSyncTaskQuery{...}) 直接失败），必须显式排除。
	AccessibleDbCodes []string `json:"-" form:"-" gorm:"-"`
}
type DataSyncLogQuery struct {
	model.PageParam

	TaskId uint64 `json:"taskId" form:"taskId"`
}

type DbTransferTaskQuery struct {
	model.PageParam

	Name        string              `json:"name" form:"name"`
	Status      TransferTaskStatus  `json:"status" form:"status"`
	CronEnabled TransferCronEnabled `json:"cronEnabled" form:"cronEnabled"`
	// AccessibleDbCodes 由 API 按当前账号可达库集合注入；源与目标都必须落在集合内。
	// gorm:"-"：该字段不是表列，且切片字段会让 GORM 的结构体条件解析报错
	// （Where(&DbTransferTaskQuery{...}) 直接失败），必须显式排除。
	AccessibleDbCodes []string `json:"-" form:"-" gorm:"-"`
}
type DbTransferFileQuery struct {
	model.PageParam

	TaskId uint64 `json:"taskId" form:"taskId"`
	Name   string `json:"name" form:"name"`
}

type DbTransferLogQuery struct {
	model.PageParam

	TaskId uint64 `json:"taskId" form:"taskId"`
}

// 数据库查询实体，不与数据库表字段一一对应
type DbQuery struct {
	model.PageParam

	Id           uint64 `form:"id"`
	TagPath      string `form:"tagPath"`
	Code         string `json:"code" form:"code"`
	Codes        []string
	InstanceCode string `json:"instanceCode" form:"instanceCode"`
}

type DbSQLExecQuery struct {
	model.PageParam

	Id         uint64 `json:"id" form:"id"`
	DbCode     string `json:"dbCode" form:"dbCode"`
	Db         string `json:"db" form:"db"`
	Table      string `json:"table" form:"table"`
	Type       int8   `json:"type" form:"type"` // 类型
	FlowBizKey string `json:"flowBizKey" form:"flowBizKey"`
	Keyword    string `json:"keyword" form:"keyword"`
	StartTime  string `json:"startTime" form:"startTime"`
	EndTime    string `json:"endTime" form:"endTime"`

	Status []int8

	// CreatorId 操作人筛选（审计页按人捞记录）
	CreatorId uint64 `json:"creatorId" form:"creatorId"`

	// ScopeDbCodes 可见库范围，由 API 按登录账号的资源权限解析后注入。
	//
	// 执行记录含 SQL 原文与行级旧/新值（真实业务数据），不能只凭「已登录」就全量可见。
	// 仓储层在集合为空时直接返回空页（fail-closed）：调用方忘了注入时退化为「看不到」，
	// 而不是退化成「看全部」。
	// gorm:"-"：该字段不是表列，且切片字段会让 GORM 的结构体条件解析报错，必须显式排除。
	ScopeDbCodes []string `json:"-" gorm:"-"`

	// DeniedTables 由 API 按当前账号的表级 ACL 预先计算；仓储在分页前排除这些表，
	// 避免“先分页再过滤”造成 Total 错误与后续页记录不可达。key 为 dbCode，value 为小写表名。
	DeniedTables map[string][]string `json:"-" gorm:"-"`
}
