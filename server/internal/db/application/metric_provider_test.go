package application

// 数据库实例指标提供者的回归测试。
//
// 核心要钉住的是「观测缺口不得被当成健康」：方言不支持会话内省、或实例根本连不上时，
// 依赖会话的指标必须标记不可判定（Unavailable / 返回错误），而不是回 0——
// 回 0 会让告警面板显示「活动会话 0、等锁 0」，运维据此认为实例无事发生。

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
)

func healthWith(sessions ...*dbi.SessionInfo) *dbi.DbHealth {
	// BaselineExists 置真：这个助手代表「一切都可观测」的健康样本，
	// 否则漂移指标会在「指标一致性」用例里被当成故障
	//
	// TLSCertDaysLeft 同理：证书指标在「没配证书」时按设计返回错误（不可判定），
	// 健康样本必须是「配了证书且还有效」，否则会把合法语义误判成回归
	certDays := 90
	// RecoveryPrepared 同理：PITR 指标在「方言不支持探测」时按设计返回错误，
	// 健康样本必须是「探测过且已就绪」
	pitrReady := true
	return &dbi.DbHealth{InstanceCode: "db_inst_1", Sessions: sessions, SessionsAvailable: true, BaselineExists: true, TLSCertDaysLeft: &certDays, RecoveryPrepared: &pitrReady}
}

// TestDbExtractTLSCertDaysLeft 证书剩余天数的三种取值语义：
// 有证书给天数、没证书返回错误（不是 0）、已过期给负数。
func TestDbExtractTLSCertDaysLeft(t *testing.T) {
	days := 12
	if v, err := extractDbTLSCertDaysLeft(&dbi.DbHealth{TLSCertDaysLeft: &days}, nil); err != nil || v != 12 {
		t.Fatalf("configured cert must yield its remaining days, got v=%v err=%v", v, err)
	}

	expired := -3
	if v, err := extractDbTLSCertDaysLeft(&dbi.DbHealth{TLSCertDaysLeft: &expired}, nil); err != nil || v != -3 {
		t.Fatalf("expired cert must yield a negative day count, got v=%v err=%v", v, err)
	}

	// 没配证书时返回错误而不是 0：0 会被规则读成「今天到期」
	if v, err := extractDbTLSCertDaysLeft(&dbi.DbHealth{}, nil); err == nil {
		t.Fatalf("instance without certificate must error instead of reporting %v days", v)
	}
	if _, err := extractDbTLSCertDaysLeft(nil, errors.New("instance not found")); err == nil {
		t.Fatal("sampling failure must surface as an error")
	}
}

func TestDbExtractPingFail(t *testing.T) {
	if v, err := extractDbPingFail(&dbi.DbHealth{PingErr: errors.New("connection refused")}, nil); err != nil || v != 1 {
		t.Fatalf("unreachable instance must be 1 (offline-like), got v=%v err=%v", v, err)
	}
	if v, err := extractDbPingFail(&dbi.DbHealth{}, nil); err != nil || v != 0 {
		t.Fatalf("reachable instance must be 0, got v=%v err=%v", v, err)
	}
	// 采样本身失败也按不可达给结论：存活类指标不能因为取不到数据而「无值」
	if v, err := extractDbPingFail(nil, errors.New("instance not found")); err != nil || v != 1 {
		t.Fatalf("sampling failure must still yield a reachability verdict, got v=%v err=%v", v, err)
	}
}

// 会话类指标在三种「看不到」的情况下都必须报错：能力缺失、实例不可达、采样失败
func TestDbSessionMetricsRefuseToReportZero(t *testing.T) {
	cases := []struct {
		name   string
		health *dbi.DbHealth
		hErr   error
	}{
		{"dialect without session introspection", &dbi.DbHealth{}, nil},
		{"unreachable instance", &dbi.DbHealth{PingErr: errors.New("no route to host")}, nil},
		{"sampling failed", nil, errors.New("instance not found")},
	}
	extracts := []struct {
		name string
		fn   func(*dbi.DbHealth, error) (float64, error)
	}{
		{"sessions_active", extractDbSessionsActive},
		{"session_max_elapsed", extractDbSessionMaxElapsed},
		{"lock_wait_count", extractDbLockWaitCount},
	}

	for _, c := range cases {
		for _, ex := range extracts {
			v, err := ex.fn(c.health, c.hErr)
			if err == nil {
				t.Errorf("%s must not report %v when %s: session metrics would look healthy while nothing is observable", ex.name, v, c.name)
			}
		}
	}
}

