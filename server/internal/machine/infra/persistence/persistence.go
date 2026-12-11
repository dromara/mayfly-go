package persistence

import (
	"mayfly-go/pkg/ioc"
)

func InitIoc() {
	ioc.Register(newMachineRepo())
	ioc.Register(newMachineFileRepo())
	ioc.Register(newMachineScriptRepo())
	ioc.Register(newMachineCronJobRepo())
	ioc.Register(newMachineCronJobExecRepo())
	ioc.Register(newMachineTermOpRepoImpl())
	ioc.Register(newMachineCmdConfRepo())
	ioc.Register(newMachineHostKeyRepo())
	ioc.Register(newMachineMetricRepo())
	ioc.Register(newMachineProbeRepo())
	ioc.Register(newMachineProbeCheckRepo())
	ioc.Register(newMachineExecTaskRepo())
}
