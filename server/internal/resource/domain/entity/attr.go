package entity

import (
	"mayfly-go/pkg/model"
	"time"
)

// 属性数据类型（见方案 3.6）
type AttrDataType string

const (
	AttrTypeString    AttrDataType = "string"
	AttrTypeText      AttrDataType = "text"
	AttrTypeInt       AttrDataType = "int"
	AttrTypeDecimal   AttrDataType = "decimal"
	AttrTypeBool      AttrDataType = "bool"
	AttrTypeEnum      AttrDataType = "enum"
	AttrTypeMultiEnum AttrDataType = "multiEnum"
	AttrTypeDate      AttrDataType = "date"
	AttrTypeDatetime  AttrDataType = "datetime"
	AttrTypeIP        AttrDataType = "ip"
	AttrTypeURL       AttrDataType = "url"
	AttrTypeTags      AttrDataType = "tags"
	AttrTypeSecret    AttrDataType = "secret"
	// AttrTypeObject 嵌套对象：值为 JSON 对象，子字段由属性定义的 Fields 声明（仅内置属性支持）
	AttrTypeObject AttrDataType = "object"
	// AttrTypeArray 列表：值为 JSON 数组，元素类型由 Item 声明（缺省为 string，自定义属性即按字符串列表处理）
	AttrTypeArray AttrDataType = "array"
)

// AttrDataTypeCaps 数据类型的录入能力与行为声明：自定义属性「能不能开某个能力位」的唯一真源。
// 前端属性管理界面按本表渲染能力位，不自行维护类型名单。
//
// 行为字段（控件类型 / 标量字符串 / 可检索长度 / 多值 / 索引数值与布尔）同样是纯数据：
// schema 下发、值校验的规则适用性、索引行构造都读本表。
// 新增数据类型 = 本表加一行 + 在 application 的类型行为注册表登记值校验/默认值解析
// （见 attr_type_behavior.go），不需要改 schema/validate/index 的分支。
type AttrDataTypeCaps struct {
	// Value 数据类型标识，同时是前端 i18n 键后缀（resource.attr.dataTypes.<value>）
	Value AttrDataType `json:"value"`
	// LabelKey 前端展示文案键（后端声明，避免界面再维护一份「哪些类型可见」的清单）
	LabelKey string `json:"labelKey"`
	// Creatable 是否允许被「自定义属性」使用（object 仅内置属性支持）
	Creatable bool `json:"creatable"`
	// Searchable 可检索：进筛选条与属性索引
	Searchable bool `json:"searchable"`
	// Unique 唯一：建唯一索引（隐含要求 Searchable）
	Unique bool `json:"unique"`
	// ListVisible 可在统一列表成列
	ListVisible bool `json:"listVisible"`
	// DefaultValue 可声明默认值
	DefaultValue bool `json:"defaultValue"`
	// RequiresOptions 必须声明枚举项
	RequiresOptions bool `json:"requiresOptions"`
	// RulesNumeric 可声明数值区间规则（min/max）
	RulesNumeric bool `json:"rulesNumeric"`
	// RulesString 可声明文本规则（pattern/minLength/maxLength）
	RulesString bool `json:"rulesString"`
	// Composite 嵌套/列表类复合值：整体替换、不可拆字段检索
	Composite bool `json:"composite"`

	// ControlType 表单控件类型（schema 下发；缺省 input）
	ControlType string `json:"controlType,omitempty"`
	// ScalarString 标量字符串类：整值长度/正则规则适用（多值类型逐元素校验，不适用）
	ScalarString bool `json:"scalarString,omitempty"`
	// SearchableLen 可检索时值长度受索引列上限（255）约束
	SearchableLen bool `json:"searchableLen,omitempty"`
	// MultiValue 多值：索引每个取值一行、校验逐元素
	MultiValue bool `json:"multiValue,omitempty"`
	// IndexKind 索引值归一与数值列策略：
	//   ""        仅去空白（字符串类）
	//   "int"     整数定点化（42 → "42.000000"），数值列可范围筛选
	//   "decimal" 小数定点化（1.5 → "1.500000"），数值列可范围筛选
	//   "bool"    归一为 "1"/"0"，数值列写 1
	// 内置三种委托与迁移共用的冻结算法（resmodel），自定义 kind 由资源核心的注册表提供；
	// 新增可检索的数值/布尔类型只需在此声明，不必改冻结包。
	IndexKind string `json:"indexKind,omitempty"`
}

