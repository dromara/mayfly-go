package application

import (
	"context"
	"encoding/json"
	"fmt"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	msgapp "mayfly-go/internal/msg/application"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	machineProbeDefaultInterval = 60
	machineProbeDefaultTimeout  = 5
	machineProbeMaxTimeout      = 30
	machineProbeRetention       = 7 * 24 * time.Hour
)

// MachineProbe 机器探测配置、执行与历史查询。
type MachineProbe interface {
	base.App[*entity.MachineProbe]
	GetPageList(ctx context.Context, condition *entity.MachineProbe, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbe], error)
	GetCheckPageList(ctx context.Context, condition *entity.MachineProbeCheck, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbeCheck], error)
	SaveProbe(ctx context.Context, probe *entity.MachineProbe) error
	DeleteProbe(ctx context.Context, probeId uint64) error
	RunNow(ctx context.Context, probeId uint64) (*entity.MachineProbeCheck, error)
	DeleteChecks(ctx context.Context, probeId uint64) error
	RunDue(ctx context.Context)
	CleanupChecks(ctx context.Context)
	SendPendingNotifications(ctx context.Context)
}

type machineProbeAppImpl struct {
	base.AppImpl[*entity.MachineProbe, repository.MachineProbe]

	probeCheckRepo repository.MachineProbeCheck `inject:"T"`
	machineApp     Machine                      `inject:"T"`
	msgTmplApp     msgapp.MsgTmpl               `inject:"T"`
	opsGuard       MachineOpsGuard              `inject:"T"`
}

var _ MachineProbe = (*machineProbeAppImpl)(nil)

func (m *machineProbeAppImpl) GetPageList(ctx context.Context, condition *entity.MachineProbe, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbe], error) {
	return m.GetRepo().GetPageList(ctx, condition, pageParam, orderBy...)
}

func (m *machineProbeAppImpl) GetCheckPageList(ctx context.Context, condition *entity.MachineProbeCheck, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineProbeCheck], error) {
	return m.probeCheckRepo.GetPageList(ctx, condition, pageParam, orderBy...)
}

func (m *machineProbeAppImpl) SaveProbe(ctx context.Context, probe *entity.MachineProbe) error {
	lifecycleRunID, ok := m.opsGuard.Acquire(machineLifecycleKey(probe.MachineCode))
	if !ok {
		return errorx.NewBiz("machine is being deleted")
	}
	defer m.opsGuard.Release(machineLifecycleKey(probe.MachineCode), lifecycleRunID)
	if err := m.validateProbe(ctx, probe); err != nil {
		return err
	}
	if probe.NotifyTmplCode != "" && m.msgTmplApp != nil {
		if err := m.msgTmplApp.CheckSendable(ctx, probe.NotifyTmplCode); err != nil {
			return err
		}
	}

	now := time.Now()
	if probe.Id == 0 {
		probe.Status = entity.MachineProbeStatusUnknown
		if probe.Enabled == entity.MachineProbeEnabled {
			probe.NextCheckTime = &now
		}
		return m.Insert(ctx, probe)
	}

	key := machineProbeRunKey(probe.Id)
	runId, ok := m.opsGuard.Acquire(key)
	if !ok {
		return errorx.NewBiz("probe is already running")
	}
	defer m.opsGuard.Release(key, runId)

	old, err := m.GetById(ctx, probe.Id)
	if err != nil {
		return errorx.NewBiz("probe not found")
	}
	if old.MachineCode != probe.MachineCode {
		return errorx.NewBiz("probe machine cannot be changed")
	}
	old.Name = probe.Name
	old.Type = probe.Type
	old.Target = probe.Target
	old.Port = probe.Port
	old.IntervalSeconds = probe.IntervalSeconds
	old.TimeoutSeconds = probe.TimeoutSeconds
	old.Enabled = probe.Enabled
	old.NotifyTmplCode = probe.NotifyTmplCode
	if old.Enabled == entity.MachineProbeEnabled {
		old.NextCheckTime = &now
	} else {
		old.NextCheckTime = nil
	}
	return m.UpdateById(ctx, old)
}

