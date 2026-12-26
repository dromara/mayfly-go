package dto

import (
	"mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/model"
	"time"
)

// SaveReq 资源保存请求（新增/修改共用；新增 code 必须为空，修改按 code 定位）
type SaveReq struct {
	Type                 int8                          `json:"type"`
	Code                 string                        `json:"code"`
	Name                 string                        `json:"name" binding:"max=255" msg:"max=资源名称长度不能超过255个字符"`
	Variant              string                        `json:"variant"`
	Host                 string                        `json:"host"`
	Port                 int                           `json:"port"`
	SshTunnelMachineCode string                        `json:"sshTunnelMachineCode"`
	Remark               string                        `json:"remark"`
	Extra                map[string]any                `json:"extra"`
	Secrets              map[string]string             `json:"secrets"`
	SecretsClear         []string                      `json:"secretsClear"`
	SchemaVersion        *model.Int64                  `json:"schemaVersion"`
	AuthCerts            []*tagentity.ResourceAuthCert `json:"authCerts" binding:"dive"`
	Tags                 []string                      `json:"tags"`
	// Status 显式携带直接报错：状态只能走启停接口
	Status *int8 `json:"status"`
}

// TestConnReq 测试连接请求（已存在资源传 type+code，表单作为覆盖层做 dry-run 合并，不落库）
type TestConnReq struct {
	Type                 int8                          `json:"type"`
	Code                 string                        `json:"code"`
	Name                 string                        `json:"name" binding:"max=255" msg:"max=资源名称长度不能超过255个字符"`
	Variant              string                        `json:"variant"`
	Host                 *string                       `json:"host"`
	Port                 *int                          `json:"port"`
	SshTunnelMachineCode *string                       `json:"sshTunnelMachineCode"`
	Remark               string                        `json:"remark"`
	Extra                map[string]any                `json:"extra"`
	Secrets              map[string]string             `json:"secrets"`
	SecretsClear         []string                      `json:"secretsClear"`
	AuthCerts            []*tagentity.ResourceAuthCert `json:"authCerts" binding:"dive"`
	AuthCertCode         string                        `json:"authCertCode"`
}

// QueryReq 资源分页查询请求
// Type=0 表示全部已注册类型（统一列表跨类型分页）；指定类型时为单类型列表（属性筛选仅单类型可用）
type QueryReq struct {
	Type      int8     `json:"type" form:"type"`
	TagPath   string   `json:"tagPath" form:"tagPath"`
	Keyword   string   `json:"keyword" form:"keyword"`
	Variant   string   `json:"variant" form:"variant"`
	AttrKey   string   `json:"attrKey" form:"attrKey"`
	AttrValue string   `json:"attrValue" form:"attrValue"`
	PageNum   int      `json:"pageNum" form:"pageNum"`
	PageSize  int      `json:"pageSize" form:"pageSize"`
	Codes     []string `json:"-" form:"-"`
}

// ResourceVO 统一资源 VO（列表/详情共用，不包含内部行 id 与密文）
type ResourceVO struct {
	Type                 int8                          `json:"type"`
	Code                 string                        `json:"code"`
	Name                 string                        `json:"name"`
	Variant              string                        `json:"variant"`
	Host                 string                        `json:"host"`
	Port                 int                           `json:"port"`
	SshTunnelMachineCode string                        `json:"sshTunnelMachineCode"`
	Status               int8                          `json:"status"`
	Remark               string                        `json:"remark"`
	Extra                map[string]any                `json:"extra"`
	SecretsConfigured    []string                      `json:"secretsConfigured"`
	SchemaVersion        model.Int64                   `json:"schemaVersion"`
	Tags                 []string                      `json:"tags"`
	AuthCerts            []*tagentity.ResourceAuthCert `json:"authCerts"`
	CreateTime           *time.Time                    `json:"createTime,omitempty"`
	Creator              string                        `json:"creator,omitempty"`
	UpdateTime           *time.Time                    `json:"updateTime,omitempty"`
	Modifier             string                        `json:"modifier,omitempty"`
}

// PageResult 资源分页结果
type PageResult struct {
	List     []*ResourceVO `json:"list"`
	Total    int64         `json:"total"`
	PageNum  int           `json:"pageNum"`
	PageSize int           `json:"pageSize"`
}

// ChangeVO 变更记录 VO
type ChangeVO struct {
	Id           model.Uint64 `json:"id"`
	ResourceCode string       `json:"resourceCode"`
	ResourceType int8         `json:"resourceType"`
	Action       string       `json:"action"`
	Diff         string       `json:"diff"`
	CreateTime   time.Time    `json:"createTime"`
	Creator      string       `json:"creator"`
}

// ChangePage 变更记录分页
type ChangePage struct {
	List     []*ChangeVO `json:"list"`
	Total    int64       `json:"total"`
	PageNum  int         `json:"pageNum"`
	PageSize int         `json:"pageSize"`
}

// AttrDefSaveReq 自定义属性定义保存请求
type AttrDefSaveReq struct {
	Id           model.Uint64        `json:"id"`
	ResourceType int8                `json:"resourceType"`
	AttrKey      string              `json:"attrKey"`
	Label        string              `json:"label"`
	DataType     entity.AttrDataType `json:"dataType"`
	Required     bool                `json:"required"`
	UniqueAttr   bool                `json:"uniqueAttr"`
	Searchable   bool                `json:"searchable"`
	ListVisible  bool                `json:"listVisible"`
	GroupKey     string              `json:"groupKey"`
	Sort         int                 `json:"sort"`
	Options      string              `json:"options"`
	Rules        string              `json:"rules"`
	DefaultValue string              `json:"defaultValue"`
	Description  string              `json:"description"`
}

// AttrDefSpec 属性录入契约（GET /resource-attrs/datatypes 响应）：
// 数据类型能力声明表 + 属性标识格式 + 保留键，前端录入界面据此渲染下拉与开关可用性。
// 用结构体而不是 map[string]any 组装响应：字段名与类型才能被 contractgen 反射进契约。
type AttrDefSpec struct {
	// DataTypes 数据类型能力声明（声明顺序即界面下拉顺序）
	DataTypes []entity.AttrDataTypeCaps `json:"dataTypes"`
	// KeyPattern 属性标识格式正则源码（与后端校验同一份声明）
	KeyPattern string `json:"keyPattern"`
	// ReservedKey 保留键（extra.custom 容器名，不可作为属性标识）
	ReservedKey string `json:"reservedKey"`
}
