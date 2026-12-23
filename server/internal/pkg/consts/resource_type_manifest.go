package consts

import (
	"sort"
	"strings"
)

// ResourceTypeMeta 资源类型的中心元数据（前后端单一真源）。
//
// 类型数值、稳定键名、显示名 i18n key、图标、权限码、code 前缀、前端模块目录全部收在这张
// 声明表里：新增资源类型只登记一行，再执行 `go run ./cmd/contractgen` 生成前端元数据，
// 其余消费方（KnownResourceTypes / resourceTypeKeys / TypeDef 缺省值 / 权限种子 / 前端枚举 /
// 菜单 i18n 守卫）都从本表派生或按本表校验，不再各自手写一份。
//
// 字段说明：
//   - Value       资源类型数值（前后端协议）
//   - Key         稳定字符串键（权限码、告警触发事件、AI 工具入参、菜单 i18n 共用）；
//     非资源主体（凭证/库名）为空
//   - EnumName    前端 ResourceTypeEnum 的键名；不进入该枚举时为空
//   - LabelKey    类型显示名 i18n key
//   - Icon        图标名（前端 SvgIcon name）
//   - IconColor   图标颜色（前端设计 token 表达式；仅前端展示使用）
//   - TagType     标签配色（success/warning/info/danger/primary；空表示不设置）
//   - Category    类型分类（资源核心按分类分组展示）
//   - CodePrefix  资源 code 生成前缀
//   - PermSave / PermDelete 资源管理权限码
//   - Module      前端资源模块目录（views/ops/<Module>/resource/index.ts）；无前端模块为空
//   - Subject     是否为可观测/可匹配的资源主体（登记进 resourceTypeKeys 与权限按钮种子）
type ResourceTypeMeta struct {
	Value      int8
	Key        string
	EnumName   string
	LabelKey   string
	Icon       string
	IconColor  string
	TagType    string
	Category   string
	CodePrefix string
	PermSave   string
	PermDelete string
	Module     string
	Subject    bool
}

// resourceTypeMetas 中心元数据表（顺序即对外展示/遍历顺序：按类型数值升序）。
var resourceTypeMetas = []ResourceTypeMeta{
	{
		Value: ResourceTypeMachine, Key: "machine", EnumName: "Machine",
		LabelKey: "tag.machine", Icon: "icon machine/machine", IconColor: "var(--el-color-primary)", TagType: "success",
		Category: "ops", CodePrefix: "machine_", PermSave: "resource:machine:save", PermDelete: "resource:machine:del",
		Module: "machine", Subject: true,
	},
	{
		Value: ResourceTypeDbInstance, Key: "db", EnumName: "Db",
		LabelKey: "tag.db", Icon: "icon db/db", IconColor: "var(--el-color-warning)", TagType: "warning",
		Category: "ops", CodePrefix: "db_", PermSave: "resource:db:save", PermDelete: "resource:db:del",
		Module: "db", Subject: true,
	},
	{
		Value: ResourceTypeRedis, Key: "redis", EnumName: "Redis",
		LabelKey: "tag.redis", Icon: "icon redis/redis", IconColor: "var(--el-color-danger)", TagType: "info",
		Category: "ops", CodePrefix: "redis_", PermSave: "resource:redis:save", PermDelete: "resource:redis:del",
		Module: "redis", Subject: true,
	},
	{
		Value: ResourceTypeMongo, Key: "mongo", EnumName: "Mongo",
		LabelKey: "tag.mongo", Icon: "icon mongo/mongo", IconColor: "var(--el-color-success)", TagType: "danger",
		Category: "ops", CodePrefix: "mongo_", PermSave: "resource:mongo:save", PermDelete: "resource:mongo:del",
		Module: "mongo", Subject: true,
	},
	{
		// 授权凭证只作为标签关联节点，不是可观测/可匹配的资源主体，不登记 Key/权限/模块
		Value: ResourceTypeAuthCert, EnumName: "AuthCert",
		LabelKey: "ac.ac", Icon: "Ticket", IconColor: "var(--el-color-success)",
	},
	{
		Value: ResourceTypeEsInstance, Key: "es", EnumName: "Es",
		LabelKey: "tag.es", Icon: "icon es/es-color", IconColor: "var(--el-color-warning)", TagType: "warning",
		Category: "ops", CodePrefix: "es_", PermSave: "resource:es:save", PermDelete: "resource:es:del",
		Module: "es", Subject: true,
	},
	{
		Value: ResourceTypeContainer, Key: "container", EnumName: "Container",
		LabelKey: "tag.container", Icon: "icon docker/docker", IconColor: "var(--el-color-primary)",
		Category: "ops", CodePrefix: "container_", PermSave: "resource:container:save", PermDelete: "resource:container:del",
		Module: "docker", Subject: true,
	},
	{
		Value: ResourceTypeMqKafka, Key: "kafka", EnumName: "MqKafka",
		LabelKey: "tag.mq.kafka", Icon: "icon mq/kafka", IconColor: "var(--el-color-primary)",
		Category: "ops", CodePrefix: "kafka_", PermSave: "resource:kafka:save", PermDelete: "resource:kafka:del",
		Module: "mq/kafka", Subject: true,
	},
	{
		Value: ResourceTypeMilvus, Key: "milvus", EnumName: "Milvus",
		LabelKey: "tag.milvus", Icon: "icon milvus/milvus", IconColor: "var(--el-color-primary)",
		Category: "ops", CodePrefix: "milvus_", PermSave: "resource:milvus:save", PermDelete: "resource:milvus:del",
		Module: "milvus", Subject: true,
	},
	{
		// 数据库名是标签树里的从属节点，不是可观测/可匹配的资源主体
		Value: ResourceTypeDbName, LabelKey: "tag.db", Icon: "icon db/db",
	},
}

// ResourceTypeMetas 返回中心元数据表副本（按类型数值升序）。
func ResourceTypeMetas() []ResourceTypeMeta {
	out := make([]ResourceTypeMeta, len(resourceTypeMetas))
	copy(out, resourceTypeMetas)
	return out
}

// ResourceTypeMetaOf 按类型数值查中心元数据；未知类型 ok=false。
func ResourceTypeMetaOf(value int8) (ResourceTypeMeta, bool) {
	for _, meta := range resourceTypeMetas {
		if meta.Value == value {
			return meta, true
		}
	}
	return ResourceTypeMeta{}, false
}

// ResourceTypeMetaByKey 按稳定键名查中心元数据；未知键 ok=false。
func ResourceTypeMetaByKey(key string) (ResourceTypeMeta, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return ResourceTypeMeta{}, false
	}
	for _, meta := range resourceTypeMetas {
		if meta.Key == key {
			return meta, true
		}
	}
	return ResourceTypeMeta{}, false
}

// ResourceTypePermCode 生成统一资源权限码 resource:<key>:<action>（action 如 save/del）。
func ResourceTypePermCode(key, action string) string {
	return "resource:" + key + ":" + action
}

// ResourceTypePermNameKey 生成权限按钮的菜单名称 i18n key：menu.resource.<key>.<action>。
func ResourceTypePermNameKey(key, action string) string {
	return "menu.resource." + key + "." + action
}

// subjectResourceTypes 返回可观测/可匹配的资源主体类型（按数值升序），由中心元数据派生。
func subjectResourceTypes() []int8 {
	out := make([]int8, 0, len(resourceTypeMetas))
	for _, meta := range resourceTypeMetas {
		if meta.Subject {
			out = append(out, meta.Value)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
