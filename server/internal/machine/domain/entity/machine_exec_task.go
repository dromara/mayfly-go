package entity

import (
	"mayfly-go/pkg/model"
	"time"
)

const (
	MachineExecTaskPending  int8 = 1
	MachineExecTaskRunning  int8 = 2
	MachineExecTaskSuccess  int8 = 3
	MachineExecTaskFailed   int8 = -1
	MachineExecTaskCanceled int8 = 0
)

// MachineExecTask 一次性命令执行任务，持久化运行态并支持跨实例停止与重试。
type MachineExecTask struct {
	model.Model

	MachineCode    string     `json:"machineCode" form:"machineCode" gorm:"size:32;not null;default:'';index:idx_machine_exec_task_machine;comment:机器code"`
	AuthCertCode   string     `json:"authCertCode" form:"authCertCode" gorm:"not null;size:64;comment:授权凭证编码"`
	Name           string     `json:"name" form:"name" gorm:"not null;size:100;comment:任务名称"`
	Cmd            string     `json:"cmd" form:"cmd" gorm:"type:text;not null;comment:执行命令"`
	Status         int8       `json:"status" gorm:"not null;default:1;comment:1等待 2运行 3成功 -1失败 0取消"`
	TimeoutSeconds int        `json:"timeoutSeconds" gorm:"not null;comment:单次超时秒数"`
	RetryTimes     int8       `json:"retryTimes" gorm:"not null;default:0;comment:失败重试次数"`
	Attempt        int8       `json:"attempt" gorm:"not null;default:0;comment:已尝试次数"`
	RunId          string     `json:"runId" gorm:"size:64;comment:本次运行归属id"`
	Result         string     `json:"result" gorm:"type:text;comment:执行结果"`
	Error          string     `json:"error" gorm:"size:2000;comment:错误信息"`
	StartTime      *time.Time `json:"startTime" gorm:"comment:开始时间"`
	EndTime        *time.Time `json:"endTime" gorm:"comment:结束时间"`
}

func (MachineExecTask) TableName() string {
	return "t_machine_exec_task"
}
