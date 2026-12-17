package form

import "mayfly-go/pkg/utils/jsonx"

// DbTableAclForm 表访问控制表单。
//
// RoleIds 为空表示对所有账号生效（见 dto.TableAclVO 与 aclPolicyRecord 注释），因此这里不能加 required：
// 「只保护表、不区分角色」是最常用的一种配置。
//
// Id/DbId/RoleIds 用 jsonx 宽容类型：前端 json-bigint 会把超 2^53 的角色 id 回传成字符串，
// 只收 uint64 会让带大 id 角色的保存直接 500。
type DbTableAclForm struct {
	Id        jsonx.Uint64 `json:"id"`
	DbId      jsonx.Uint64 `binding:"required" json:"dbId"`
	TableName string       `binding:"required" json:"tableName"`
	// Effect 1 禁止（默认）/ 2 允许；缺省按禁止处理
	Effect  int8             `json:"effect"`
	RoleIds jsonx.Uint64List `json:"roleIds"`
	Remark  string           `json:"remark"`
}
