package imsg

import "mayfly-go/pkg/i18n"

var En = map[i18n.MsgId]string{
	LogRedisSave:   "Redis - Save",
	LogRedisDelete: "Redis - Delete",
	LogRedisRunCmd: "Redis - Run Cmd",
	LogRedisKeyOp:  "Redis - Key Data Operation",

	ErrRedisInfoExist:    "The Redis information already exists",
	ErrSubmitFlowRunCmd:  "this operation needs approval via a work ticket, and is executed automatically once approved",
	ErrRunCmdFromConsole: "this operation needs approval; run the equivalent command in the Redis console to submit a work ticket",

	TriggerReasonWriteCmd:      "the command modifies redis data",
	TriggerReasonDangerousCmd:  "the command is a dangerous command",
	TriggerReasonCmdIn:         "the command is in the selected command list",
	ErrHasRunFailCmd:           "A command failed to execute",
	ErrRedisKeyTypeUnsupported: "The built-in view of data type [{{.type}}] is unavailable, please use the command console",
	ErrRedisKeyViewUnsupported: "The view [{{.view}}] does not support the data type [{{.type}}]",
	ErrRedisKeyNotFound:        "The key no longer exists, please refresh and try again",
	ErrRedisDangerousCmd:       "This is a dangerous command which requires the data delete permission",
	ErrRedisKeyAlreadyExist:    "The target key [{{.key}}] already exists, renaming would overwrite it silently, please use another name",
	ErrRedisCopySkipped:        "Copy not performed: the target key [{{.key}}] already exists without replace, or the source key is gone",

	ErrRedisNodesRequired:      "the node list is required in {{.mode}} mode",
	ErrRedisMasterNameRequired: "the master name is required in sentinel mode",
	ErrRedisHostPortRequired:   "the address must be in host:port form, these entries have no port: {{.hosts}}",
}
