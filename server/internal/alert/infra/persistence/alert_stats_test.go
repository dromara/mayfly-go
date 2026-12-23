package persistence

import (
	"context"
	"math"
	"testing"
	"time"

	"mayfly-go/internal/alert/domain/entity"
)

// TestAlertStatsQueriesOnSqlite 验证告警概览的方言聚合 SQL 在 SQLite 上的真实执行结果：
// 空表不因 SUM/AVG 返回 NULL 报错，有时间分桶与时间差的结果与本地时区口径一致。
// 三方言共享同一套 dialectExprs，这里用 SQLite 覆盖端到端执行路径。
func TestAlertStatsQueriesOnSqlite(t *testing.T) {
	db := setupAlertEventDb(t)
	if err := db.AutoMigrate(&entity.AlertNotifyLog{}); err != nil {
		t.Fatalf("automigrate notify log failed: %v", err)
	}
	eventRepo := &alertEventRepoImpl{}
	logRepo := &alertNotifyLogRepoImpl{}
	ctx := context.Background()
	now := time.Now()

	// 空表路径：聚合列为 NULL 时不得让概览接口报错
	if avg, err := eventRepo.GetAvgRecoveryTime(ctx); err != nil || avg != 0 {
		t.Fatalf("empty GetAvgRecoveryTime = (%d, %v), want (0, nil)", avg, err)
	}
	if top, err := eventRepo.GetTopByDuration(ctx, 5); err != nil || len(top) != 0 {
		t.Fatalf("empty GetTopByDuration = (%d rows, %v), want (0, nil)", len(top), err)
	}
	emptyTrend, err := logRepo.GetHourlyTrend(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("empty GetHourlyTrend failed: %v", err)
	}
	if len(emptyTrend) != 24 {
		t.Fatalf("empty GetHourlyTrend points = %d, want 24", len(emptyTrend))
	}
	if avg, maxDelay, err := logRepo.GetSendDelay(ctx); err != nil || avg != 0 || maxDelay != 0 {
		t.Fatalf("empty GetSendDelay = (%d, %d, %v), want (0, 0, nil)", avg, maxDelay, err)
	}
	if sent, success, failed, err := logRepo.GetTodayStats(ctx); err != nil || sent != 0 || success != 0 || failed != 0 {
		t.Fatalf("empty GetTodayStats = (%d, %d, %d, %v), want all zero", sent, success, failed, err)
	}
	if rate, err := logRepo.GetSuccessRateSince(ctx, now.Add(-24*time.Hour)); err != nil || rate != 0 {
		t.Fatalf("empty GetSuccessRateSince = (%v, %v), want (0, nil)", rate, err)
	}

	// 一条 90 秒恢复的事件 + 一条未恢复（持续约 90 分钟）的事件
	recoverFirst := now.Add(-2 * time.Hour)
	recoverTime := recoverFirst.Add(90 * time.Second)
	recovered := &entity.AlertEvent{
		RuleId: 1, ResourceCode: "res-1", ResourceType: 1, Priority: 1, RuleName: "rule",
		Status:           entity.AlertEventStatusRecovered,
		FirstTriggerTime: recoverFirst,
		LastTriggerTime:  recoverFirst,
		RecoverTime:      &recoverTime,
	}
	recovered.FillBaseInfo(nil)
	if err := db.Create(recovered).Error; err != nil {
		t.Fatalf("create recovered event failed: %v", err)
	}

	firingFirst := now.Add(-90 * time.Minute)
	firing := &entity.AlertEvent{
		RuleId: 2, ResourceCode: "res-2", ResourceType: 1, Priority: 1, RuleName: "rule",
		Status:           entity.AlertEventStatusFiring,
		FirstTriggerTime: firingFirst,
		LastTriggerTime:  firingFirst,
	}
	firing.FillBaseInfo(nil)
	if err := db.Create(firing).Error; err != nil {
		t.Fatalf("create firing event failed: %v", err)
	}

	if err := db.Create(&entity.AlertNotifyLog{
		EventId: firing.Id, ChannelId: 1, ChannelName: "ch", Status: 1, SendTime: now,
	}).Error; err != nil {
		t.Fatalf("create success notify log failed: %v", err)
	}
	if err := db.Create(&entity.AlertNotifyLog{
		EventId: firing.Id, ChannelId: 1, ChannelName: "ch", Status: 2, ErrorMsg: "boom", SendTime: now,
	}).Error; err != nil {
		t.Fatalf("create failed notify log failed: %v", err)
	}

	avgRecovery, err := eventRepo.GetAvgRecoveryTime(ctx)
	if err != nil {
		t.Fatalf("GetAvgRecoveryTime failed: %v", err)
	}
	if math.Abs(float64(avgRecovery)-90) > 1 {
		t.Errorf("GetAvgRecoveryTime = %d, want ~90", avgRecovery)
	}

	topDuration, err := eventRepo.GetTopByDuration(ctx, 5)
	if err != nil {
		t.Fatalf("GetTopByDuration failed: %v", err)
	}
	if len(topDuration) != 2 || topDuration[0].Id != firing.Id {
		t.Errorf("GetTopByDuration 首条应为持续更久的未恢复事件 %d，实际 %+v", firing.Id, topDuration)
	}

	avgDelay, maxDelay, err := logRepo.GetSendDelay(ctx)
	if err != nil {
		t.Fatalf("GetSendDelay failed: %v", err)
	}
	if math.Abs(float64(avgDelay)-5400) > 2 || math.Abs(float64(maxDelay)-5400) > 2 {
		t.Errorf("GetSendDelay = (%d, %d), want ~5400s", avgDelay, maxDelay)
	}

	trend, err := logRepo.GetHourlyTrend(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("GetHourlyTrend failed: %v", err)
	}
	wantHour := now.Truncate(time.Hour).Format("15:04")
	var matched bool
	for _, point := range trend {
		if point.Sent == 0 {
			continue
		}
		if point.Hour != wantHour {
			t.Errorf("hour bucket = %q, want local hour %q", point.Hour, wantHour)
		}
		if point.Sent != 2 || point.Success != 1 || point.Failed != 1 {
			t.Errorf("hour bucket stats = (%d,%d,%d), want (2,1,1)", point.Sent, point.Success, point.Failed)
		}
		matched = true
	}
	if !matched {
		t.Errorf("GetHourlyTrend 未命中当前小时 %q 的发送记录", wantHour)
	}

	sent, success, failed, err := logRepo.GetTodayStats(ctx)
	if err != nil {
		t.Fatalf("GetTodayStats failed: %v", err)
	}
	if sent != 2 || success != 1 || failed != 1 {
		t.Errorf("GetTodayStats = (%d,%d,%d), want (2,1,1)", sent, success, failed)
	}

	rate, err := logRepo.GetSuccessRateSince(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("GetSuccessRateSince failed: %v", err)
	}
	if rate != 50 {
		t.Errorf("GetSuccessRateSince = %v, want 50", rate)
	}

	channelStats, err := logRepo.GetByChannelStats(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("GetByChannelStats failed: %v", err)
	}
	ch := channelStats["ch"]
	if ch == nil || ch.Sent != 2 || ch.Success != 1 || ch.Failed != 1 || ch.Rate != 50 {
		t.Errorf("GetByChannelStats[ch] = %+v, want sent=2 success=1 failed=1 rate=50", ch)
	}

	reasons, err := logRepo.GetFailReasons(ctx, 5)
	if err != nil {
		t.Fatalf("GetFailReasons failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0].Reason != "boom" || reasons[0].Count != 1 {
		t.Errorf("GetFailReasons = %+v, want boom x1", reasons)
	}
}
