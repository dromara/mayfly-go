package v1_13

import (
	"time"
)

// 本文件是 v1.13 资源统一迁移使用的私有冻结行结构：
// 只声明迁移步骤实际读取/写入的列，不 import 业务实体与资源注册表。
// 迁移 ID 一旦记账永久有效，后续实体字段变化不得影响这里的行为。

// ---------- 旧资源表行结构 ----------

// LegacyAudit 8 类旧资源表共有的审计列（这些表均由嵌入 model.Model 的实体建出）。
// 全部按可空读：历史数据里 creator/creator_id/modifier/modifier_id 允许为 NULL，
// 迁移到 t_resource 的 not null 列时再按「有原值用原值、否则回落」补齐。
type LegacyAudit struct {
	DeleteTime *time.Time `gorm:"column:delete_time"`
	CreateTime *time.Time `gorm:"column:create_time"`
	CreatorId  *uint64    `gorm:"column:creator_id"`
	Creator    *string    `gorm:"column:creator"`
	UpdateTime *time.Time `gorm:"column:update_time"`
	ModifierId *uint64    `gorm:"column:modifier_id"`
	Modifier   *string    `gorm:"column:modifier"`
}

type legacyMachine struct {
	LegacyAudit
	Id                 uint64 `gorm:"column:id;primaryKey"`
	IsDeleted          int8   `gorm:"column:is_deleted"`
	Code               string `gorm:"column:code"`
	Name               string `gorm:"column:name"`
	Protocol           int    `gorm:"column:protocol"`
	Ip                 string `gorm:"column:ip"`
	Port               int    `gorm:"column:port"`
	Status             int8   `gorm:"column:status"`
	Remark             string `gorm:"column:remark"`
	SshTunnelMachineId int    `gorm:"column:ssh_tunnel_machine_id"`
	EnableRecorder     int8   `gorm:"column:enable_recorder"`
	Extra              []byte `gorm:"column:extra"`
}

func (legacyMachine) TableName() string { return "t_machine" }

type legacyDbInstance struct {
	LegacyAudit
	Id                 uint64  `gorm:"column:id;primaryKey"`
	IsDeleted          int8    `gorm:"column:is_deleted"`
	Code               string  `gorm:"column:code"`
	Name               string  `gorm:"column:name"`
	Type               string  `gorm:"column:type"`
	Host               string  `gorm:"column:host"`
	Port               int     `gorm:"column:port"`
	Network            string  `gorm:"column:network"`
	Params             *string `gorm:"column:params"`
	Remark             *string `gorm:"column:remark"`
	SshTunnelMachineId int     `gorm:"column:ssh_tunnel_machine_id"`
	TLSMaterialEnc     string  `gorm:"column:tls_material"`
	Extra              []byte  `gorm:"column:extra"`
}

func (legacyDbInstance) TableName() string { return "t_db_instance" }

type legacyRedis struct {
	LegacyAudit
	Id                 uint64 `gorm:"column:id;primaryKey"`
	IsDeleted          int8   `gorm:"column:is_deleted"`
	Code               string `gorm:"column:code"`
	Name               string `gorm:"column:name"`
	Host               string `gorm:"column:host"`
	Mode               string `gorm:"column:mode"`
	Db                 string `gorm:"column:db"`
	SshTunnelMachineId int    `gorm:"column:ssh_tunnel_machine_id"`
	Remark             string `gorm:"column:remark"`
}

func (legacyRedis) TableName() string { return "t_redis" }

type legacyMongo struct {
	LegacyAudit
	Id                 uint64 `gorm:"column:id;primaryKey"`
	IsDeleted          int8   `gorm:"column:is_deleted"`
	Code               string `gorm:"column:code"`
	Name               string `gorm:"column:name"`
	Uri                string `gorm:"column:uri"`
	SshTunnelMachineId int    `gorm:"column:ssh_tunnel_machine_id"`
}

func (legacyMongo) TableName() string { return "t_mongo" }

type legacyEs struct {
	LegacyAudit
	Id                 uint64  `gorm:"column:id;primaryKey"`
	IsDeleted          int8    `gorm:"column:is_deleted"`
	Code               string  `gorm:"column:code"`
	Name               string  `gorm:"column:name"`
	Protocol           string  `gorm:"column:protocol"`
	Host               string  `gorm:"column:host"`
	Port               int     `gorm:"column:port"`
	Network            string  `gorm:"column:network"`
	Version            string  `gorm:"column:version"`
	Remark             *string `gorm:"column:remark"`
	SshTunnelMachineId int     `gorm:"column:ssh_tunnel_machine_id"`
}

func (legacyEs) TableName() string { return "t_es_instance" }

type legacyContainer struct {
	LegacyAudit
	Id        uint64 `gorm:"column:id;primaryKey"`
	IsDeleted int8   `gorm:"column:is_deleted"`
	Code      string `gorm:"column:code"`
	Name      string `gorm:"column:name"`
	Addr      string `gorm:"column:addr"`
	Remark    string `gorm:"column:remark"`
	Extra     []byte `gorm:"column:extra"`
}

