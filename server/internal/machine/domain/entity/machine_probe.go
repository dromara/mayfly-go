package entity

import (
	"mayfly-go/pkg/model"
	"time"
)

const (
	MachineProbeTypeTCP  int8 = 1
	MachineProbeTypeHTTP int8 = 2
	MachineProbeTypeTLS  int8 = 3

	MachineProbeStatusUnknown int8 = -1
	MachineProbeStatusUp      int8 = 1
	MachineProbeStatusDown    int8 = 0

	MachineProbeEnabled  int8 = 1
	MachineProbeDisabled int8 = -1

	MachineProbeNotifyPending int8 = 1
	MachineProbeNotifySent    int8 = 2
	MachineProbeNotifyFailed  int8 = -1
)

// MachineProbe 机器关联的服务探测配置。探测由平台网络直接执行，目标必须解析到所关联机器。
type MachineProbe struct {
	model.Model

	MachineCode     string     `json:"machineCode" form:"machineCode" gorm:"size:32;not null;default:'';index:idx_machine_probe_machine;comment:机器code"`
	Name            string     `json:"name" form:"name" gorm:"not null;size:100;comment:名称"`
	Type            int8       `json:"type" form:"type" gorm:"not null;comment:1TCP 2HTTP 3TLS"`
	Target          string     `json:"target" form:"target" gorm:"not null;size:500;comment:目标地址"`
	Port            int        `json:"port" form:"port" gorm:"comment:端口"`
	IntervalSeconds int        `json:"intervalSeconds" form:"intervalSeconds" gorm:"not null;comment:探测间隔秒数"`
	TimeoutSeconds  int        `json:"timeoutSeconds" form:"timeoutSeconds" gorm:"not null;comment:单次超时秒数"`
	Enabled         int8       `json:"enabled" form:"enabled" gorm:"not null;comment:1启用 -1禁用"`
	Status          int8       `json:"status" gorm:"not null;default:-1;comment:1正常 0异常 -1未知"`
	LastLatencyMs   int64      `json:"lastLatencyMs" gorm:"comment:最近延迟毫秒"`
	LastError       string     `json:"lastError" gorm:"size:1000;comment:最近错误"`
	LastCheckTime   *time.Time `json:"lastCheckTime" gorm:"comment:最近探测时间"`
	NextCheckTime   *time.Time `json:"nextCheckTime" gorm:"index:idx_machine_probe_due;comment:下次探测时间"`
	NotifyTmplCode  string     `json:"notifyTmplCode" gorm:"size:64;comment:状态变化通知模板code"`
}

func (MachineProbe) TableName() string {
	return "t_machine_probe"
}

// MachineProbeCheck 探测历史采样，追加写并定期物理清理。
type MachineProbeCheck struct {
	model.CreateModelNLD

	ProbeId   uint64    `json:"probeId" gorm:"not null;index:idx_machine_probe_check,priority:1;comment:探测id"`
	Success   bool      `json:"success" gorm:"not null;comment:是否成功"`
	LatencyMs int64     `json:"latencyMs" gorm:"comment:延迟毫秒"`
	Error     string    `json:"error" gorm:"size:1000;comment:错误"`
	CheckTime time.Time `json:"checkTime" gorm:"not null;index:idx_machine_probe_check,priority:2;comment:探测时间"`

	NotifyStatus   int8   `json:"notifyStatus" gorm:"not null;default:0;comment:1待通知 2已通知 -1失败"`
	NotifyTimes    int    `json:"notifyTimes" gorm:"not null;default:0;comment:通知尝试次数"`
	NotifyTmplCode string `json:"notifyTmplCode" gorm:"size:64;comment:通知模板code"`
	NotifyParams   string `json:"notifyParams" gorm:"type:text;comment:通知参数JSON"`
	NotifyError    string `json:"notifyError" gorm:"size:1000;comment:最近通知错误"`
}

func (MachineProbeCheck) TableName() string {
	return "t_machine_probe_check"
}
