package init

import (
	"context"

	"mayfly-go/internal/db/dbm/dbi"
	machineapp "mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/mcm"
)

func init() {
	dbi.RegisterTunnelOpener(machineTunnelOpener{})
}

// machineTunnelOpener 桥接内核的通道抽象与 machine 模块的隧道实现：
// 在组合根注册，使 dbi 内核无需依赖 machine 模块即可具备经中转机建立通道的能力。
type machineTunnelOpener struct{}

func (machineTunnelOpener) Open(ctx context.Context, spec dbi.TunnelSpec) (*dbi.Tunnel, error) {
	stm, err := machineapp.GetMachineApp().GetSshTunnelMachineByCode(ctx, spec.MachineCode)
	if err != nil {
		return nil, err
	}
	host, port, err := stm.OpenSshTunnelByCode(spec.RemoteAddr)
	if err != nil {
		return nil, err
	}
	// 释放钩子绑定具体的 (中转机 code, 原始地址)：关闭时按此键递减通道引用计数
	return dbi.NewTunnel(host, port, func() { mcm.CloseSshTunnelByCode(spec.MachineCode, spec.RemoteAddr) }), nil
}