func TestDbSessionMetricsValues(t *testing.T) {
	health := healthWith(
		&dbi.SessionInfo{Id: "1", ElapsedMs: 1500},
		&dbi.SessionInfo{Id: "2", ElapsedMs: 42000, LockWait: true},
		&dbi.SessionInfo{Id: "3", LockWait: true},
	)

	if v, err := extractDbSessionsActive(health, nil); err != nil || v != 3 {
		t.Fatalf("sessions_active want 3, got %v err %v", v, err)
	}
	// 42000ms → 42s：秒数由指标给出，阈值（多少算慢）归规则表达
	if v, err := extractDbSessionMaxElapsed(health, nil); err != nil || v != 42 {
		t.Fatalf("session_max_elapsed want 42, got %v err %v", v, err)
	}
	if v, err := extractDbLockWaitCount(health, nil); err != nil || v != 2 {
		t.Fatalf("lock_wait_count want 2, got %v err %v", v, err)
	}

	// 可观测但确实没有会话：必须是 0 且不报错（与上面的「看不到」区分开）
	empty, err := extractDbSessionsActive(healthWith(), nil)
	if err != nil || empty != 0 {
		t.Fatalf("observable but idle instance must report 0 without error, got %v err %v", empty, err)
	}
}

// TestDbSchemaDriftMetric 漂移表数指标：没建基线必须是「无从判断」而不是 0。
func TestDbSchemaDriftMetric(t *testing.T) {
	if _, err := extractDbSchemaDrift(&dbi.DbHealth{InstanceCode: "db_inst_1"}, nil); err == nil {
		t.Fatal("no baseline must not report 0 drifted tables")
	}
	if _, err := extractDbSchemaDrift(nil, errors.New("instance gone")); err == nil {
		t.Fatal("unavailable health must error")
	}

	stable := &dbi.DbHealth{BaselineExists: true, DriftedTables: 0}
	if v, err := extractDbSchemaDrift(stable, nil); err != nil || v != 0 {
		t.Fatalf("baseline with nothing changed must report 0, got v=%v err=%v", v, err)
	}
	drifted := &dbi.DbHealth{BaselineExists: true, DriftedTables: 3}
	if v, err := extractDbSchemaDrift(drifted, nil); err != nil || v != 3 {
		t.Fatalf("want 3 drifted tables, got v=%v err=%v", v, err)
	}
}

// TestDbExtractPitrNotReady PITR 前提指标的三种取值语义：
// 未就绪给 1、就绪给 0、方言不支持探测返回错误（不是 0——0 会被读成「已就绪」并标绿）。
func TestDbExtractPitrNotReady(t *testing.T) {
	notReady, ready := false, true
	if v, err := extractDbPitrNotReady(&dbi.DbHealth{RecoveryPrepared: &notReady}, nil); err != nil || v != 1 {
		t.Fatalf("not ready must be 1, got v=%v err=%v", v, err)
	}
	if v, err := extractDbPitrNotReady(&dbi.DbHealth{RecoveryPrepared: &ready}, nil); err != nil || v != 0 {
		t.Fatalf("ready must be 0, got v=%v err=%v", v, err)
	}
	if _, err := extractDbPitrNotReady(&dbi.DbHealth{}, nil); err == nil {
		t.Fatal("unobservable recovery readiness must error, not report 0")
	}
	if _, err := extractDbPitrNotReady(nil, errors.New("instance gone")); err == nil {
		t.Fatal("health error must propagate")
	}
}

// 所有暴露的指标 key 在健康样本上都必须能取值，未知指标必须报错
func TestDbExtractMetricSupportsAllKeys(t *testing.T) {
	health := healthWith(&dbi.SessionInfo{Id: "1"})
	keys := []string{
		MetricDbPingFail, MetricDbSessionsActive, MetricDbSessionMaxElapsed, MetricDbLockWaitCount,
		MetricDbSchemaDrift, MetricDbTLSCertDaysLeft, MetricDbPitrNotReady,
	}
	for _, key := range keys {
		if _, err := extractDbMetric(health, nil, key); err != nil {
			t.Errorf("metric %s extract on a healthy sample must not fail: %v", key, err)
		}
	}
	if _, err := extractDbMetric(health, nil, "metric_never_registered"); err == nil {
		t.Error("unknown metric must error")
	}
}

// ==================== MetricProvider 批量采样 ====================

type fakeHealthInstanceApp struct {
	Instance
	health   *dbi.DbHealth
	err      error
	calls    int
	lastCode string
}

func (f *fakeHealthInstanceApp) Health(_ context.Context, code string) (*dbi.DbHealth, error) {
	f.calls++
	f.lastCode = code
	return f.health, f.err
}

