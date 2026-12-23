package dto

// 表/列访问控制的配置视图。
//
// 统一到对象级策略后，这两类规则不再有独立存储：它们是 db 模块在
// t_resource_policy 上的两个视图（db.table / db.column），字段与既有前端契约保持一致。
const (
	// AclEffectDeny 黑名单：命中的账号不能访问该表
	AclEffectDeny int8 = 1
	// AclEffectAllow 白名单：该库存在任何一条 allow 策略时切到「默认拒绝」
	AclEffectAllow int8 = 2
)

// TableAclVO 表访问控制条目（视图，非存储模型）
type TableAclVO struct {
	Id      uint64   `json:"id"`
	DbCode  string   `json:"dbCode"`
	Table   string   `json:"tableName"`
	Effect  int8     `json:"effect"`
	RoleIds []uint64 `json:"roleIds"`
	Remark  string   `json:"remark"`
}

// ColumnAclVO 列访问控制条目（视图，非存储模型）
type ColumnAclVO struct {
	Id      uint64   `json:"id"`
	DbCode  string   `json:"dbCode"`
	Table   string   `json:"tableName"`
	Column  string   `json:"columnName"`
	RoleIds []uint64 `json:"roleIds"`
	Remark  string   `json:"remark"`
}
