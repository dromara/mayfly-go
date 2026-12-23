package form

type MachineExecTaskForm struct {
	MachineCode    string `json:"machineCode" binding:"required"`
	AuthCertName   string `json:"authCertName" binding:"required"`
	Name           string `json:"name" binding:"required"`
	Cmd            string `json:"cmd" binding:"required"`
	TimeoutSeconds int    `json:"timeoutSeconds"`
	RetryTimes     int8   `json:"retryTimes"`
}
