package vo

import (
	tagentity "mayfly-go/internal/tag/domain/entity"
)

type SimpleMachineVO struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Variant string `json:"variant"`
	Remark  string `json:"remark"`
}

type MachineScriptVO struct {
	Id          *int64  `json:"id"`
	Name        *string `json:"name"`
	Script      *string `json:"script"`
	Type        *int    `json:"type"`
	Category    string  `json:"category"`
	Description *string `json:"description"`
	Params      *string `json:"params"`
	MachineCode string  `json:"machineCode"`
}

// 机器记录任务
type MachineCronJobVO struct {
	tagentity.RelateTags // 标签信息

	Id              uint64 `json:"id"`
	Key             string `json:"key"`
	Name            string `json:"name"`
	Cron            string `json:"cron"` // cron
	Script          string `json:"script"`
	Status          int    `json:"status"`
	SaveExecResType int    `json:"saveExecResType"`

	// 超时/重试/通知三项必须随列表下发：编辑表单用列表行回填，缺字段会让用户改其他项保存时把这几项静默清零
	TimeoutSeconds int    `json:"timeoutSeconds"`
	RetryTimes     int8   `json:"retryTimes"`
	NotifyType     int8   `json:"notifyType"`
	NotifyTmplCode string `json:"notifyTmplCode"`

	Remark  string `json:"remark"`
	Running bool   `json:"running" gorm:"-"` // 是否运行中
}

func (mcj *MachineCronJobVO) GetRelateId() uint64 {
	return mcj.Id
}

type MachineFileVO struct {
	Id          int64  `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Type        int8   `json:"type"`
	MachineCode string `json:"machineCode"`
}

type MachineFileInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Type    string `json:"type"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`

	UID uint32 `json:"uid"`
	GID uint32 `json:"gid"`
}

type MachineFileInfos []MachineFileInfo

func (s MachineFileInfos) Len() int { return len(s) }

func (s MachineFileInfos) Swap(i, j int) { s[i], s[j] = s[j], s[i] }

func (s MachineFileInfos) Less(i, j int) bool {
	if s[i].Type != s[j].Type {
		return s[i].Type > s[j].Type
	}
	return s[i].Name < s[j].Name
}
