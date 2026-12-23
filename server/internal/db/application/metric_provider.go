package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mayfly-go/internal/db/dbm/dbi"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
)

// 数据库实例指标名（与告警模块指标定义同口径）
const (
	// MetricDbPingFail 实例不可达（1 不可达 / 0 可达）：存活类指标，取不到样本也能给出结论
	MetricDbPingFail = "db_ping_fail"
	// MetricDbSessionsActive 活动会话数
	MetricDbSessionsActive = "db_sessions_active"
	// MetricDbSessionMaxElapsed 最长会话已执行秒数（「跑太久的查询」用阈值表达，平台不内置慢查询门限）
	MetricDbSessionMaxElapsed = "db_session_max_elapsed"
	// MetricDbLockWaitCount 处于等锁状态的会话数
	MetricDbLockWaitCount = "db_lock_wait_count"
	// MetricDbSchemaDrift 与结构基线不一致的表数（不依赖会话内省能力，来自主自己的基线表）
	MetricDbSchemaDrift = "db_schema_drift_tables"
	// MetricDbTLSCertDaysLeft 已配置证书中最早到期的剩余天数（负数=已过期）。
	// 不依赖库可达：证书来自平台保存的配置，比「连上去看一眼」更稳，也覆盖了连不上的时段
	MetricDbTLSCertDaysLeft = "db_tls_cert_days_left"
	// MetricDbPitrNotReady 不具备时间点恢复前提（1 未就绪 / 0 就绪）。
	//
	// 单独成指标而不是塞进 ping：库完全健康但 binlog 没开，是「备份看着有、其实恢复不了」
	// 的典型形态，只有单独指标才配得出「未就绪即告警」
	MetricDbPitrNotReady = "db_pitr_not_ready"
)

// dbMetricProvider 数据库实例指标提供者。
//
// 数据源不新建采集底座：可达性用连接池现成的 Ping，会话事实来自 db 模块的 SessionInspector
// （见 dbi.DbHealth 注释），因此 DB 指标与真库能力严格一致——方言没实现的能力不谎报为 0。
type dbMetricProvider struct {
	// instanceApp 可注入（单测用）；为空时取 IoC 中的实例应用
	instanceApp Instance
}

func (p dbMetricProvider) resolveInstanceApp() Instance {
	if p.instanceApp != nil {
		return p.instanceApp
	}
	return GetDbInstanceApp()
}

func (p dbMetricProvider) ResourceName(r *resentity.Resource) string {
	if r == nil {
		return ""
	}
	return r.Name
}

// CollectMetrics 一次 Health 采样得到同一时间快照的多个指标：
// 不可观测/方言不支持的指标写入 Unavailable（而非 0），由告警模块判定不可靠并跳过状态迁移。
func (p dbMetricProvider) CollectMetrics(ctx context.Context, r *resentity.Resource, metrics []string) (*resourceapp.MetricSnapshot, error) {
	snap := &resourceapp.MetricSnapshot{
		Values:      map[string]float64{},
		Unavailable: map[string]string{},
		SampledAt:   time.Now(),
	}
	if r == nil {
		for _, metric := range metrics {
			snap.Unavailable[metric] = "resource is empty"
		}
		return snap, nil
	}
	var health *dbi.DbHealth
	var healthErr error
	app := p.resolveInstanceApp()
	if app == nil {
		healthErr = errors.New("db instance app is not initialized")
	} else {
		health, healthErr = app.Health(ctx, r.Code)
	}
	for _, metric := range metrics {
		value, err := extractDbMetric(health, healthErr, metric)
		if err != nil {
			snap.Unavailable[metric] = err.Error()
			continue
		}
		snap.Values[metric] = value
	}
	return snap, nil
}

// extractDbMetric 从一次健康采样中提取指定指标；未知指标返回错误（标记不可判定）
func extractDbMetric(health *dbi.DbHealth, healthErr error, metric string) (float64, error) {
	switch metric {
	case MetricDbPingFail:
		return extractDbPingFail(health, healthErr)
	case MetricDbSessionsActive:
		return extractDbSessionsActive(health, healthErr)
	case MetricDbSessionMaxElapsed:
		return extractDbSessionMaxElapsed(health, healthErr)
	case MetricDbLockWaitCount:
		return extractDbLockWaitCount(health, healthErr)
	case MetricDbSchemaDrift:
		return extractDbSchemaDrift(health, healthErr)
	case MetricDbTLSCertDaysLeft:
		return extractDbTLSCertDaysLeft(health, healthErr)
	case MetricDbPitrNotReady:
		return extractDbPitrNotReady(health, healthErr)
	default:
		return 0, fmt.Errorf("unknown metric: %s", metric)
	}
}

