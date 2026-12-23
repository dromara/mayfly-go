package form

type MachineScriptForm struct {
	Id          uint64 `json:"id"`
	Name        string `json:"name" binding:"required"`
	MachineCode string `json:"machineCode"` // 公共脚本传空串
	Type        int    `json:"type" binding:"required"`
	Category    string `json:"category"`
	Description string `json:"description" binding:"required"`
	Params      string `json:"params"`
	Script      string `json:"script" binding:"required"`
}

// 机器记录任务
type MachineCronJobForm struct {
	Id              uint64   `json:"id"`
	Name            string   `json:"name" binding:"required"`
	Cron            string   `json:"cron" binding:"required"` // cron
	Script          string   `json:"script" binding:"required"`
	Status          int      `json:"status" binding:"required"`
	SaveExecResType int      `json:"saveExecResType" binding:"required"`
	TimeoutSeconds  int      `json:"timeoutSeconds"`
	RetryTimes      int8     `json:"retryTimes"`
	NotifyType      int8     `json:"notifyType"`
	NotifyTmplCode  string   `json:"notifyTmplCode"`
	Remark          string   `json:"remark"`
	CodePaths       []string `json:"codePaths"`
}
