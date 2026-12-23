package application

import (
	"context"
	"testing"

	"mayfly-go/pkg/errorx"

	"github.com/stretchr/testify/require"
)

func TestParseMachineServices(t *testing.T) {
	output := "UNIT LOAD ACTIVE SUB DESCRIPTION\n" +
		"sshd.service loaded active running OpenSSH Daemon\n" +
		"failed.service not-found inactive dead Failed Service\n" +
		"\n"
	services := parseMachineServices(output)
	require.Len(t, services, 2)
	require.Equal(t, &MachineServiceInfo{
		Name: "sshd.service", Load: "loaded", Active: "active", Sub: "running", Description: "OpenSSH Daemon",
	}, services[0])
}

func TestParseMachineUnitFileStates(t *testing.T) {
	states := parseMachineUnitFileStates("UNIT FILE STATE PRESET\nsshd.service enabled enabled\ncustom.service disabled disabled\n")
	require.Equal(t, "enabled", states["sshd.service"])
	require.Equal(t, "disabled", states["custom.service"])
}

func TestParseMachineServiceStatus(t *testing.T) {
	info := parseMachineServiceStatus("nginx.service", "LoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=enabled\nDescription=nginx web server\n")
	require.Equal(t, "loaded", info.Load)
	require.Equal(t, "active", info.Active)
	require.Equal(t, "running", info.Sub)
	require.Equal(t, "enabled", info.UnitFileState)
	require.Equal(t, "nginx web server", info.Description)
}

func TestMachineServiceActionRejectsUntrustedInputBeforeConnecting(t *testing.T) {
	app := new(machineServiceImpl)
	_, err := app.Action(context.Background(), "machine_1", "sshd.service; shutdown", "start")
	require.Error(t, err)
	_, err = app.Action(context.Background(), "machine_1", "sshd.service", "delete")
	require.Error(t, err)
}

type machineServiceAccessStub struct {
	MachineAccess
	err    error
	called bool
}

func (m *machineServiceAccessStub) CheckByCode(context.Context, string) error {
	m.called = true
	return m.err
}

func (m *machineServiceAccessStub) CheckDefaultByCode(context.Context, string) error {
	m.called = true
	return m.err
}

func TestMachineServiceChecksResourceBeforeConnecting(t *testing.T) {
	denied := errorx.NewBiz("denied")
	access := &machineServiceAccessStub{err: denied}
	app := &machineServiceImpl{machineAccess: access}

	_, err := app.List(context.Background(), "machine_7")
	require.ErrorIs(t, err, denied)
	require.True(t, access.called)

	access.called = false
	_, err = app.Action(context.Background(), "machine_7", "sshd.service", "status")
	require.ErrorIs(t, err, denied)
	require.True(t, access.called)
}
