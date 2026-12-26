package application

import (
	"context"
	"mayfly-go/internal/resource/application/dto"
	"testing"
)

// 隧道目标子类型的准入由类型声明（Capabilities.TunnelVariants）决定：
// 声明后只有这些子类型可作隧道入口，核心校验按声明收口，不写死具体子类型值
// （机器只有 ssh 能建 SSH 隧道，rdp/vnc 不能——由机器类型自己声明）。
func TestTunnelVariantsAreEnforced(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	RegisterType(TypeDef{
		Type: 1, ModelVersion: 1, Label: "tag.machine", CodePrefix: "machine_",
		AttrSets:      []string{AttrSetHost, AttrSetHostPort, AttrSetVariant, AttrSetTunnel},
		Variants:      []VariantDef{{Value: "ssh", Default: true}, {Value: "rdp"}},
		IdentityAttrs: []string{AttrHost, AttrPort},
		Perm:          Perm{Save: "resource:machine:save", Delete: "resource:machine:del"},
		Capabilities:  Capabilities{TunnelProvider: true, TunnelVariants: []string{"ssh"}},
	})

	sshMachine, err := env.app.Save(ctx, &dto.SaveReq{Type: 1, Name: "ssh-m", Host: "10.0.0.9", Port: 22, Variant: "ssh", Tags: []string{"tag/"}})
	if err != nil {
		t.Fatalf("create ssh machine: %v", err)
	}
	rdpMachine, err := env.app.Save(ctx, &dto.SaveReq{Type: 1, Name: "rdp-m", Host: "10.0.0.10", Port: 3389, Variant: "rdp", Tags: []string{"tag/"}})
	if err != nil {
		t.Fatalf("create rdp machine: %v", err)
	}

	ok := createReq(7, "tunneled", "10.0.0.2", 6379)
	ok.SshTunnelMachineCode = sshMachine.Code
	if _, err := env.app.Save(ctx, ok); err != nil {
		t.Fatalf("声明内的子类型应可作隧道: %v", err)
	}

	bad := createReq(7, "tunneled-bad", "10.0.0.3", 6379)
	bad.SshTunnelMachineCode = rdpMachine.Code
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("声明外的子类型不得作为隧道入口")
	}
}

// 未声明 TunnelVariants 的隧道提供方类型：全部子类型都可作隧道（保持既有行为）
func TestTunnelVariantsUnsetAllowsAllVariants(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	RegisterType(TypeDef{
		Type: 1, ModelVersion: 1, Label: "tag.machine", CodePrefix: "machine_",
		AttrSets:      []string{AttrSetHost, AttrSetHostPort, AttrSetVariant, AttrSetTunnel},
		Variants:      []VariantDef{{Value: "ssh", Default: true}, {Value: "rdp"}},
		IdentityAttrs: []string{AttrHost, AttrPort},
		Perm:          Perm{Save: "resource:machine:save", Delete: "resource:machine:del"},
		Capabilities:  Capabilities{TunnelProvider: true},
	})

	machine, err := env.app.Save(ctx, &dto.SaveReq{Type: 1, Name: "rdp-m", Host: "10.0.0.10", Port: 3389, Variant: "rdp", Tags: []string{"tag/"}})
	if err != nil {
		t.Fatalf("create machine: %v", err)
	}
	req := createReq(7, "tunneled", "10.0.0.2", 6379)
	req.SshTunnelMachineCode = machine.Code
	if _, err := env.app.Save(ctx, req); err != nil {
		t.Fatalf("未声明子类型限制时应放行: %v", err)
	}
}
