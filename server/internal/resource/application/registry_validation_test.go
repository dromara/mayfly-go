package application

import (
	"mayfly-go/internal/resource/domain/entity"
	"strings"
	"testing"
)

// 注册期自检：隧道目标子类型声明写错会在运行期表现为「所有隧道目标被静默拒绝」，必须 fail-fast。
func TestValidateTunnelVariantsAtRegistration(t *testing.T) {
	base := func() TypeDef {
		return TypeDef{
			Type: 1, ModelVersion: 1, Label: "tag.machine", CodePrefix: "mach_",
			Variants:      []VariantDef{{Value: "ssh", Default: true}, {Value: "rdp"}},
			Attrs:         []AttrDef{{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true}},
			IdentityAttrs: []string{"host"},
			Perm:          Perm{Save: "machine:save", Delete: "machine:del"},
		}
	}
	expectPanic := func(t *testing.T, def TypeDef, wantSubstr string) {
		t.Helper()
		defer resetRegistryForTest()
		defer func() {
			r := recover()
			if r == nil {
				t.Fatalf("expected panic containing %q, got none", wantSubstr)
			}
			if msg, ok := r.(string); !ok || !strings.Contains(msg, wantSubstr) {
				t.Fatalf("panic = %v, want substring %q", r, wantSubstr)
			}
		}()
		RegisterType(def)
	}

	// 声明了子类型限制却没声明 TunnelProvider
	def := base()
	def.Capabilities = Capabilities{TunnelVariants: []string{"ssh"}}
	expectPanic(t, def, "TunnelProvider")

	// 子类型不在已声明的 variant 里
	def = base()
	def.Capabilities = Capabilities{TunnelProvider: true, TunnelVariants: []string{"telnet"}}
	expectPanic(t, def, "not a declared variant")

	// 重复声明
	def = base()
	def.Capabilities = Capabilities{TunnelProvider: true, TunnelVariants: []string{"ssh", "ssh"}}
	expectPanic(t, def, "duplicate TunnelVariant")

	// 合法声明应注册成功
	resetRegistryForTest()
	defer resetRegistryForTest()
	def = base()
	def.Capabilities = Capabilities{TunnelProvider: true, TunnelVariants: []string{"ssh"}}
	RegisterType(def)
	rt, ok := registry[1]
	if !ok || len(rt.def.Capabilities.TunnelVariants) != 1 {
		t.Fatalf("valid TunnelVariants should register, got %+v", rt)
	}
}
