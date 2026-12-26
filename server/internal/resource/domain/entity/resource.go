// Package entity 定义运维资源统一模型（t_resource 及其派生表）的持久化实体。
//
// 注意：这里的 Resource 是「运维资源」，与 server/internal/sys/domain/entity/resource.go
// （菜单/按钮权限，表 t_sys_resource）没有关系。
package entity

import (
	"crypto/sha256"
	"encoding/hex"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
)

const (
	// StatusEnable 启用
	StatusEnable int8 = 1
	// StatusDisable 停用
	StatusDisable int8 = -1

	// ExtraCustomKey extra 中承载用户自定义属性的保留命名空间
	ExtraCustomKey = "custom"

	// TableNameResource 资源主表
	TableNameResource = "t_resource"
)

// CustomExtra 返回 extra 中用户自定义属性命名空间（extra.custom 对象）；不存在返回 nil。
//
// 自定义属性统一落在 extra.custom 下，与内置属性顶层键隔离：内置属性由类型定义声明、
// 自定义属性由 t_resource_attr_def 声明，两者命名空间互不干扰。
func CustomExtra(extra collx.M) map[string]any {
	if extra == nil {
		return nil
	}
	v, ok := extra[ExtraCustomKey]
	if !ok || v == nil {
		return nil
	}
	switch c := v.(type) {
	case map[string]any:
		return c
	case collx.M:
		return map[string]any(c)
	}
	return nil
}

// ResourcePublic 资源主表公开列投影（t_resource 中可安全读取、不含密文列的字段集合）。
//
// 它同时是 Resource 的嵌入基座，作为「公开字段的唯一声明处」：
//   - 列表 / 普通详情等只读查询直接以 *ResourcePublic（或切片）作为查询结果类型，
//     GORM 按结构体字段自动生成 SELECT 列，天然不读取 secret_attrs 密文列；
//   - 新增/调整公开字段只需改本结构体，无需同步维护任何列名清单，也不会出现
//     「加了字段却忘记加进列清单导致查询结果缺列」的漂移问题；
//   - 内部列（identity_key / alive_token / 密文）与 SecretKeys 均标 json:"-"，
//     对外接口统一走 dto.ResourceVO。
type ResourcePublic struct {
	// 审计列与逻辑删除（嵌入基座 model.Model：id/is_deleted/delete_time/create_time/
	// creator_id/creator/update_time/modifier_id/modifier）
	model.Model
	// 扩展属性列（列名 extra，JSON 对象）：顶层键为内置属性值，custom 对象为用户自定义属性值。
	// 复用基座 model.ExtraData，列在迁移建表时为 text（不设长度上限），
	// 避免自定义属性/嵌套结构被 varchar 截断
	model.ExtraData

	// Type 资源类型数值（consts.ResourceType*）：决定表单 schema、权限码与能力位，
	// 保存后不可修改（改类型等于换一条资源）
	Type int8 `json:"type" gorm:"not null;index:idx_resource_type;uniqueIndex:uniq_resource_identity,priority:1"`
	// Code 资源对外唯一身份：服务端按类型前缀 + 10 位随机串生成，保存后不可修改；
	// 所有引用（标签、凭证、任务、告警、AI 目录）只认它，不认内部行 id
	Code string `json:"code" gorm:"size:32;not null;uniqueIndex:uniq_resource_code"`
	// Name 资源显示名（与标签树节点名同步）
	Name string `json:"name" gorm:"size:255;not null"`
	// Variant 子类型（如机器的 ssh/rdp、db 的 mysql/oracle）：决定条件属性显隐与连接方式
	Variant string `json:"variant" gorm:"size:32;not null;default:'';index:idx_resource_type_variant,priority:2"`
	// Host 连接地址（mongo 为不含 userinfo 的 URI，容器为 socket 地址）
	Host string `json:"host" gorm:"size:500;not null;default:''"`
	// Port 连接端口；无端口语义的类型（容器/mongo URI）保持 0
	Port int `json:"port" gorm:"not null;default:0"`
	// SshTunnelMachineCode 借用的 SSH 隧道机器 code；空串表示直连。
	// 只能指向 Capabilities.TunnelProvider=true 的存活资源，且不得成环
	SshTunnelMachineCode string `json:"sshTunnelMachineCode" gorm:"size:32;not null;default:'';index:idx_resource_tunnel"`
	// Status 启停状态（1 启用 / -1 停用），只能经启停接口修改，保存请求携带即报错
	Status int8 `json:"status" gorm:"not null;default:1"`
	// IdentityKey 内部列：身份指纹（类型 + 身份属性归一化后的哈希），用于同类型去重。
	// 不得出现在 API 响应中
	IdentityKey string `json:"-" gorm:"size:64;not null;default:'';uniqueIndex:uniq_resource_identity,priority:2"`
	// AliveToken 内部列：存活行为 0，软删行为自身 id。
	// 与 (type, identity_key) 组成唯一索引：软删行退出唯一约束，同身份资源才能重新录入
	AliveToken uint64 `json:"-" gorm:"not null;default:0;uniqueIndex:uniq_resource_identity,priority:3"`
	// Remark 备注
	Remark string `json:"remark" gorm:"size:255;not null;default:''"`
	// SecretKeys 内部列：已配置敏感属性的键名列表（用于回显「已配置」而不暴露密文）
	SecretKeys string `json:"-" gorm:"type:text"`
}

