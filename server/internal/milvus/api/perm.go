package api

// Milvus 数据面权限码。
//
// 与 mongodoc 的 PermDataSave/PermDataDel 同一分档口径：写与删各一个码，读不设功能码
// （能连到该实例即已通过了「登录 + 标签可达」两道判定）。数据面写路由必须声明这两个
// 权限码之一，与授权树中的 milvus:data:save / milvus:data:del 权限点一一对应。
const (
	// PermDataSave 结构创建/变更与数据写入：建库、建集合、加字段、改字段、建别名、
	// 加分区、load/release、insert/import、建用户与授权。
	PermDataSave = "milvus:data:save"
	// PermDataDel 结构销毁与数据删除：删库、删集合、删字段、删别名、删分区、
	// 删数据、删用户与回收授权。
	PermDataDel = "milvus:data:del"
)
