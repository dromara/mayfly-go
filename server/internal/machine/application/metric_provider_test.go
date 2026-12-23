package application

import (
	"errors"
	"fmt"
	"testing"

	"mayfly-go/internal/machine/mcm"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	global_cache "mayfly-go/pkg/cache"
)

// ==================== 指标提取函数（直接构造 mcm.Stats，编译期锁定字段名） ====================

func TestExtractCpuRate(t *testing.T) {
	stats := &mcm.Stats{CPU: mcm.CPUInfo{Idle: 20}}
	rate, err := extractCpuRate(stats, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// CPU usage = 100 - idle = 100 - 20 = 80
	if rate != 80.0 {
		t.Errorf("expected cpu rate 80.0, got %v", rate)
	}
}

func TestExtractCpuRate_ZeroIdle(t *testing.T) {
	stats := &mcm.Stats{CPU: mcm.CPUInfo{Idle: 0}}
	rate, err := extractCpuRate(stats, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rate != 100.0 {
		t.Errorf("expected cpu rate 100.0, got %v", rate)
	}
}

func TestExtractMemRate(t *testing.T) {
	// Total=1000, Available=300 → usage = (1000-300)/1000 * 100 = 70%
	stats := &mcm.Stats{MemInfo: mcm.MemInfo{Total: 1000, Available: 300}}
	rate, err := extractMemRate(stats, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rate != 70.0 {
		t.Errorf("expected mem rate 70.0, got %v", rate)
	}
}

// TestExtractMemRate_ZeroTotal 总内存为 0 说明采集数据不可信，
// 必须返回错误让上层把本次判定标记为不可靠，而不是伪造成 0% 触发"已恢复"
func TestExtractMemRate_ZeroTotal(t *testing.T) {
	stats := &mcm.Stats{MemInfo: mcm.MemInfo{Total: 0, Available: 0}}
	if _, err := extractMemRate(stats, nil); err == nil {
		t.Error("expected error when memory total is 0")
	}
}

func TestExtractDiskUsage_RootMount(t *testing.T) {
	// Used=600, Free=400 → usage = 600/(600+400) * 100 = 60%
	stats := &mcm.Stats{FSInfos: []mcm.FSInfo{
		{MountPoint: "/", Used: 600, Free: 400},
	}}
	rate, err := extractDiskUsage(stats, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rate != 60.0 {
		t.Errorf("expected disk usage 60.0, got %v", rate)
	}
}

// TestExtractDiskUsage_NoRootMount 无根分区时取所有挂载点中最高使用率：
// 告警场景关注的是"最满的盘"，恒取根分区会让容器化/独立数据盘机器永不告警
func TestExtractDiskUsage_NoRootMount(t *testing.T) {
	stats := &mcm.Stats{FSInfos: []mcm.FSInfo{
		{MountPoint: "/data", Used: 600, Free: 400},
		{MountPoint: "/backup", Used: 800, Free: 200},
	}}
	rate, err := extractDiskUsage(stats, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rate != 80.0 {
		t.Errorf("expected max disk usage 80.0, got %v", rate)
	}
}

// TestExtractDiskUsage_PrefersRootMount 存在根分区时以根分区为准
func TestExtractDiskUsage_PrefersRootMount(t *testing.T) {
	stats := &mcm.Stats{FSInfos: []mcm.FSInfo{
		{MountPoint: "/data", Used: 900, Free: 100},
		{MountPoint: "/", Used: 600, Free: 400},
	}}
	rate, err := extractDiskUsage(stats, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rate != 60.0 {
		t.Errorf("expected root mount usage 60.0, got %v", rate)
	}
}

// TestExtractDiskUsage_EmptyFSInfos 无任何文件系统信息时返回错误（数据不可信）
func TestExtractDiskUsage_EmptyFSInfos(t *testing.T) {
	stats := &mcm.Stats{FSInfos: []mcm.FSInfo{}}
	if _, err := extractDiskUsage(stats, nil); err == nil {
		t.Error("expected error when filesystem info is empty")
	}
}

// TestExtractDiskUsage_AllZeroTotal 全部分区容量为 0 时返回错误，避免除零得到 NaN
func TestExtractDiskUsage_AllZeroTotal(t *testing.T) {
	stats := &mcm.Stats{FSInfos: []mcm.FSInfo{{MountPoint: "/", Used: 0, Free: 0}}}
	if _, err := extractDiskUsage(stats, nil); err == nil {
		t.Error("expected error when all partitions have zero size")
	}
}

func TestExtractMachineMetric_UnknownMetric(t *testing.T) {
	if _, err := extractMachineMetric(&mcm.Stats{}, nil, "unknown_metric"); err == nil {
		t.Error("expected error for unknown metric")
	}
}

func TestExtractMachineMetric_Status(t *testing.T) {
	val, err := extractMachineMetric(&mcm.Stats{}, nil, MetricStatus)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 1 {
		t.Errorf("expected status=1 (online), got %v", val)
	}
}

// TestExtractMachineMetric_StatusOffline 取不到运行状态时必须判定为离线(0)，
// 否则宕机检测形同虚设（status 指标不得恒为 1）
func TestExtractMachineMetric_StatusOffline(t *testing.T) {
	val, err := extractMachineMetric(nil, errors.New("machine offline"), MetricStatus)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 0 {
		t.Errorf("expected status=0 (offline), got %v", val)
	}
}

// TestExtractMachineMetric_StatsErrorBlocksNonStatusMetric 采集失败时非 status 指标必须返回错误，
// 让上层把本次判定标记为不可靠，避免误触发与误恢复
func TestExtractMachineMetric_StatsErrorBlocksNonStatusMetric(t *testing.T) {
	for _, metric := range []string{MetricCpuRate, MetricMemRate, MetricDiskUsage} {
		if _, err := extractMachineMetric(nil, errors.New("collect error"), metric); err == nil {
			t.Errorf("metric %s: expected error when stats unavailable", metric)
		}
	}
}

// ==================== MetricProvider 批量采样 ====================

// 缓存命中：一次采样返回同一快照的全部指标值
func TestMachineMetricProviderCollectMetricsFromCache(t *testing.T) {
	code := "ut_machine_metrics_hit"
	stats := &mcm.Stats{
		CPU:     mcm.CPUInfo{Idle: 25},
		MemInfo: mcm.MemInfo{Total: 1000, Available: 400},
		FSInfos: []mcm.FSInfo{{MountPoint: "/", Used: 70, Free: 30}},
	}
	if err := saveMachineStats(code, stats); err != nil {
		t.Fatalf("save stats failed: %v", err)
	}
	t.Cleanup(func() { global_cache.Del(fmt.Sprintf(machineStatCacheKey, code)) })

	provider := machineMetricProvider{}
	snap, err := provider.CollectMetrics(t.Context(), &resentity.Resource{Code: code, Name: "m1"}, []string{
		MetricCpuRate, MetricMemRate, MetricDiskUsage, MetricStatus, "unknown_metric",
	})
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	want := map[string]float64{
		MetricCpuRate:   75,
		MetricMemRate:   60,
		MetricDiskUsage: 70,
		MetricStatus:    1,
	}
	for k, v := range want {
		if got, ok := snap.Values[k]; !ok || got != v {
			t.Errorf("Values[%s] = %v (ok=%v), want %v", k, got, ok, v)
		}
	}
	if snap.Unavailable["unknown_metric"] == "" {
		t.Error("unknown metric must be marked unavailable")
	}
	if snap.SampledAt.IsZero() {
		t.Error("SampledAt must be set")
	}
}

// 缓存缺失：存活类 status 给离线结论，其余指标不可判定（不得伪造为 0）
func TestMachineMetricProviderCollectMetricsCacheMiss(t *testing.T) {
	provider := machineMetricProvider{}
	snap, err := provider.CollectMetrics(t.Context(), &resentity.Resource{Code: "ut_machine_metrics_miss"}, []string{
		MetricCpuRate, MetricStatus,
	})
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	if got, ok := snap.Values[MetricStatus]; !ok || got != 0 {
		t.Errorf("status on cache miss = %v (ok=%v), want 0 offline", got, ok)
	}
	if _, ok := snap.Values[MetricCpuRate]; ok {
		t.Error("cpu_rate must not report a value on cache miss")
	}
	if snap.Unavailable[MetricCpuRate] == "" {
		t.Error("cpu_rate must be marked unavailable on cache miss")
	}
	if snap.Unavailable[MetricStatus] != "" {
		t.Error("status is a liveness metric and must not be marked unavailable")
	}
}

func TestMachineMetricProviderNilResource(t *testing.T) {
	provider := machineMetricProvider{}
	snap, err := provider.CollectMetrics(t.Context(), nil, []string{MetricStatus})
	if err != nil {
		t.Fatalf("CollectMetrics failed: %v", err)
	}
	if snap.Unavailable[MetricStatus] == "" {
		t.Error("nil resource must mark all metrics unavailable")
	}
	if provider.ResourceName(nil) != "" {
		t.Error("nil resource name must be empty")
	}
	if provider.ResourceName(&resentity.Resource{Name: "aliyun"}) != "aliyun" {
		t.Error("resource name mismatch")
	}
	var _ resourceapp.MetricProvider = provider
}