// TableName 资源主表（投影与完整实体同表）
func (*ResourcePublic) TableName() string { return TableNameResource }

// ToResource 由公开列投影还原为完整实体（密文列为空），供只读查询结果统一转换
func (p *ResourcePublic) ToResource() *Resource {
	if p == nil {
		return nil
	}
	return &Resource{ResourcePublic: *p}
}

// Resource 运维资源主表完整实体（t_resource）。
//
// 在公开列投影 ResourcePublic 之上仅追加密文列 secret_attrs：
// 公开字段的声明、注释与 GORM 列/索引标签全部收敛在 ResourcePublic，避免两处字段定义漂移。
//
// 关于 extra 的写入语义：统一资源模型采用 JSON merge-patch（键缺省保留、显式 null 删除、
// 0/false/"" 为合法值原样落库），由应用层 mergeExtra 完成；基座 SetExtraValue 的「零值删键」
// 语义不适用于资源属性，资源模块不使用该方法写入。
type Resource struct {
	ResourcePublic

	// SecretAttrs 内部列：敏感属性密文 JSON（口令、私钥、TLS 材料等）。
	// 列表/详情一律不读取该列，只能经资源模块的解密入口按需取用
	SecretAttrs string `json:"-" gorm:"type:text"`
}

// TableName 资源主表
func (*Resource) TableName() string { return TableNameResource }

// ResourceSnapshot 稳定的资源语义快照：业务模块的领域投影只持有它，不感知持久化细节。
//
// 字段语义与 Resource 同名业务列一致；刻意不含内部列（id/identity_key/alive_token/密文）
// 与自定义属性，避免持久化细节泄漏到业务模块。
type ResourceSnapshot struct {
	// Type 资源类型数值
	Type int8 `json:"type"`
	// Code 资源对外唯一身份
	Code string `json:"code"`
	// Name 显示名
	Name string `json:"name"`
	// Variant 子类型
	Variant string `json:"variant"`
	// Host 连接地址
	Host string `json:"host"`
	// Port 连接端口
	Port int `json:"port"`
	// SshTunnelMachineCode 隧道机器 code（空串为直连）
	SshTunnelMachineCode string `json:"sshTunnelMachineCode"`
	// Status 启停状态
	Status int8 `json:"status"`
	// Remark 备注
	Remark string `json:"remark"`
	// SecretHash 敏感属性密文列的 sha256 摘要（无密文时空串）：不含密文本体与明文，
	// 仅供连接配置指纹计算——口令/证书材料变化必须使池键失效，仅靠 AfterSave 关池在
	// 关池失败/多实例场景不可靠
	SecretHash string `json:"-"`
	// Extra 内置属性顶层键（不含 custom）
	Extra map[string]any `json:"extra"`
}

// ToSnapshot 转为稳定语义快照（Extra 不含 custom 与内部列，仅内置属性顶层键）。
// 深拷贝扩展属性，避免调用方持有快照时与实体共享嵌套对象/列表引用。
func (r *Resource) ToSnapshot() *ResourceSnapshot {
	extra := r.Extra.Clone()
	delete(extra, ExtraCustomKey)
	var secretHash string
	if r.SecretAttrs != "" {
		sum := sha256.Sum256([]byte(r.SecretAttrs))
		secretHash = hex.EncodeToString(sum[:])
	}
	return &ResourceSnapshot{
		Type:                 r.Type,
		Code:                 r.Code,
		Name:                 r.Name,
		Variant:              r.Variant,
		Host:                 r.Host,
		Port:                 r.Port,
		SshTunnelMachineCode: r.SshTunnelMachineCode,
		Status:               r.Status,
		Remark:               r.Remark,
		SecretHash:           secretHash,
		Extra:                extra,
	}
}
