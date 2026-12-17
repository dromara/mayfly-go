package form

import "mayfly-go/pkg/utils/jsonx"

// DbColumnAclForm 列级访问控制表单。RoleIds 为空 = 所有账号（与表级同语义）。
// Id/DbId/RoleIds 用 jsonx 宽容类型：容忍前端 json-bigint 的字符串化大 id（同表级表单）。
type DbColumnAclForm struct {
	Id         jsonx.Uint64     `json:"id"`
	DbId       jsonx.Uint64     `binding:"required" json:"dbId"`
	TableName  string           `binding:"required" json:"tableName"`
	ColumnName string           `binding:"required" json:"columnName"`
	RoleIds    jsonx.Uint64List `json:"roleIds"`
	Remark     string           `json:"remark"`
}
