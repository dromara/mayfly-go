package api

import (
	"context"
	"mayfly-go/internal/machine/application"
	"mayfly-go/pkg/errorx"
	"testing"

	"github.com/stretchr/testify/require"
)

type scriptMachineAccessStub struct {
	application.MachineAccess
	called bool
	err    error
}

func (s *scriptMachineAccessStub) CheckById(context.Context, uint64) error {
	s.called = true
	return s.err
}

func TestScriptMachineAccessAllowsCommonSentinelWithoutMachineLookup(t *testing.T) {
	denied := errorx.NewBiz("denied")
	access := &scriptMachineAccessStub{err: denied}
	handler := &MachineScript{machineAccess: access}

	require.NoError(t, handler.checkScriptMachineAccess(context.Background(), application.Common_Script_Machine_Id))
	require.False(t, access.called, "公共脚本哨兵不是真实机器，不能触发机器鉴权")

	require.ErrorIs(t, handler.checkScriptMachineAccess(context.Background(), 42), denied)
	require.True(t, access.called, "私有脚本必须按真实机器做资源鉴权")
}