// extractDbPitrNotReady PITR 前提是否缺失。
//
// 方言不支持探测时**返回错误而不是 0**：0 会被规则读成「已就绪」并标绿，
// 而事实是这台库根本没被观测过（与会话类指标同一取向）。
func extractDbPitrNotReady(health *dbi.DbHealth, healthErr error) (float64, error) {
	if healthErr != nil {
		return 0, healthErr
	}
	if health == nil || health.RecoveryPrepared == nil {
		return 0, errors.New("recovery readiness is not observable on this instance")
	}
	if *health.RecoveryPrepared {
		return 0, nil
	}
	return 1, nil
}

// extractDbSchemaDrift 漂移表数。
//
// 没建过基线时**返回错误而不是 0**：0 会被规则当成「结构很稳定」并在界面上标绿，
// 而事实是根本没得比（与会话类指标区分能力缺失同一取向）
func extractDbSchemaDrift(health *dbi.DbHealth, healthErr error) (float64, error) {
	if healthErr != nil {
		return 0, fmt.Errorf("db health unavailable: %w", healthErr)
	}
	if health == nil || !health.BaselineExists {
		return 0, fmt.Errorf("no table structure baseline has been taken for this db instance")
	}
	return float64(health.DriftedTables), nil
}

// extractDbTLSCertDaysLeft 证书剩余天数。
//
// 没配证书（或材料里解析不出证书）时**返回错误而不是 0**：0 会被规则读成「今天到期」，
// 而事实是根本没有要过期的证书。已过期返回负数，规则用同一指标即可同时表达
// 「即将过期」与「已经过期」。
func extractDbTLSCertDaysLeft(health *dbi.DbHealth, healthErr error) (float64, error) {
	if healthErr != nil {
		return 0, fmt.Errorf("db health unavailable: %w", healthErr)
	}
	if health == nil || health.TLSCertDaysLeft == nil {
		return 0, fmt.Errorf("no tls certificate is configured for this db instance")
	}
	return float64(*health.TLSCertDaysLeft), nil
}

// extractDbPingFail 可达性指标：取不到样本(healthErr)与 Ping 失败同样是「不可达」，返回 1 而非错误；
// 可达返回 0。与机器 status 指标同一取向：存活类指标在数据源失败时仍要有结论
func extractDbPingFail(health *dbi.DbHealth, healthErr error) (float64, error) {
	if healthErr != nil || health == nil || health.PingErr != nil {
		return 1, nil
	}
	return 0, nil
}

// requireSessions 会话类指标的共同前置：库不可达或方言不支持会话内省时**返回错误**而非 0。
//
// 返回 0 会让「观测不到」在界面上看起来像「一切正常」，并让规则可能被误判恢复
func requireSessions(health *dbi.DbHealth, healthErr error) error {
	if healthErr != nil {
		return fmt.Errorf("db health unavailable: %w", healthErr)
	}
	if health == nil {
		return fmt.Errorf("db health is empty")
	}
	if health.PingErr != nil {
		return fmt.Errorf("db instance unreachable: %w", health.PingErr)
	}
	if !health.SessionsAvailable {
		return fmt.Errorf("db instance does not support session introspection")
	}
	return nil
}

func extractDbSessionsActive(health *dbi.DbHealth, healthErr error) (float64, error) {
	if err := requireSessions(health, healthErr); err != nil {
		return 0, err
	}
	return float64(len(health.Sessions)), nil
}

// extractDbSessionMaxElapsed 最长会话已执行秒数。
//
// 不叫「慢查询数」是因为门限该由规则表达（不同环境差异大），平台只给事实：
// 阈值 30 秒与 300 秒的规则可以共用同一个指标
func extractDbSessionMaxElapsed(health *dbi.DbHealth, healthErr error) (float64, error) {
	if err := requireSessions(health, healthErr); err != nil {
		return 0, err
	}
	var maxMs int64
	for _, s := range health.Sessions {
		if s.ElapsedMs > maxMs {
			maxMs = s.ElapsedMs
		}
	}
	return float64(maxMs) / 1000, nil
}

// extractDbLockWaitCount 等锁会话数（判据由各方言在 ListSessions 内给出，见 dbi.SessionInfo）
func extractDbLockWaitCount(health *dbi.DbHealth, healthErr error) (float64, error) {
	if err := requireSessions(health, healthErr); err != nil {
		return 0, err
	}
	var count int
	for _, s := range health.Sessions {
		if s.LockWait {
			count++
		}
	}
	return float64(count), nil
}
