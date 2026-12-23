package migrationx

import "mayfly-go/pkg/model"

// 本文件是已发布历史迁移引用的旧业务实体冻结快照。
//
// v1.13 统一资源模型会删除各业务模块的旧 GORM 实体与旧表；历史迁移必须保持
// 「迁移 ID、顺序与行为不变」，因此把被引用到的旧实体字段按当时的列定义冻结在此，
// 不再依赖业务模块的实时实体。新增冻结结构只允许照抄旧列，禁止随业务模型演进。

// LegacyContainer 容器配置表（旧 t_container，v1.13 合并进 t_resource 后删除）
type LegacyContainer struct {
	model.Model
	model.ExtraData

	Code   string `gorm:"size:32;comment:code"`
	Name   string `gorm:"size:32"`
	Addr   string `gorm:"size:64;not null;comment:地址"`
	Remark string `gorm:"comment:备注"`
}

func (LegacyContainer) TableName() string { return "t_container" }

// LegacyEsInstance ES 实例表（旧 t_es_instance，v1.13 合并进 t_resource 后删除）
type LegacyEsInstance struct {
	model.Model

	Code               string `gorm:"size:32;not null;"`
	Name               string `gorm:"size:32;not null;"`
	Protocol           string `gorm:"size:10;not null;"`
	Host               string `gorm:"size:255;not null;"`
	Port               int
	Network            string  `gorm:"size:20;"`
	Version            string  `gorm:"size:50;"`
	Remark             *string `gorm:"size:255;"`
	SshTunnelMachineId int
}

func (LegacyEsInstance) TableName() string { return "t_es_instance" }

// LegacyRedis Redis 配置表（旧 t_redis，v1.13 合并进 t_resource 后删除）
type LegacyRedis struct {
	model.Model

	Code               string
	Name               string
	Host               string
	Mode               string
	Db                 string
	SshTunnelMachineId int
	Remark             string
}

func (LegacyRedis) TableName() string { return "t_redis" }

// LegacyMongo Mongo 实例表（旧 t_mongo，v1.13 合并进 t_resource 后删除）
type LegacyMongo struct {
	model.Model

	Code               string `gorm:"size:32;comment:code"`
	Name               string `gorm:"not null;size:50;comment:名称"`
	Uri                string `gorm:"not null;size:255;comment:连接uri"`
	SshTunnelMachineId int    `gorm:"comment:ssh隧道的机器id"`
}

func (LegacyMongo) TableName() string { return "t_mongo" }

// LegacyKafka Kafka 实例表（旧 t_kafka，v1.13 合并进 t_resource 后删除）
type LegacyKafka struct {
	model.Model

	Code               string
	Name               string
	Hosts              string `gorm:"not null;size:500"`
	Username           *string
	Password           *string
	SshTunnelMachineId int
	SaslMechanism      *string
}

func (LegacyKafka) TableName() string { return "t_kafka" }

// LegacyMilvus Milvus 实例表（旧 t_milvus，v1.13 合并进 t_resource 后删除）
type LegacyMilvus struct {
	model.Model

	Code               string
	Name               string `gorm:"not null;size:50"`
	Host               string `gorm:"not null;size:255"`
	Database           string `gorm:"size:100;default:default"`
	SshTunnelMachineId int
}

func (LegacyMilvus) TableName() string { return "t_milvus" }

// LegacyMachine 机器配置表（旧 t_machine，v1.13 合并进 t_resource 后删除）
type LegacyMachine struct {
	model.Model
	model.ExtraData

	Code               string `gorm:"size:32;comment:code"`
	Name               string `gorm:"size:32"`
	Protocol           int    `gorm:"default:1;comment:连接协议 1.ssh  2.rdp"`
	Ip                 string `gorm:"not null;size:100;comment:IP地址"`
	Port               int    `gorm:"not null;comment:端口号"`
	Status             int8   `gorm:"not null;default:1;comment:状态 1:启用；2:停用"`
	Remark             string `gorm:"comment:备注"`
	SshTunnelMachineId int    `gorm:"comment:ssh隧道机器id"`
	EnableRecorder     int8   `gorm:"comment:是否启用终端回放记录"`
}

func (LegacyMachine) TableName() string { return "t_machine" }

// LegacyDbInstance 数据库实例表（旧 t_db_instance，v1.13 合并进 t_resource 后删除）
type LegacyDbInstance struct {
	model.Model
	model.ExtraData

	Code               string  `gorm:"size:32;not null;comment:code"`
	Name               string  `gorm:"size:50;not null;comment:名称"`
	Type               string  `gorm:"size:32;not null;comment:类型"`
	Host               string  `gorm:"size:255;not null;comment:主机"`
	Port               int     `gorm:"not null;comment:端口"`
	Network            string  `gorm:"size:20;comment:网络类型"`
	Params             *string `gorm:"size:2000;comment:连接参数"`
	Remark             *string `gorm:"size:255;comment:备注"`
	SshTunnelMachineId int     `gorm:"comment:ssh隧道机器id"`
	TLSMaterialEnc     string  `gorm:"column:tls_material;comment:TLS证书材料密文"`
}

func (LegacyDbInstance) TableName() string { return "t_db_instance" }

// LegacyDb 数据库配置表（旧 t_db，v1.13 由 instance_id 改为 instance_code）
type LegacyDb struct {
	model.Model

	Code            string `gorm:"size:32;not null;index:idx_db_code"`
	Name            string `gorm:"size:255;not null;"`
	GetDatabaseMode int8   `gorm:"comment:库名获取方式（-1.实时获取、1.指定库名）"`
	Database        string `gorm:"size:2000;"`
	Remark          string `gorm:"size:255;"`
	InstanceId      uint64 `gorm:"comment:实例id"`
	AuthCertName    string `gorm:"size:255;"`
}

func (LegacyDb) TableName() string { return "t_db" }

// LegacyMachineScript 机器脚本表（旧 t_machine_script，v1.13 由 machine_id 改为 machine_code）
type LegacyMachineScript struct {
	model.Model

	Name      string `gorm:"not null;size:255;comment:脚本名"`
	MachineId uint64 `gorm:"not null;comment:机器id[0:公共]"`
	Type      int    `gorm:"comment:脚本类型[1: 有结果；2：无结果；3：实时交互]"`
	Category  string `gorm:"size:20;comment:分类"`
	Params    string `gorm:"size:1500;comment:脚本入参"`
	Script    string `gorm:"type:text;comment:脚本内容"`
}

func (LegacyMachineScript) TableName() string { return "t_machine_script" }
