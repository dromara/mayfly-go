package application

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMachineOpsGuardIsSharedAcrossApps(t *testing.T) {
	guard := &machineOpsGuardImpl{}
	key := machineLifecycleKey("machine_42")
	runID, ok := guard.Acquire(key)
	require.True(t, ok)
	_, ok = guard.Acquire(key)
	require.False(t, ok, "同一守卫实例内，机器删除与配置创建必须互斥")
	require.True(t, guard.Release(key, runID))
	runID2, ok := guard.Acquire(key)
	require.True(t, ok)
	require.True(t, guard.Release(key, runID2))
}
