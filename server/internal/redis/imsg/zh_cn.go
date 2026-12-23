package imsg

import "mayfly-go/pkg/i18n"

var Zh_CN = map[i18n.MsgId]string{
	LogRedisSave:   "Redis-保存",
	LogRedisDelete: "Redis-删除",
	LogRedisRunCmd: "Redis-执行命令",
	LogRedisKeyOp:  "Redis-数据操作",

	ErrRedisInfoExist:    "该Redis信息已存在",
	ErrSubmitFlowRunCmd:  "该操作需要提交工单审批执行，审批通过后会自动执行本次操作",
	ErrRunCmdFromConsole: "该操作需要审批执行，请在 Redis 命令控制台执行同等命令以提交工单",

	TriggerReasonWriteCmd:      "该命令会修改 Redis 数据",
	TriggerReasonDangerousCmd:  "该命令属于高危命令",
	TriggerReasonCmdIn:         "该命令在所选命令名单内",
	ErrHasRunFailCmd:           "存在执行失败的命令",
	ErrRedisKeyTypeUnsupported: "数据类型[{{.type}}]暂无内置视图，请使用命令控制台操作",
	ErrRedisKeyViewUnsupported: "视图[{{.view}}]不支持数据类型[{{.type}}]",
	ErrRedisKeyNotFound:        "该key已不存在，请刷新后重试",
	ErrRedisDangerousCmd:       "该命令为高危命令，需要数据删除权限",
	ErrRedisKeyAlreadyExist:    "目标 key[{{.key}}] 已存在，重命名会直接覆盖它，请换一个名字",
	ErrRedisCopySkipped:        "复制未执行：目标 key[{{.key}}] 已存在且未勾选覆盖，或源 key 已不存在",

	ErrRedisNodesRequired:      "{{.mode}} 模式必须填写节点列表",
	ErrRedisMasterNameRequired: "哨兵模式必须填写 master 名称",
	// 缺端口不会在保存时报错，而是延到建连时以「连接失败」暴露，用户已保存成功且看不出原因
	ErrRedisHostPortRequired: "地址必须写成 host:port 形式，以下条目缺端口: {{.hosts}}",
}