// 索引归一策略标识（AttrDataTypeCaps.IndexKind）；内置三种与 resmodel 冻结算法的类型名一致
const (
	IndexKindInt     = "int"
	IndexKindDecimal = "decimal"
	IndexKindBool    = "bool"
)

// attrDataTypeCaps 按界面下拉顺序声明（新增类型只改这里 + 行为注册表）
var attrDataTypeCaps = []AttrDataTypeCaps{
	{Value: AttrTypeString, LabelKey: "resource.attr.dataTypes.string", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true, RulesString: true,
		ControlType: "input", ScalarString: true, SearchableLen: true},
	// 长文本：不可检索也不可唯一（全文/前缀索引都不成立），但可成列与给默认值
	{Value: AttrTypeText, LabelKey: "resource.attr.dataTypes.text", Creatable: true, ListVisible: true, DefaultValue: true, RulesString: true,
		ControlType: "textarea", ScalarString: true},
	{Value: AttrTypeInt, LabelKey: "resource.attr.dataTypes.int", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true, RulesNumeric: true,
		ControlType: "number", IndexKind: IndexKindInt},
	{Value: AttrTypeDecimal, LabelKey: "resource.attr.dataTypes.decimal", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true, RulesNumeric: true,
		ControlType: "number", IndexKind: IndexKindDecimal},
	{Value: AttrTypeBool, LabelKey: "resource.attr.dataTypes.bool", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true,
		ControlType: "switch", IndexKind: IndexKindBool},
	{Value: AttrTypeEnum, LabelKey: "resource.attr.dataTypes.enum", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true, RequiresOptions: true, RulesString: true,
		ControlType: "select", ScalarString: true, SearchableLen: true},
	// 多值类型不能建唯一索引（一行多值天然重复）
	{Value: AttrTypeMultiEnum, LabelKey: "resource.attr.dataTypes.multiEnum", Creatable: true, Searchable: true, ListVisible: true, DefaultValue: true, RequiresOptions: true, RulesString: true,
		ControlType: "select", MultiValue: true, SearchableLen: true},
	{Value: AttrTypeDate, LabelKey: "resource.attr.dataTypes.date", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true,
		ControlType: "date"},
	{Value: AttrTypeDatetime, LabelKey: "resource.attr.dataTypes.datetime", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true,
		ControlType: "datetime"},
	{Value: AttrTypeIP, LabelKey: "resource.attr.dataTypes.ip", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true, RulesString: true,
		ControlType: "input", ScalarString: true, SearchableLen: true},
	{Value: AttrTypeURL, LabelKey: "resource.attr.dataTypes.url", Creatable: true, Searchable: true, Unique: true, ListVisible: true, DefaultValue: true, RulesString: true,
		ControlType: "input", ScalarString: true, SearchableLen: true},
	{Value: AttrTypeTags, LabelKey: "resource.attr.dataTypes.tags", Creatable: true, Searchable: true, ListVisible: true, DefaultValue: true, RulesString: true,
		ControlType: "tags", MultiValue: true, SearchableLen: true},
	// 敏感值：任何检索/成列/默认值都会把密文暴露到索引或界面，全部关闭
	{Value: AttrTypeSecret, LabelKey: "resource.attr.dataTypes.secret", Creatable: true,
		ControlType: "password"},
	// 嵌套对象：子字段定义没有持久化声明位置，仅内置属性可在代码中声明
	{Value: AttrTypeObject, LabelKey: "resource.attr.dataTypes.object", Composite: true,
		ControlType: "object"},
	// 字符串列表：复合值整体替换，不可拆字段检索/成列/给标量默认值
	{Value: AttrTypeArray, LabelKey: "resource.attr.dataTypes.array", Creatable: true, Composite: true,
		ControlType: "array"},
}

// attrKeyPattern 属性标识格式（前端录入校验同源取用，避免两处正则漂移）
const AttrKeyPattern = `^[a-z][a-zA-Z0-9_]{0,31}$`

