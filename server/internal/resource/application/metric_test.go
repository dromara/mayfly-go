package application

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
)

type fakeMetricProvider struct {
	snap        *MetricSnapshot
	err         error
	gotResource *entity.Resource
	gotMetrics  []string
	calls       int
}

func (f *fakeMetricProvider) ResourceName(r *entity.Resource) string {
	if r == nil {
		return ""
	}
	return r.Name
}

func (f *fakeMetricProvider) CollectMetrics(_ context.Context, r *entity.Resource, metrics []string) (*MetricSnapshot, error) {
	f.calls++
	f.gotResource = r
	f.gotMetrics = metrics
	if f.err != nil {
		return nil, f.err
	}
	return f.snap, nil
}

func registerMetricTestType(provider MetricProvider) {
	RegisterType(TypeDef{
		Type: 6, ModelVersion: 1, Label: "tag.es", CodePrefix: "es_",
		AttrSets: []string{AttrSetHost, AttrSetHostPort}, IdentityAttrs: []string{AttrHost, AttrPort},
		Perm: Perm{Save: "resource:es:save", Delete: "resource:es:del"},
	}, WithMetricProvider(func() MetricProvider { return provider }))
}

// CollectMetrics 统一走注册的 MetricProvider：一次批量采样、补齐未返回指标为不可判定
func TestCollectMetricsUsesRegisteredProvider(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	provider := &fakeMetricProvider{snap: &MetricSnapshot{
		Values:      map[string]float64{"cpu_rate": 42},
		Unavailable: map[string]string{"mem_rate": "no data"},
	}}
	registerMetricTestType(provider)

	vo, err := env.app.Save(ctx, &dto.SaveReq{Type: 6, Name: "es1", Host: "10.0.0.1", Port: 9200, Tags: []string{"tag/"}})
	if err != nil {
		t.Fatalf("save: %v", err)
	}

	snap, err := env.app.CollectMetrics(ctx, 6, vo.Code, []string{"cpu_rate", "mem_rate", "disk_usage"})
	if err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1 batch sample", provider.calls)
	}
	if provider.gotResource == nil || provider.gotResource.Code != vo.Code || provider.gotResource.Name != "es1" {
		t.Fatalf("provider resource = %+v, want persisted resource", provider.gotResource)
	}
	if len(provider.gotMetrics) != 3 {
		t.Fatalf("provider metrics = %v, want 3 requested metrics", provider.gotMetrics)
	}
	if snap.Values["cpu_rate"] != 42 {
		t.Errorf("Values[cpu_rate] = %v, want 42", snap.Values["cpu_rate"])
	}
	if snap.Unavailable["mem_rate"] != "no data" {
		t.Errorf("Unavailable[mem_rate] = %q, want provider reason", snap.Unavailable["mem_rate"])
	}
	if snap.Unavailable["disk_usage"] == "" {
		t.Error("metric not returned by provider must be marked unavailable")
	}
	if snap.SampledAt.IsZero() {
		t.Error("SampledAt must be filled when provider leaves it zero")
	}
}

// 资源行不存在时仍调用 provider（最小标识），由 provider 给出存活类结论
func TestCollectMetricsMissingResourceStillCallsProvider(t *testing.T) {
	env := newTestEnv(t)
	provider := &fakeMetricProvider{snap: &MetricSnapshot{Values: map[string]float64{"status": 0}}}
	registerMetricTestType(provider)

	snap, err := env.app.CollectMetrics(context.Background(), 6, "es_missing", []string{"status"})
	if err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	if provider.gotResource == nil || provider.gotResource.Code != "es_missing" || provider.gotResource.Type != 6 {
		t.Fatalf("provider resource = %+v, want synthetic {Type:6, Code:es_missing}", provider.gotResource)
	}
	if snap.Values["status"] != 0 {
		t.Errorf("Values[status] = %v, want 0 offline verdict", snap.Values["status"])
	}
}

func TestCollectMetricsProviderErrors(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// 未注册指标提供者：明确错误而非静默返回空快照
	if _, err := env.app.CollectMetrics(ctx, 7, "x", []string{"cpu_rate"}); !errors.Is(err, ErrMetricProviderNotRegistered) {
		t.Fatalf("err = %v, want ErrMetricProviderNotRegistered", err)
	}

	// provider 自身错误原样上抛（调用方按不可靠处理）
	provider := &fakeMetricProvider{err: errors.New("collect boom")}
	registerMetricTestType(provider)
	if _, err := env.app.CollectMetrics(ctx, 6, "es_1", []string{"cpu_rate"}); err == nil || err.Error() != "collect boom" {
		t.Fatalf("err = %v, want provider error", err)
	}
}