func (m *machineProbeAppImpl) DeleteProbe(ctx context.Context, probeId uint64) error {
	key := machineProbeRunKey(probeId)
	runId, ok := m.opsGuard.Acquire(key)
	if !ok {
		return errorx.NewBiz("probe is already running")
	}
	defer m.opsGuard.Release(key, runId)
	return m.Tx(ctx, func(txCtx context.Context) error {
		if err := m.DeleteById(txCtx, probeId); err != nil {
			return err
		}
		return m.DeleteChecks(txCtx, probeId)
	})
}

func (m *machineProbeAppImpl) RunNow(ctx context.Context, probeId uint64) (*entity.MachineProbeCheck, error) {
	return m.executeProbe(ctx, probeId, false)
}

func (m *machineProbeAppImpl) RunDue(ctx context.Context) {
	probes, err := m.GetRepo().ListDue(ctx, time.Now())
	if err != nil {
		logx.ErrorfContext(ctx, "list due machine probes failed: %s", err.Error())
		return
	}
	ids := make([]uint64, 0, len(probes))
	for _, probe := range probes {
		ids = append(ids, probe.Id)
	}
	runBatchConcurrently(ctx, ids, machineProbeBatchTimeout(probes), func(runCtx context.Context, probeId uint64) *entity.MachineProbeCheck {
		_, execErr := m.executeProbe(runCtx, probeId, true)
		if execErr != nil {
			logx.ErrorfContext(runCtx, "machine probe [%d] failed: %s", probeId, execErr.Error())
		}
		return nil
	}, func(_ uint64, err error) *entity.MachineProbeCheck {
		logx.ErrorfContext(ctx, "machine probe panicked: %s", err.Error())
		return nil
	})
}

func machineProbeBatchTimeout(probes []*entity.MachineProbe) time.Duration {
	maxTimeout := machineProbeDefaultTimeout
	for _, probe := range probes {
		if probe.TimeoutSeconds > maxTimeout {
			maxTimeout = probe.TimeoutSeconds
		}
	}
	waves := (len(probes) + batchConcurrency - 1) / batchConcurrency
	if waves < 1 {
		waves = 1
	}
	// 覆盖合法单次超时和排队批次，并留出少量状态落库余量。
	return time.Duration(waves)*time.Duration(maxTimeout)*time.Second + 5*time.Second
}

func (m *machineProbeAppImpl) DeleteChecks(ctx context.Context, probeId uint64) error {
	return m.probeCheckRepo.DeleteByCond(ctx, &entity.MachineProbeCheck{ProbeId: probeId})
}

func (m *machineProbeAppImpl) CleanupChecks(ctx context.Context) {
	if err := m.probeCheckRepo.DeleteBefore(ctx, time.Now().Add(-machineProbeRetention)); err != nil {
		logx.ErrorfContext(ctx, "cleanup machine probe checks failed: %s", err.Error())
	}
}