// AttrDataTypeCapsList 返回全部数据类型能力（声明顺序即界面下拉顺序）；
// 返回副本，防止调用方修改切片元素污染全局声明
func AttrDataTypeCapsList() []AttrDataTypeCaps {
	return append([]AttrDataTypeCaps(nil), attrDataTypeCaps...)
}

// CapsOf 取某数据类型的能力声明
func CapsOf(t AttrDataType) (AttrDataTypeCaps, bool) {
	for _, c := range attrDataTypeCaps {
		if c.Value == t {
			return c, true
		}
	}
	return AttrDataTypeCaps{}, false
}

// IsValidAttrDataType 判断数据类型是否受支持
func IsValidAttrDataType(t AttrDataType) bool {
	_, ok := CapsOf(t)
	return ok
}

// IsCompositeAttrDataType 是否为嵌套/列表类复合数据类型（不可检索/唯一/成列，值整体替换）
func IsCompositeAttrDataType(t AttrDataType) bool {
	caps, ok := CapsOf(t)
	return ok && caps.Composite
}

// ResourceAttrDef 用户自定义属性定义（t_resource_attr_def）。
// 硬删除表：不嵌入 model.Model（无 is_deleted），只保留 IdModel 与创建/更新审计列。
type ResourceAttrDef struct {
	model.IdModel
	CreateTime *time.Time `json:"createTime" gorm:"not null"`
	CreatorId  uint64     `json:"creatorId" gorm:"not null"`
	Creator    string     `json:"creator" gorm:"size:32;not null"`
	UpdateTime *time.Time `json:"updateTime" gorm:"not null"`
	ModifierId uint64     `json:"modifierId" gorm:"not null"`
	Modifier   string     `json:"modifier" gorm:"size:32;not null"`

	// ResourceType 归属资源类型；0 表示所有类型通用（与具体类型同名互斥）
	ResourceType int8 `json:"resourceType" gorm:"not null;uniqueIndex:uniq_attr_def,priority:1"`
	// AttrKey 属性标识（小写字母开头，创建后不可改）；资源 extra.custom 下以它为键
	AttrKey string `json:"attrKey" gorm:"size:32;not null;uniqueIndex:uniq_attr_def,priority:2"`
	// Label 显示名称（用户原文，前端不按 i18n key 翻译）
	Label string `json:"label" gorm:"size:64;not null"`
	// DataType 数据类型（创建后不可改），决定可用的能力位与控件
	DataType AttrDataType `json:"dataType" gorm:"size:16;not null"`
	// Required 是否必填（新增必填属性后，保存缺值直接报错）
	Required bool `json:"required" gorm:"not null;default:false"`
	// UniqueAttr 是否唯一（开启时必须同时 searchable；值重复保存报错）
	UniqueAttr bool `json:"uniqueAttr" gorm:"not null;default:false"`
	// Searchable 是否可检索（进入筛选条；secret/text 禁止开启）
	Searchable bool `json:"searchable" gorm:"not null;default:false"`
	// ListVisible 是否在统一列表中成列
	ListVisible bool `json:"listVisible" gorm:"not null;default:false"`
	// GroupKey 表单分组键（endpoint / conn / custom 等）
	GroupKey string `json:"groupKey" gorm:"size:32;not null;default:''"`
	// Sort 同分组内的展示顺序
	Sort int `json:"sort" gorm:"not null;default:0"`
	// Options 枚举项 JSON（enum / multiEnum 必填）
	Options string `json:"options" gorm:"type:text"`
	// Rules 校验规则 JSON（pattern / minLength / maxLength 等）
	Rules string `json:"rules" gorm:"size:500"`
	// DefaultValue 默认值（secret 类型禁止定义默认值）
	DefaultValue string `json:"defaultValue" gorm:"size:1000"`
	// Description 属性说明
	Description string `json:"description" gorm:"size:255"`
}

func (*ResourceAttrDef) TableName() string { return "t_resource_attr_def" }

// FillBaseInfo 填充审计列（IdModel.FillBaseInfo 为空实现，这里覆盖）
func (d *ResourceAttrDef) FillBaseInfo(account *model.LoginAccount) {
	now := time.Now()
	if account == nil {
		account = model.SysAccount
	}
	if d.Id == 0 {
		d.CreateTime = &now
		d.CreatorId = account.Id
		d.Creator = account.Username
	}
	d.UpdateTime = &now
	d.ModifierId = account.Id
	d.Modifier = account.Username
}

