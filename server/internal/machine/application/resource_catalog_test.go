package application

import (
	"context"
	"testing"

	"mayfly-go/internal/machine/domain/entity"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// fakeCatalogTagTree 只实现目录展开用到的 GetAccountTags，其余方法走嵌入接口
type fakeCatalogTagTree struct {
	tagapp.TagTreeReader
	codePaths []string
	queries   []*tagentity.TagTreeQuery
}

func (f *fakeCatalogTagTree) GetAccountTags(ctx context.Context, _ uint64, query *tagentity.TagTreeQuery) tagdto.SimpleTagTrees {
	f.queries = append(f.queries, query)
	res := make(tagdto.SimpleTagTrees, 0, len(f.codePaths))
	for _, cp := range f.codePaths {
		res = append(res, &tagdto.SimpleTagTree{CodePath: cp})
	}
	return res
}

func withCatalogTagTree(t *testing.T, tree tagapp.TagTreeReader) {
	t.Helper()
	old := catalogTagTreeApp
	catalogTagTreeApp = func() tagapp.TagTreeReader { return tree }
	t.Cleanup(func() { catalogTagTreeApp = old })
}

func TestVisibleMachineAuthCerts(t *testing.T) {
	codePaths := []string{
		"tag1/1|mc-1/5|certA/",
		"tag1/1|mc-1/5|certB/",
		"tag1/1|mc-1/5|certA/",
		"tag1/1|mc-2/5|certC/",
		"tag1/1|mc-1/",
		"tag1/1|mc-1/5|/",
	}
	got := visibleMachineAuthCerts(codePaths, "mc-1")
	if len(got) != 2 || got[0] != "certA" || got[1] != "certB" {
		t.Fatalf("visibleMachineAuthCerts(mc-1) = %v, want [certA certB]", got)
	}
	if other := visibleMachineAuthCerts(codePaths, "mc-2"); len(other) != 1 || other[0] != "certC" {
		t.Fatalf("visibleMachineAuthCerts(mc-2) = %v, want [certC]", other)
	}
	if none := visibleMachineAuthCerts(codePaths, "mc-missing"); len(none) != 0 {
		t.Fatalf("visibleMachineAuthCerts(mc-missing) = %v, want empty", none)
	}
}

func TestMachineTargetProviderListTargetsScopesToVisibleCerts(t *testing.T) {
	tree := &fakeCatalogTagTree{codePaths: []string{
		"tag1/1|mc-1/5|certA/",
		"tag1/1|mc-1/5|certB/",
		"tag1/1|mc-1/5|certA/",
		"tag1/1|mc-2/5|certC/",
	}}
	withCatalogTagTree(t, tree)

	provider := machineTargetProvider{}
	r := &resentity.Resource{
		Code: "mc-1", Name: "aliyun", Host: "10.0.0.1", Port: 22,
		Variant: entity.MachineVariantSsh, Status: resentity.StatusEnable,
	}
	targets, err := provider.ListTargets(context.Background(), r, 7)
	if err != nil {
		t.Fatalf("ListTargets failed: %v", err)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets for mc-1, got %d: %+v", len(targets), targets)
	}
	if targets[0].Extra["authCertCode"] != "certA" || targets[1].Extra["authCertCode"] != "certB" {
		t.Fatalf("unexpected cert names: %+v", targets)
	}
	if targets[0].Id != "mc-1:certA" || targets[0].Detail["ip"] != "10.0.0.1" || targets[0].Detail["port"] != "22" {
		t.Fatalf("unexpected target: %+v", targets[0])
	}
	if len(tree.queries) != 1 {
		t.Fatalf("expected single tag query, got %d", len(tree.queries))
	}
	if len(tree.queries[0].TypePaths) != 1 {
		t.Fatalf("unexpected type paths: %v", tree.queries[0].TypePaths)
	}
	gotTypes := tree.queries[0].TypePaths[0].ToTagTypes()
	if len(gotTypes) != 2 || gotTypes[0] != tagentity.TagTypeMachine || gotTypes[1] != tagentity.TagTypeAuthCert {
		t.Fatalf("unexpected type paths: %v", tree.queries[0].TypePaths)
	}
}

func TestMachineTargetProviderSkipsDisabledAndNonSsh(t *testing.T) {
	tree := &fakeCatalogTagTree{codePaths: []string{"tag1/1|mc-1/5|certA/"}}
	withCatalogTagTree(t, tree)
	provider := machineTargetProvider{}

	cases := []struct {
		name string
		r    *resentity.Resource
	}{
		{"nil resource", nil},
		{"disabled", &resentity.Resource{Code: "mc-1", Variant: entity.MachineVariantSsh, Status: resentity.StatusDisable}},
		{"rdp", &resentity.Resource{Code: "mc-1", Variant: entity.MachineVariantRdp, Status: resentity.StatusEnable}},
		{"vnc", &resentity.Resource{Code: "mc-1", Variant: entity.MachineVariantVnc, Status: resentity.StatusEnable}},
		{"empty code", &resentity.Resource{Code: "", Variant: entity.MachineVariantSsh, Status: resentity.StatusEnable}},
	}
	for _, c := range cases {
		targets, err := provider.ListTargets(context.Background(), c.r, 7)
		if err != nil {
			t.Fatalf("%s: ListTargets failed: %v", c.name, err)
		}
		if len(targets) != 0 {
			t.Errorf("%s: expected no targets, got %+v", c.name, targets)
		}
	}
	if len(tree.queries) != 0 {
		t.Fatalf("skipped resources must not query tag tree, got %d queries", len(tree.queries))
	}
}

func TestMachineTargetProviderNoVisibleCerts(t *testing.T) {
	withCatalogTagTree(t, &fakeCatalogTagTree{})
	provider := machineTargetProvider{}
	r := &resentity.Resource{Code: "mc-1", Name: "aliyun", Variant: entity.MachineVariantSsh, Status: resentity.StatusEnable}
	targets, err := provider.ListTargets(context.Background(), r, 7)
	if err != nil || len(targets) != 0 {
		t.Fatalf("expected no targets when account has no tags, got %v err=%v", targets, err)
	}
	var _ resourceapp.OperationTargetProvider = provider
}
