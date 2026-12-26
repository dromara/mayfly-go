package dto

import (
	"mayfly-go/internal/machine/domain/entity"
)

// MachineFileOp 机器文件操作参数（统一资源模型口径：机器以 code 标识，协议以 variant 标识）
type MachineFileOp struct {
	MachineCode  string `json:"machineCode" binding:"required" form:"machineCode"`
	Variant      string `json:"variant" binding:"required" form:"variant"`
	AuthCertCode string `json:"authCertCode"  binding:"required" form:"authCertCode"` // 授权凭证
	Path         string `json:"path" form:"path"`                                     // 文件路径
}

type SaveMachineCronJob struct {
	CronJob   *entity.MachineCronJob
	CodePaths []string
}

// BatchCmdResult 单台机器的批量命令执行结果。
// 单台失败/超时不影响他台，逐台聚合后整体返回
type BatchCmdResult struct {
	MachineCode  string `json:"machineCode"`
	Name         string `json:"name"`
	Ip           string `json:"ip"`
	Port         int    `json:"port"`
	AuthCertCode string `json:"authCertCode"`
	Username     string `json:"username"`

	Success      bool   `json:"success"`
	Output       string `json:"output"`
	Error        string `json:"error"`
	PolicyNotice string `json:"policyNotice"` // 命令策略「仅提醒」命中提示（不是失败）
	CostMs       int64  `json:"costMs"`
	Timeout      bool   `json:"timeout"`
}
