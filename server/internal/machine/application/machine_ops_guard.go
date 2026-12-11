package application

import (
	"mayfly-go/pkg/taskx"
	"strconv"
)

// MachineOpsGuard 机器运维操作共享的跨实例生命周期守卫。
//
// 探测、执行任务与机器删除必须使用同一实例，否则进程内互斥看似生效，
// 实际不同应用各持一份 RunGuard，无法阻止“删除后仍写入”的竞态。
type MachineOpsGuard interface {
	Acquire(key string) (string, bool)
	Release(key, runId string) bool
	RequestStop(key string) error
	IsStopRequested(key, runId string) (bool, error)
	IsCurrentRun(key, runId string) (bool, error)
	CurrentRunId(key string) (string, bool, error)
	ClearStopRequest(key, runId string) error
}

type machineOpsGuardImpl struct {
	guard taskx.RunGuard[string]
}

var _ MachineOpsGuard = (*machineOpsGuardImpl)(nil)

func (m *machineOpsGuardImpl) Acquire(key string) (string, bool) {
	return m.guard.AcquireWithRunId(key)
}

func (m *machineOpsGuardImpl) Release(key, runId string) bool {
	return m.guard.ReleaseWithRunId(key, runId)
}

func (m *machineOpsGuardImpl) RequestStop(key string) error {
	return m.guard.RequestStop(key)
}

func (m *machineOpsGuardImpl) IsStopRequested(key, runId string) (bool, error) {
	return m.guard.IsStopRequested(key, runId)
}

func (m *machineOpsGuardImpl) IsCurrentRun(key, runId string) (bool, error) {
	return m.guard.IsCurrentRun(key, runId)
}

func (m *machineOpsGuardImpl) CurrentRunId(key string) (string, bool, error) {
	return m.guard.CurrentRunId(key)
}

func (m *machineOpsGuardImpl) ClearStopRequest(key, runId string) error {
	return m.guard.ClearStopRequest(key, runId)
}

func machineLifecycleKey(machineId uint64) string {
	return "machine-lifecycle:" + strconv.FormatUint(machineId, 10)
}
