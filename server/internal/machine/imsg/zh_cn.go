package imsg

import "mayfly-go/pkg/i18n"

var Zh_CN = map[i18n.MsgId]string{
	LogMachineSave:         "机器-保存",
	LogMachineDelete:       "机器-删除",
	LogMachineChangeStatus: "机器-调整状态",
	LogMachineKillProcess:  "机器-终止进程",
	LogMachineTerminalOp:   "机器-终端操作",

	ErrMachineNotFound:   "目标机器不存在",
	ErrMachineExist:      "该机器信息已存在",
	ErrSshTunnelCircular: "存在循环隧道，请重新选择隧道机器",

	// file
	LogMachineFileConfSave:     "机器-新增文件配置",
	LogMachineFileConfDelete:   "机器-删除文件配置",
	LogMachineFileRead:         "机器-读取文件内容",
	LogMachineFileDownload:     "机器-文件下载",
	LogMachineFileModify:       "机器-修改文件内容",
	LogMachineFileCreate:       "机器-创建文件or目录",
	LogMachineFileUpload:       "机器-文件上传",
	LogMachineFileUploadFolder: "机器-文件夹上传",
	LogMachineFileDelete:       "机器-删除文件or文件夹",
	LogMachineFileCopy:         "机器-拷贝文件",
	LogMachineFileMove:         "机器-移动文件",
	LogMachineFileRename:       "机器-文件重命名",

	ErrFileTooLargeUseDownload: "该文件超过1m，请使用下载查看",
	ErrUploadFileOutOfLimit:    "文件大小不能超过{{.size}}字节",
	ErrFileUploadFail:          "文件上传失败",
	MsgUploadFileSuccess:       "文件上传成功",

	LogMachineCronJobSave:   "机器-保存计划任务",
	LogMachineCronJobDelete: "机器-删除计划任务",
	LogMachineCronJobRun:    "机器-执行计划任务",
	ErrCronJobSpecInvalid:   "计划任务的 cron 表达式【{{.cron}}】非法，任务不会按计划执行：{{.reason}}",

	ErrCronJobNotifyTmplRequired: "计划任务已设置结果通知，但未绑定通知消息模板，通知将无法发送",

	LogMachineSecurityCmdSave:   "机器-安全-保存命令配置",
	LogMachineSecurityCmdDelete: "机器-安全-删除命令配置",
	TerminalCmdDisable:          "该命令已被禁用",

	TerminalCmdBlocked:      "命令已被拦截：{{.cmd}}",
	TerminalCmdUnconfirmed:  "无法确认命令内容，已阻止执行（请重试；若持续出现请联系管理员）",
	TerminalCmdBatchDropped: "同批输入中后续命令被拦截，本条随整批丢弃未执行",

	TriggerReasonCmdBlacklisted: "命中管理员配置的命令黑名单",
	TriggerReasonCmdUnsafe:      "命令含重定向或命令替换等不可静态审计的结构",

	LogMachineHostKeyDelete: "机器-撤销主机密钥信任",
	ErrHostKeyMismatch:      "主机 {{.addr}} 公钥指纹校验失败：已信任 {{.oldFp}}，本次为 {{.newFp}}。若该主机确为重装或换钥，请在「主机密钥」管理中撤销旧指纹后重连；否则请立即排查是否存在中间人攻击",
	LogMachineBatchRunCmd:   "机器-批量执行命令",
	ErrBatchMachineIdsEmpty: "请至少选择一台机器",
	ErrBatchCmdEmpty:        "命令内容不能为空",
	ErrBatchExecMaxMachines: "批量执行机器数不能超过 {{.max}} 台",
	ErrBatchConnFailed:      "连接失败：{{.reason}}",
	BatchExecTotalTimeout:   "批量执行整体超时：该台未执行命令",

	ErrMachineNotFoundById: "机器 [{{.machineCode}}] 不存在",

	LogMachineDiskAnalyze:         "机器-磁盘占用分析",
	ErrDiskPathInvalid:            "路径非法：仅允许字母、数字与 . _ / -",
	LogMachineBatchFile:           "机器-批量文件分发",
	ErrBatchFileKeyEmpty:          "请先上传待分发的文件",
	ErrBatchRemotePathEmpty:       "目标目录不能为空",
	ErrBatchRemotePathInvalid:     "目标目录非法：需为绝对路径，且不能含 ; | & $ ` < > ( ) * ? 引号与反斜杠等元字符或 ..",
	ErrBatchFileMaxMachines:       "批量分发机器数不能超过 {{.max}} 台",
	BatchDispatchTotalTimeout:     "批量分发整体超时：该台未分发文件",
	BatchDispatchOnlySsh:          "仅 SSH 机器支持批量文件分发",
	BatchDispatchOpenSourceFailed: "读取源文件失败：{{.reason}}",
	LogMachineServiceAction:       "机器-服务操作",
	LogMachineProbeSave:           "机器-保存探测",
	LogMachineProbeDelete:         "机器-删除探测",
	LogMachineProbeRun:            "机器-执行探测",
	LogMachineExecTaskCreate:      "机器-创建执行任务",
	LogMachineExecTaskDelete:      "机器-删除执行任务",
	LogMachineExecTaskCancel:      "机器-停止执行任务",
	LogMachineExecTaskRetry:       "机器-重试执行任务",

	ErrMachineProxyTypeUnsupported: "不支持的代理类型[{{.proxyType}}]",
	ErrMachineProxyAddrRequired:    "启用 SOCKS5 代理时必须填写代理地址",
	ErrSshTunnelMachineNotFound:    "隧道机器[{{.code}}]不存在或已停用",
	ErrMachineUsedAsTunnel:         "该机器正被其他资源用作 SSH 隧道，请先解除引用再删除",
	ErrMachineHasExecTasks:         "该机器存在等待或执行中的任务，请先结束任务再删除",
	ErrMachineBusy:                 "该机器正在执行其他操作，请稍后再试",
	ErrMachineProbeRunning:         "该机器存在执行中的探测，请稍后再试",
	ErrMachineDisabled:             "机器 [{{.machineCode}}] 已停用",
}
