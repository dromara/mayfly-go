package application

import (
	"reflect"
	"strings"
	"testing"

	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// TestMachineCertSubtreeGolden 机器子树 = 核心内置凭证节点（BuildCertNodeDescriptors）。
// 输出结构（顺序/Code/Name/Type/空 children）必须与期望描述符完全一致。
func TestMachineCertSubtreeGolden(t *testing.T) {
	certs := []*tagentity.ResourceAuthCert{
		{Code: "certA", Username: "root"},
		{Code: "certB"},
		{Code: "certC", Username: "deploy"},
	}
	got := resourceapp.BuildCertNodeDescriptors(certs)
	want := []*resourceapp.TreeNodeDescriptor{
		{Type: consts.ResourceTypeAuthCert, Code: "certA", Name: "root"},
		{Type: consts.ResourceTypeAuthCert, Code: "certB", Name: "certB"},
		{Type: consts.ResourceTypeAuthCert, Code: "certC", Name: "deploy"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("machine cert node descriptors mismatch:\n got: %#v\nwant: %#v", got, want)
	}
	for i, node := range got {
		if node.Children != nil {
			t.Fatalf("cert node[%d] must keep nil children, got %#v", i, node.Children)
		}
	}
}

// 机器类型不再注册 TagNodeProvider：凭证子节点由核心内置产出，无需空壳 provider。
func TestMachineTypeHasNoTagNodeProvider(t *testing.T) {
	for _, s := range resourceapp.RegistrySummary() {
		if s.Type != consts.ResourceTypeMachine {
			continue
		}
		for _, h := range s.Hooks {
			if strings.HasPrefix(h, "tagNodes") {
				t.Fatalf("machine type must not register tag node provider, got hook %q", h)
			}
		}
		return
	}
	t.Fatal("machine resource type not registered")
}
