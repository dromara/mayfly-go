package resource

import (
	"context"
	"errors"
	"testing"

	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
)

type fakeDescriber struct {
	title  string
	detail map[string]any
}

func (f fakeDescriber) Describe(r *resentity.Resource) (string, map[string]any) {
	title := f.title
	if title == "" {
		title = r.Name
	}
	return title, f.detail
}

type fakeTargetProvider struct {
	targets map[string][]*resourceapp.OperationTarget
	err     error
}

func (f fakeTargetProvider) ListTargets(_ context.Context, r *resentity.Resource, _ uint64) ([]*resourceapp.OperationTarget, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.targets[r.Code], nil
}

// withCatalogHooks 替换通用目录外部依赖（注册表能力 + 可达资源列表），测试结束还原
func withCatalogHooks(t *testing.T,
	keys []string,
	describer resourceapp.ResourceDescriber,
	targets resourceapp.OperationTargetProvider,
	list func(ctx context.Context, accountId uint64, typ int8) ([]*resentity.Resource, error),
) {
	t.Helper()
	oldKeys := resourceTypeKeysForCatalog
	oldDesc := getResourceDescriber
	oldTargets := getOperationTargetProvider
	oldList := listAccessibleResources
	oldByKey := resourceTypeByKeyForCatalog
	t.Cleanup(func() {
		resourceTypeKeysForCatalog = oldKeys
		getResourceDescriber = oldDesc
		getOperationTargetProvider = oldTargets
		listAccessibleResources = oldList
		resourceTypeByKeyForCatalog = oldByKey
	})

	resourceTypeKeysForCatalog = func() []string { return keys }
	getResourceDescriber = func(typ int8) (resourceapp.ResourceDescriber, bool) {
		if describer == nil {
			return nil, false
		}
		return describer, true
	}
	getOperationTargetProvider = func(typ int8) (resourceapp.OperationTargetProvider, bool) {
		if targets == nil {
			return nil, false
		}
		return targets, true
	}
	listAccessibleResources = list
	resourceTypeByKeyForCatalog = func(key string) (int8, bool) {
		if key == TypeMachine {
			return 1, true
		}
		if key == TypeDb {
			return 2, true
		}
		return 0, false
	}
}

// TestCatalogExpandsTargets 通用目录按 OperationTargetProvider 展开目标，并合并描述器明细
func TestCatalogExpandsTargets(t *testing.T) {
	resources := []*resentity.Resource{
		{Code: "mc-1", Name: "aliyun", Host: "10.0.0.1", Port: 22},
		{Code: "mc-2", Name: "no-cert", Host: "10.0.0.2", Port: 22},
	}
	withCatalogHooks(t, []string{TypeMachine},
		fakeDescriber{detail: map[string]any{"ip": "10.0.0.1", "port": 22}},
		fakeTargetProvider{targets: map[string][]*resourceapp.OperationTarget{
			"mc-1": {{
				Id: "mc-1:certA", Code: "mc-1", Name: "aliyun", Description: "10.0.0.1:22",
				Detail: map[string]string{"ip": "10.0.0.1", "port": "22", "authCertName": "certA"},
				Extra:  map[string]string{"authCertName": "certA"},
			}},
		}},
		func(context.Context, uint64, int8) ([]*resentity.Resource, error) { return resources, nil },
	)

	app := NewApp()
	res, err := app.List(context.Background(), 1, &Query{Types: []string{TypeMachine}})
	if err != nil {
		t.Fatal(err)
	}
	// 无目标的 mc-2 不产出
	if len(res) != 1 {
		t.Fatalf("expected 1 resource, got %d", len(res))
	}
	r := res[0]
	if r.Type != TypeMachine || r.Code != "mc-1" || r.Name != "aliyun" {
		t.Fatalf("unexpected resource: %+v", r)
	}
	if r.Detail["authCertName"] != "certA" || r.Detail["ip"] != "10.0.0.1" {
		t.Fatalf("unexpected detail: %v", r.Detail)
	}
	if cert, _ := r.Extra[ExtraKeyAuthCertName].(string); cert != "certA" {
		t.Fatalf("unexpected extra: %v", r.Extra)
	}
}

// TestCatalogTypesFromRegistry Types 包含注册表中具备目标能力的类型，显式 provider 优先且不重复
func TestCatalogTypesFromRegistry(t *testing.T) {
	withCatalogHooks(t, []string{TypeMachine, TypeDb}, nil, nil, nil)
	app := NewApp()
	app.RegisterProvider(&fakeProvider{typ: TypeDb})

	types := app.Types()
	if len(types) != 2 || types[0] != TypeDb || types[1] != TypeMachine {
		t.Fatalf("expected [db machine], got %v", types)
	}
}

// TestCatalogErrorPropagates 目标提供者失败时整体失败
func TestCatalogErrorPropagates(t *testing.T) {
	wantErr := errors.New("targets failed")
	withCatalogHooks(t, []string{TypeMachine}, nil,
		fakeTargetProvider{err: wantErr},
		func(context.Context, uint64, int8) ([]*resentity.Resource, error) {
			return []*resentity.Resource{{Code: "mc-1", Name: "m"}}, nil
		},
	)

	app := NewApp()
	if _, err := app.List(context.Background(), 1, nil); !errors.Is(err, wantErr) {
		t.Fatalf("expected error %v, got %v", wantErr, err)
	}
}

// TestCatalogUnknownTypeSkipped 未知类型不产出且不报错
func TestCatalogUnknownTypeSkipped(t *testing.T) {
	withCatalogHooks(t, []string{TypeMachine}, nil, nil, nil)
	app := NewApp()
	res, err := app.List(context.Background(), 1, &Query{Types: []string{"unknown"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Fatalf("expected empty result, got %v", res)
	}
}