func (m *machineProbeAppImpl) executeProbe(ctx context.Context, probeId uint64, requireEnabled bool) (*entity.MachineProbeCheck, error) {
	key := machineProbeRunKey(probeId)
	runId, ok := m.opsGuard.Acquire(key)
	if !ok {
		return nil, errorx.NewBiz("probe is already running")
	}
	defer m.opsGuard.Release(key, runId)

	probe, err := m.GetById(ctx, probeId)
	if err != nil {
		return nil, errorx.NewBiz("probe not found")
	}
	if requireEnabled && probe.Enabled != entity.MachineProbeEnabled {
		return nil, nil
	}
	machine, err := m.machineApp.GetLiveByCode(ctx, probe.MachineCode)
	if err != nil {
		return nil, err
	}
	targetIP, err := validateMachineProbeTarget(ctx, probe, machine.Host)
	if err != nil {
		return nil, err
	}
	executor, err := getMachineProbeExecutor(probe.Type)
	if err != nil {
		return nil, err
	}

	timeout := time.Duration(probe.TimeoutSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	execErr := executor.Execute(runCtx, probe, targetIP)
	latency := time.Since(started).Milliseconds()
	now := time.Now()
	check := &entity.MachineProbeCheck{
		ProbeId:   probe.Id,
		Success:   execErr == nil,
		LatencyMs: latency,
		CheckTime: now,
	}
	if execErr != nil {
		check.Error = truncateProbeError(execErr.Error())
	}

	status := entity.MachineProbeStatusDown
	if check.Success {
		status = entity.MachineProbeStatusUp
	}

	// 删除与执行共用同一带命名空间的守卫，配置存在后不会在写入历史前被并发删除。
	m.prepareProbeNotification(probe, machine.Name, status, check)
	if err := m.probeCheckRepo.Insert(ctx, check); err != nil {
		return check, err
	}

	next := now.Add(time.Duration(probe.IntervalSeconds) * time.Second)
	updates := map[string]any{
		"status":          status,
		"last_latency_ms": check.LatencyMs,
		"last_error":      check.Error,
		"last_check_time": now,
		"next_check_time": next,
	}
	if err := m.UpdateByCond(ctx, updates, &entity.MachineProbe{Id: probe.Id}); err != nil {
		return check, err
	}
	return check, nil
}

func machineProbeRunKey(probeId uint64) string {
	return fmt.Sprintf("machine-probe:%d", probeId)
}

func (m *machineProbeAppImpl) validateProbe(ctx context.Context, probe *entity.MachineProbe) error {
	if strings.TrimSpace(probe.Name) == "" {
		return errorx.NewBiz("probe name cannot be empty")
	}
	if _, err := getMachineProbeExecutor(probe.Type); err != nil {
		return err
	}
	if probe.IntervalSeconds <= 0 {
		probe.IntervalSeconds = machineProbeDefaultInterval
	}
	if probe.IntervalSeconds < 10 || probe.IntervalSeconds > 86400 {
		return errorx.NewBiz("probe interval must be between 10 and 86400 seconds")
	}
	if probe.TimeoutSeconds <= 0 {
		probe.TimeoutSeconds = machineProbeDefaultTimeout
	}
	if probe.TimeoutSeconds > machineProbeMaxTimeout {
		return errorx.NewBiz("probe timeout cannot exceed 30 seconds")
	}
	if probe.Enabled == 0 {
		probe.Enabled = entity.MachineProbeEnabled
	}
	if probe.Enabled != entity.MachineProbeEnabled && probe.Enabled != entity.MachineProbeDisabled {
		return errorx.NewBiz("invalid probe enabled status")
	}
	machine, err := m.machineApp.GetLiveByCode(ctx, probe.MachineCode)
	if err != nil {
		return err
	}
	_, err = validateMachineProbeTarget(ctx, probe, machine.Host)
	return err
}

func validateMachineProbeTarget(ctx context.Context, probe *entity.MachineProbe, machineIP string) (string, error) {
	host := strings.TrimSpace(probe.Target)
	if probe.Type == entity.MachineProbeTypeHTTP {
		parsed, err := url.Parse(host)
		if err != nil {
			return "", errorx.NewBiz("invalid HTTP probe target")
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return "", errorx.NewBiz("HTTP probe target must use http or https")
		}
		if parsed.User != nil {
			return "", errorx.NewBiz("HTTP probe target must not contain credentials")
		}
		host = parsed.Hostname()
	} else {
		if strings.ContainsAny(host, "/?#@") {
			return "", errorx.NewBiz("invalid probe target")
		}
		if probe.Port <= 0 || probe.Port > 65535 {
			return "", errorx.NewBiz("probe port must be between 1 and 65535")
		}
	}
	if host == "" {
		return "", errorx.NewBiz("probe target cannot be empty")
	}

	machineAddress := net.ParseIP(strings.TrimSpace(machineIP))
	if machineAddress == nil {
		addresses, err := net.DefaultResolver.LookupIPAddr(ctx, strings.TrimSpace(machineIP))
		if err != nil || len(addresses) == 0 {
			return "", errorx.NewBiz("failed to resolve the associated machine address")
		}
		machineAddress = addresses[0].IP
	}
	if net.ParseIP(host) != nil {
		if net.ParseIP(host).Equal(machineAddress) {
			return machineAddress.String(), nil
		}
		return "", errorx.NewBiz("probe target must be the associated machine address")
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return "", errorx.NewBizf("failed to resolve probe target: %s", err.Error())
	}
	for _, address := range addresses {
		if address.IP.Equal(machineAddress) {
			return address.IP.String(), nil
		}
	}
	return "", errorx.NewBiz("probe target must resolve to the associated machine")
}

func (m *machineProbeAppImpl) prepareProbeNotification(probe *entity.MachineProbe, machineName string, status int8, check *entity.MachineProbeCheck) {
	if probe.NotifyTmplCode == "" {
		return
	}
	previous := probe.Status
	// 故障通知只在「健康/未知 → 故障」的边沿发一次：持续故障每周期重复通知会形成风暴，
	// 而健康转故障才是必须告警的场景
	transitioned := (previous == entity.MachineProbeStatusUp || previous == entity.MachineProbeStatusUnknown) && status == entity.MachineProbeStatusDown
	recovered := previous == entity.MachineProbeStatusDown && status == entity.MachineProbeStatusUp
	if !transitioned && !recovered {
		return
	}
	params := map[string]any{
		"probeName":   probe.Name,
		"machineName": machineName,
		"target":      probe.Target,
		"error":       check.Error,
		"checkTime":   check.CheckTime.Format("2006-01-02 15:04:05"),
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		logx.Errorf("marshal machine probe notification failed: %s", err.Error())
		return
	}
	check.NotifyStatus = entity.MachineProbeNotifyPending
	check.NotifyTmplCode = probe.NotifyTmplCode
	check.NotifyParams = string(encoded)
}

func (m *machineProbeAppImpl) SendPendingNotifications(ctx context.Context) {
	if m.msgTmplApp == nil {
		return
	}
	checks, err := m.probeCheckRepo.ListPendingNotifications(ctx, 100)
	if err != nil {
		logx.ErrorfContext(ctx, "list pending machine probe notifications failed: %s", err.Error())
		return
	}
	for _, check := range checks {
		params := make(map[string]any)
		if err := json.Unmarshal([]byte(check.NotifyParams), &params); err != nil {
			logx.ErrorfContext(ctx, "invalid machine probe notification payload [%d]: %s", check.Id, err.Error())
			continue
		}
		sendErr := m.msgTmplApp.Send(ctx, check.NotifyTmplCode, params)
		status := entity.MachineProbeNotifySent
		notifyError := ""
		if sendErr != nil {
			notifyError = truncateProbeError(sendErr.Error())
			if check.NotifyTimes+1 < 5 {
				status = entity.MachineProbeNotifyPending
			} else {
				status = entity.MachineProbeNotifyFailed
			}
		}
		updates := map[string]any{
			"notify_status": status,
			"notify_times":  check.NotifyTimes + 1,
			"notify_error":  notifyError,
		}
		if _, err := m.probeCheckRepo.UpdateByCond(ctx, updates, &entity.MachineProbeCheck{Id: check.Id}); err != nil {
			logx.ErrorfContext(ctx, "update machine probe notification [%d] failed: %s", check.Id, err.Error())
		}
	}
}

func truncateProbeError(message string) string {
	if len(message) <= 900 {
		return message
	}
	// 按字节截断后回退到合法 rune 边界，避免把多字节 UTF-8 字符拦腰切断产生乱码
	b := []byte(message)[:900]
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func initMachineProbeScheduler() {
	if err := taskx.BindCronTaskWithLock("machine-probe-scheduler", "@every 30s", 55*time.Second, true, func() {
		ctx := contextx.WithTraceId(context.Background())
		GetMachineProbeApp().RunDue(ctx)
		GetMachineProbeApp().SendPendingNotifications(ctx)
	}); err != nil {
		logx.ErrorTrace("bind machine probe scheduler failed", err)
	}
	if err := taskx.BindCronTaskWithLock("machine-probe-cleanup", "@every 6h", 2*time.Minute, true, func() {
		GetMachineProbeApp().CleanupChecks(contextx.WithTraceId(context.Background()))
	}); err != nil {
		logx.ErrorTrace("bind machine probe cleanup failed", err)
	}
}
