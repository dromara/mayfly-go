package form

type MachineProbeForm struct {
	Id              uint64 `json:"id"`
	MachineCode     string `json:"machineCode" binding:"required"`
	Name            string `json:"name" binding:"required"`
	Type            int8   `json:"type" binding:"required"`
	Target          string `json:"target" binding:"required"`
	Port            int    `json:"port"`
	IntervalSeconds int    `json:"intervalSeconds"`
	TimeoutSeconds  int    `json:"timeoutSeconds"`
	Enabled         int8   `json:"enabled"`
	NotifyTmplCode  string `json:"notifyTmplCode"`
}
