package application

import (
	"mayfly-go/internal/flow/domain/repository"
	"mayfly-go/pkg/ioc"
)

func InitIoc() {
	ioc.Register(new(procdefAppImpl))
	ioc.Register(new(procinstAppImpl))
	ioc.Register(new(executionAppImpl))

	ioc.Register(new(procinstTaskAppImpl))
	ioc.Register(new(hisProcinstOpAppImpl))
	ioc.Register(new(ruleSegmentAppImpl))
}

func Init() {
	GetExecutionApp().Init()
	GetProcinstTaskApp().Init()
	InitBizHandleSweep()
}

func GetProcdefApp() Procdef {
	return ioc.Get[Procdef]()
}

func GetProcinstApp() Procinst {
	return ioc.Get[Procinst]()
}

func GetExecutionApp() Execution {
	return ioc.Get[Execution]()
}

func GetHisProcinstOpApp() HisProcinstOp {
	return ioc.Get[HisProcinstOp]()
}

func GetProcinstTaskApp() ProcinstTask {
	return ioc.Get[ProcinstTask]()
}

// getProcinstTaskCandidateRepo 候选人仓储的包内访问入口：游离的节点行为逻辑不直接依赖
// infra 包，统一经领域接口解析。
func getProcinstTaskCandidateRepo() repository.ProcinstTaskCandidate {
	return ioc.Get[repository.ProcinstTaskCandidate]()
}
