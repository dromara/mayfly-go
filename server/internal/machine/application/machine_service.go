package application

import (
	"context"
	"fmt"
	"mayfly-go/pkg/errorx"
	"regexp"
	"strings"
	"time"
)

const machineServiceTimeout = 15 * time.Second

var machineServiceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.@:+\\-]+$`)

// MachineServiceInfo systemd 服务运行态。UnitFileState 用于区分“正在运行”和“开机自启”。
type MachineServiceInfo struct {
	Name          string `json:"name"`
	Load          string `json:"load"`
	Active        string `json:"active"`
	Sub           string `json:"sub"`
	UnitFileState string `json:"unitFileState"`
	Description   string `json:"description"`
}

// MachineService 提供 Linux systemd 服务生命周期管理，不持久化远端运行态。
type MachineService interface {
	List(ctx context.Context, machineCode string) ([]*MachineServiceInfo, error)
	Action(ctx context.Context, machineCode string, serviceName, action string) (*MachineServiceInfo, error)
}

type machineServiceImpl struct {
	machineApp    Machine       `inject:"T"`
	machineAccess MachineAccess `inject:"T"`
}

var _ MachineService = (*machineServiceImpl)(nil)

func (m *machineServiceImpl) List(ctx context.Context, machineCode string) ([]*MachineServiceInfo, error) {
	if err := m.machineAccess.CheckDefaultByCode(ctx, machineCode); err != nil {
		return nil, err
	}
	cli, err := m.machineApp.GetCliByCode(ctx, machineCode)
	if err != nil {
		return nil, err
	}
	cmd := "systemctl list-units --type=service --all --no-pager --plain"
	if _, err := CheckMachineCmd(ctx, cli.Info.CodePath, cmd); err != nil {
		return nil, err
	}
	output, err := cli.RunWithTimeout(machineServiceTimeout, cmd)
	if err != nil {
		return nil, errorx.NewBizf("list systemd services failed: %s", err.Error())
	}
	services := parseMachineServices(output)
	unitFilesCmd := "systemctl list-unit-files --type=service --no-pager --plain"
	if _, err := CheckMachineCmd(ctx, cli.Info.CodePath, unitFilesCmd); err != nil {
		return nil, err
	}
	unitFiles, err := cli.RunWithTimeout(machineServiceTimeout, unitFilesCmd)
	if err != nil {
		return nil, errorx.NewBizf("list systemd unit files failed: %s", err.Error())
	}
	states := parseMachineUnitFileStates(unitFiles)
	for _, service := range services {
		service.UnitFileState = states[service.Name]
	}
	return services, nil
}

func (m *machineServiceImpl) Action(ctx context.Context, machineCode string, serviceName, action string) (*MachineServiceInfo, error) {
	if !machineServiceNamePattern.MatchString(serviceName) {
		return nil, errorx.NewBiz("invalid systemd service name")
	}
	switch action {
	case "start", "stop", "restart", "enable", "disable", "status":
	default:
		return nil, errorx.NewBizf("unsupported systemd service action: %s", action)
	}

	if err := m.machineAccess.CheckDefaultByCode(ctx, machineCode); err != nil {
		return nil, err
	}
	cli, err := m.machineApp.GetCliByCode(ctx, machineCode)
	if err != nil {
		return nil, err
	}

	cmd := fmt.Sprintf("systemctl %s %s", action, serviceName)
	if _, err := CheckMachineCmd(ctx, cli.Info.CodePath, cmd); err != nil {
		return nil, err
	}
	if action != "status" {
		if output, runErr := cli.RunWithTimeout(machineServiceTimeout, cmd); runErr != nil {
			return nil, errorx.NewBizf("systemctl %s %s failed: %s", action, serviceName, strings.TrimSpace(output))
		}
	}

	showCmd := fmt.Sprintf("systemctl show %s --property=LoadState,ActiveState,SubState,UnitFileState,Description --no-pager", serviceName)
	if _, err := CheckMachineCmd(ctx, cli.Info.CodePath, showCmd); err != nil {
		return nil, err
	}
	output, err := cli.RunWithTimeout(machineServiceTimeout, showCmd)
	if err != nil {
		return nil, errorx.NewBizf("read systemd service status failed: %s", err.Error())
	}
	info := parseMachineServiceStatus(serviceName, output)
	if info.Load == "" && info.Active == "" {
		return nil, errorx.NewBizf("systemd service not found: %s", serviceName)
	}
	return info, nil
}

func parseMachineServices(output string) []*MachineServiceInfo {
	services := make([]*MachineServiceInfo, 0)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] == "UNIT" {
			continue
		}
		services = append(services, &MachineServiceInfo{
			Name:        fields[0],
			Load:        fields[1],
			Active:      fields[2],
			Sub:         fields[3],
			Description: strings.Join(fields[4:], " "),
		})
	}
	return services
}

func parseMachineUnitFileStates(output string) map[string]string {
	states := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] == "UNIT" {
			continue
		}
		states[fields[0]] = fields[2]
	}
	return states
}

func parseMachineServiceStatus(name, output string) *MachineServiceInfo {
	info := &MachineServiceInfo{Name: name}
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "LoadState":
			info.Load = value
		case "ActiveState":
			info.Active = value
		case "SubState":
			info.Sub = value
		case "UnitFileState":
			info.UnitFileState = value
		case "Description":
			info.Description = value
		}
	}
	return info
}