func (legacyContainer) TableName() string { return "t_container" }

type legacyKafka struct {
	LegacyAudit
	Id                 uint64  `gorm:"column:id;primaryKey"`
	IsDeleted          int8    `gorm:"column:is_deleted"`
	Code               string  `gorm:"column:code"`
	Name               string  `gorm:"column:name"`
	Hosts              string  `gorm:"column:hosts"`
	Username           *string `gorm:"column:username"`
	Password           *string `gorm:"column:password"`
	SshTunnelMachineId int     `gorm:"column:ssh_tunnel_machine_id"`
	SaslMechanism      *string `gorm:"column:sasl_mechanism"`
}

func (legacyKafka) TableName() string { return "t_kafka" }

type legacyMilvus struct {
	LegacyAudit
	Id                 uint64 `gorm:"column:id;primaryKey"`
	IsDeleted          int8   `gorm:"column:is_deleted"`
	Code               string `gorm:"column:code"`
	Name               string `gorm:"column:name"`
	Host               string `gorm:"column:host"`
	Database           string `gorm:"column:database"`
	SshTunnelMachineId int    `gorm:"column:ssh_tunnel_machine_id"`
}

func (legacyMilvus) TableName() string { return "t_milvus" }

// legacyDb t_db 库表（不并入 t_resource，但 code 需要校验/回填引用）
type legacyDb struct {
	Id         uint64 `gorm:"column:id;primaryKey"`
	IsDeleted  int8   `gorm:"column:is_deleted"`
	Code       string `gorm:"column:code"`
	Name       string `gorm:"column:name"`
	InstanceId uint64 `gorm:"column:instance_id"`
}

func (legacyDb) TableName() string { return "t_db" }

// legacyTagTree 现有标签树行（用于扩列与挂凭证节点）
type legacyTagTree struct {
	Id         uint64     `gorm:"column:id;primaryKey"`
	IsDeleted  int8       `gorm:"column:is_deleted"`
	DeleteTime *time.Time `gorm:"column:delete_time"`
	CreateTime *time.Time `gorm:"column:create_time"`
	CreatorId  uint64     `gorm:"column:creator_id"`
	Creator    string     `gorm:"column:creator"`
	UpdateTime *time.Time `gorm:"column:update_time"`
	ModifierId uint64     `gorm:"column:modifier_id"`
	Modifier   string     `gorm:"column:modifier"`
	Type       int8       `gorm:"column:type"`
	Code       string     `gorm:"column:code;size:50"`
	CodePath   string     `gorm:"column:code_path;size:700"`
	Name       string     `gorm:"column:name;size:255"`
	Remark     string     `gorm:"column:remark;size:255"`
}

func (legacyTagTree) TableName() string { return "t_tag_tree" }

// legacyAuthCert 授权凭证行（v1.13 迁移完成后的凭证列结构，身份列已统一为 code）
type legacyAuthCert struct {
	Id             uint64 `gorm:"column:id;primaryKey"`
	IsDeleted      int8   `gorm:"column:is_deleted"`
	Code           string `gorm:"column:code"`
	ResourceCode   string `gorm:"column:resource_code"`
	ResourceType   int8   `gorm:"column:resource_type"`
	Type           int8   `gorm:"column:type"`
	Username       string `gorm:"column:username"`
	Ciphertext     string `gorm:"column:ciphertext"`
	CiphertextType int8   `gorm:"column:ciphertext_type"`
	Remark         string `gorm:"column:remark"`
}

func (legacyAuthCert) TableName() string { return "t_resource_auth_cert" }

// ---------- 新表冻结结构（t_resource 等五张表） ----------

type newResource struct {
	Id                   uint64     `gorm:"primarykey"`
	IsDeleted            int8       `gorm:"column:is_deleted;not null;default:0"`
	DeleteTime           *time.Time `gorm:"column:delete_time"`
	CreateTime           *time.Time `gorm:"column:create_time;not null"`
	CreatorId            uint64     `gorm:"column:creator_id;not null"`
	Creator              string     `gorm:"column:creator;size:32;not null"`
	UpdateTime           *time.Time `gorm:"column:update_time;not null"`
	ModifierId           uint64     `gorm:"column:modifier_id;not null"`
	Modifier             string     `gorm:"column:modifier;size:32;not null"`
	Type                 int8       `gorm:"column:type;not null;index:idx_resource_type;uniqueIndex:uniq_resource_identity,priority:1"`
	Code                 string     `gorm:"column:code;size:32;not null;uniqueIndex:uniq_resource_code"`
	Name                 string     `gorm:"column:name;size:255;not null"`
	Variant              string     `gorm:"column:variant;size:32;not null;default:'';index:idx_resource_type_variant,priority:2"`
	Host                 string     `gorm:"column:host;size:500;not null;default:''"`
	Port                 int        `gorm:"column:port;not null;default:0"`
	SshTunnelMachineCode string     `gorm:"column:ssh_tunnel_machine_code;size:32;not null;default:'';index:idx_resource_tunnel"`
	Status               int8       `gorm:"column:status;not null;default:1"`
	IdentityKey          string     `gorm:"column:identity_key;size:64;not null;default:'';uniqueIndex:uniq_resource_identity,priority:2"`
	AliveToken           uint64     `gorm:"column:alive_token;not null;default:0;uniqueIndex:uniq_resource_identity,priority:3"`
	Remark               string     `gorm:"column:remark;size:255;not null;default:''"`
	Extra                string     `gorm:"column:extra;type:text"`
	SecretAttrs          string     `gorm:"column:secret_attrs;type:text"`
	SecretKeys           string     `gorm:"column:secret_keys;type:text"`
}