// 一次 Health 采样服务全部指标（同一时间快照），健康样本全部有值
func TestDbMetricProviderCollectMetricsBatch(t *testing.T) {
	health := healthWith(&dbi.SessionInfo{Id: "1", ElapsedMs: 2500, LockWait: true})
	app := &fakeHealthInstanceApp{health: health}
	provider := dbMetricProvider{instanceApp: app}

	metrics := []string{
		MetricDbPingFail, MetricDbSessionsActive, MetricDbSessionMaxElapsed, MetricDbLockWaitCount,
		MetricDbSchemaDrift, MetricDbTLSCertDaysLeft, MetricDbPitrNotReady,
	}
	snap, err := provider.CollectMetrics(context.Background(), &resentity.Resource{Code: "db_1", Name: "orders"}, metrics)
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	if app.calls != 1 || app.lastCode != "db_1" {
		t.Fatalf("Health calls=%d lastCode=%q, want single batch sample for db_1", app.calls, app.lastCode)
	}
	want := map[string]float64{
		MetricDbPingFail:          0,
		MetricDbSessionsActive:    1,
		MetricDbSessionMaxElapsed: 2.5,
		MetricDbLockWaitCount:     1,
		MetricDbSchemaDrift:       0,
		MetricDbTLSCertDaysLeft:   90,
		MetricDbPitrNotReady:      0,
	}
	for k, v := range want {
		if got, ok := snap.Values[k]; !ok || got != v {
			t.Errorf("Values[%s] = %v (ok=%v), want %v", k, got, ok, v)
		}
	}
	if len(snap.Unavailable) != 0 {
		t.Errorf("healthy sample must have no unavailable metrics, got %v", snap.Unavailable)
	}
	if snap.SampledAt.IsZero() {
		t.Error("SampledAt must be set")
	}
}

// 观测缺口：方言不支持会话内省 / 无基线 / 无证书 / 不可达时，不可判定指标进入 Unavailable
func TestDbMetricProviderCollectMetricsUnavailable(t *testing.T) {
	app := &fakeHealthInstanceApp{health: &dbi.DbHealth{InstanceCode: "db_1", PingErr: errors.New("refused")}}
	provider := dbMetricProvider{instanceApp: app}

	snap, err := provider.CollectMetrics(context.Background(), &resentity.Resource{Code: "db_1"}, []string{
		MetricDbPingFail, MetricDbSessionsActive, MetricDbSchemaDrift, MetricDbTLSCertDaysLeft, MetricDbPitrNotReady, "unknown_metric",
	})
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	if got, ok := snap.Values[MetricDbPingFail]; !ok || got != 1 {
		t.Errorf("ping_fail on unreachable = %v (ok=%v), want 1", got, ok)
	}
	for _, key := range []string{MetricDbSessionsActive, MetricDbSchemaDrift, MetricDbTLSCertDaysLeft, MetricDbPitrNotReady, "unknown_metric"} {
		if _, ok := snap.Values[key]; ok {
			t.Errorf("metric %s must not report a value when unobservable", key)
		}
		if snap.Unavailable[key] == "" {
			t.Errorf("metric %s must be marked unavailable", key)
		}
	}
}

// Health 采样失败：ping_fail 仍给出可达性结论(1)，其余不可判定
func TestDbMetricProviderCollectMetricsHealthError(t *testing.T) {
	app := &fakeHealthInstanceApp{err: errors.New("instance gone")}
	provider := dbMetricProvider{instanceApp: app}

	snap, err := provider.CollectMetrics(context.Background(), &resentity.Resource{Code: "db_x"}, []string{
		MetricDbPingFail, MetricDbSessionsActive,
	})
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	if got := snap.Values[MetricDbPingFail]; got != 1 {
		t.Errorf("ping_fail on sampling failure = %v, want 1", got)
	}
	if snap.Unavailable[MetricDbSessionsActive] == "" {
		t.Error("sessions_active must be unavailable on sampling failure")
	}
}

func TestDbMetricProviderNilResource(t *testing.T) {
	app := &fakeHealthInstanceApp{health: healthWith()}
	provider := dbMetricProvider{instanceApp: app}

	snap, err := provider.CollectMetrics(context.Background(), nil, []string{MetricDbPingFail})
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	if snap.Unavailable[MetricDbPingFail] == "" {
		t.Error("nil resource must mark metrics unavailable")
	}
	if app.calls != 0 {
		t.Error("nil resource must not trigger Health sampling")
	}
	if provider.ResourceName(nil) != "" || provider.ResourceName(&resentity.Resource{Name: "orders"}) != "orders" {
		t.Error("ResourceName mismatch")
	}
	var _ resourceapp.MetricProvider = provider
}