// ResourceAttrIndex 可检索/唯一属性索引（派生数据，物理删除）。
type ResourceAttrIndex struct {
	model.IdModel
	// ResourceCode 资源编码（与 ResourceType 组成检索索引）
	ResourceCode string `json:"resourceCode" gorm:"size:32;not null;index:idx_attr_idx_resource,priority:2"`
	// ResourceType 资源类型数值
	ResourceType int8 `json:"resourceType" gorm:"not null;index:idx_attr_idx_resource,priority:1"`
	// AttrKey 属性标识
	AttrKey string `json:"attrKey" gorm:"size:32;not null"`
	// StrVal 字符串形态的属性值（可检索属性按它筛选）
	StrVal string `json:"strVal" gorm:"size:255;not null;default:''"`
	// NumVal 数值形态的属性值（数值型属性的范围筛选）
	NumVal float64 `json:"numVal" gorm:"type:decimal(24,6);not null;default:0"`
	// UniqHash 唯一属性的值哈希；非唯一属性必须为 NULL（空串会让多条非唯一行互撞唯一索引）
	UniqHash *string `json:"-" gorm:"size:64;uniqueIndex:uniq_attr_index"`
}

func (*ResourceAttrIndex) TableName() string { return "t_resource_attr_index" }

// ResourceChange 资源变更记录（t_resource_change）。
//
// 变更记录只追加不修改，审计列用基座 model.CreateModelNLD（含创建人/创建时间，无逻辑删除）。
type ResourceChange struct {
	model.CreateModelNLD
	// ResourceCode 变更所属资源编码
	ResourceCode string `json:"resourceCode" gorm:"size:32;not null;index:idx_resource_change,priority:1"`
	// ResourceType 变更所属资源类型数值
	ResourceType int8 `json:"resourceType" gorm:"not null"`
	// Action 变更动作（create/update/delete/status）
	Action string `json:"action" gorm:"size:16;not null"`
	// Diff 变更明细 JSON（敏感值只记 changed:true，不落明文/密文）
	Diff string `json:"diff" gorm:"type:text"`
}

func (*ResourceChange) TableName() string { return "t_resource_change" }

// 变更动作
const (
	ChangeActionCreate = "create"
	ChangeActionUpdate = "update"
	ChangeActionDelete = "delete"
	ChangeActionStatus = "status"
)

// ResourceTypeState 类型维护状态（t_resource_type_state，硬删除表）。
type ResourceTypeState struct {
	// ResourceType 资源类型数值（主键）
	ResourceType int8 `json:"resourceType" gorm:"primaryKey"`
	// SchemaVersion 该类型当前属性 schema 版本（内置 ModelVersion + 自定义属性定义哈希）；
	// 保存请求携带的版本与它不一致即拒绝（模型已变更）
	SchemaVersion int64 `json:"schemaVersion" gorm:"not null;default:0"`
	// State 维护状态：1 ready / 2 rebuilding / 3 failed；非 ready 时保存与按属性筛选 fail-closed
	State int8 `json:"state" gorm:"not null;default:1"`
	// TaskKey 索引重建任务标识（多实例据此判断重建归属）
	TaskKey string `json:"taskKey" gorm:"size:64;not null;default:''"`
	// Cursor 重建断点（中断后可续跑）
	Cursor string `json:"cursor" gorm:"size:128;not null;default:''"`
	// LastError 最近一次重建失败原因（失败可重试）
	LastError string `json:"lastError" gorm:"size:500;not null;default:''"`
	// StartedAt 重建开始时间
	StartedAt *time.Time `json:"startedAt"`
	// FinishedAt 重建结束时间
	FinishedAt *time.Time `json:"finishedAt"`
	// UpdatedAt 状态最后更新时间
	UpdatedAt *time.Time `json:"updatedAt"`
}

func (*ResourceTypeState) TableName() string { return "t_resource_type_state" }

// 类型维护状态
const (
	TypeStateReady      int8 = 1
	TypeStateRebuilding int8 = 2
	TypeStateFailed     int8 = 3
)