func (newResource) TableName() string { return "t_resource" }

type newAttrDef struct {
	Id           uint64     `gorm:"primarykey"`
	CreateTime   *time.Time `gorm:"column:create_time;not null"`
	CreatorId    uint64     `gorm:"column:creator_id;not null"`
	Creator      string     `gorm:"column:creator;size:32;not null"`
	UpdateTime   *time.Time `gorm:"column:update_time;not null"`
	ModifierId   uint64     `gorm:"column:modifier_id;not null"`
	Modifier     string     `gorm:"column:modifier;size:32;not null"`
	ResourceType int8       `gorm:"column:resource_type;not null;uniqueIndex:uniq_attr_def,priority:1"`
	AttrKey      string     `gorm:"column:attr_key;size:32;not null;uniqueIndex:uniq_attr_def,priority:2"`
	Label        string     `gorm:"column:label;size:64;not null"`
	DataType     string     `gorm:"column:data_type;size:16;not null"`
	Required     bool       `gorm:"column:required;not null;default:false"`
	UniqueAttr   bool       `gorm:"column:unique_attr;not null;default:false"`
	Searchable   bool       `gorm:"column:searchable;not null;default:false"`
	ListVisible  bool       `gorm:"column:list_visible;not null;default:false"`
	GroupKey     string     `gorm:"column:group_key;size:32;not null;default:''"`
	Sort         int        `gorm:"column:sort;not null;default:0"`
	Options      string     `gorm:"column:options;type:text"`
	Rules        string     `gorm:"column:rules;size:500"`
	DefaultValue string     `gorm:"column:default_value;size:1000"`
	Description  string     `gorm:"column:description;size:255"`
}

func (newAttrDef) TableName() string { return "t_resource_attr_def" }

type newAttrIndex struct {
	Id           uint64  `gorm:"primarykey"`
	ResourceCode string  `gorm:"column:resource_code;size:32;not null;index:idx_attr_idx_resource,priority:2"`
	ResourceType int8    `gorm:"column:resource_type;not null;index:idx_attr_idx_resource,priority:1"`
	AttrKey      string  `gorm:"column:attr_key;size:32;not null"`
	StrVal       string  `gorm:"column:str_val;size:255;not null;default:''"`
	NumVal       float64 `gorm:"column:num_val;type:decimal(24,6);not null;default:0"`
	UniqHash     *string `gorm:"column:uniq_hash;size:64;uniqueIndex:uniq_attr_index"`
}

func (newAttrIndex) TableName() string { return "t_resource_attr_index" }

type newChange struct {
	Id           uint64    `gorm:"primarykey"`
	ResourceCode string    `gorm:"column:resource_code;size:32;not null;index:idx_resource_change,priority:1"`
	ResourceType int8      `gorm:"column:resource_type;not null"`
	Action       string    `gorm:"column:action;size:16;not null"`
	Diff         string    `gorm:"column:diff;type:text"`
	CreateTime   time.Time `gorm:"column:create_time;not null;index:idx_resource_change,priority:2"`
	CreatorId    uint64    `gorm:"column:creator_id;not null"`
	Creator      string    `gorm:"column:creator;size:32;not null"`
}

func (newChange) TableName() string { return "t_resource_change" }

type newTypeState struct {
	ResourceType  int8       `gorm:"column:resource_type;primaryKey"`
	SchemaVersion int64      `gorm:"column:schema_version;not null;default:0"`
	State         int8       `gorm:"column:state;not null;default:1"`
	TaskKey       string     `gorm:"column:task_key;size:64;not null;default:''"`
	Cursor        string     `gorm:"column:cursor;size:128;not null;default:''"`
	LastError     string     `gorm:"column:last_error;size:500;not null;default:''"`
	StartedAt     *time.Time `gorm:"column:started_at"`
	FinishedAt    *time.Time `gorm:"column:finished_at"`
	UpdatedAt     *time.Time `gorm:"column:updated_at"`
}

func (newTypeState) TableName() string { return "t_resource_type_state" }

type migrateMark struct {
	Step   string `gorm:"column:step;primaryKey;size:64"`
	Detail string `gorm:"column:detail;type:text"`
}

func (migrateMark) TableName() string { return "t_resource_migrate_mark" }
