package application

import (
	"context"
	"encoding/json"
	"mayfly-go/internal/machine/domain/entity"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"mayfly-go/pkg/taskx"

	"github.com/stretchr/testify/require"
)

func TestTCPMachineProbeExecutor(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	executor := &tcpMachineProbeExecutor{}
	probe := &entity.MachineProbe{Type: entity.MachineProbeTypeTCP, Target: "127.0.0.1", Port: port, TimeoutSeconds: 1}
	require.NoError(t, executor.Execute(context.Background(), probe, "127.0.0.1"))

	require.NoError(t, listener.Close())
	probe.Port = port
	require.Error(t, executor.Execute(context.Background(), probe, "127.0.0.1"))
}

func TestHTTPMachineProbeExecutor(t *testing.T) {
	hosts := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts <- r.Host
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	executor := &httpMachineProbeExecutor{}
	probe := &entity.MachineProbe{Type: entity.MachineProbeTypeHTTP, Target: server.URL, TimeoutSeconds: 1}
	require.NoError(t, executor.Execute(context.Background(), probe, "127.0.0.1"))
	require.Contains(t, <-hosts, "127.0.0.1")
	probe.Target = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	require.NoError(t, executor.Execute(context.Background(), probe, "127.0.0.1"), "域名只用于 Host/SNI，拨号必须固定到已验证 IP")
	require.Contains(t, <-hosts, "localhost")
	probe.Target = server.URL + "/fail"
	require.Error(t, executor.Execute(context.Background(), probe, "127.0.0.1"))
	probe.Target = "file:///etc/passwd"
	require.Error(t, executor.Execute(context.Background(), probe, "127.0.0.1"))
}

func TestTLSMachineProbeExecutorRejectsUntrustedCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer server.Close()
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)
	executor := &tlsMachineProbeExecutor{}
	probe := &entity.MachineProbe{Type: entity.MachineProbeTypeTLS, Target: host, Port: port, TimeoutSeconds: 1}
	require.Error(t, executor.Execute(context.Background(), probe, "127.0.0.1"), "平台不应为了探测成功而跳过证书校验")
}

func TestMachineProbeExecutorRegistryIsExtensible(t *testing.T) {
	custom := &testMachineProbeExecutor{probeType: 99}
	RegisterMachineProbeExecutor(custom)
	executor, err := getMachineProbeExecutor(99)
	require.NoError(t, err)
	require.Same(t, custom, executor)
	types := GetMachineProbeTypes()
	require.Contains(t, types, ProbeTypeInfo{Value: 99, LabelKey: "machine.probeTypeUnknown"})
}

type testMachineProbeExecutor struct{ probeType int8 }

func (e *testMachineProbeExecutor) Type() int8     { return e.probeType }
func (*testMachineProbeExecutor) LabelKey() string { return "machine.probeTypeUnknown" }
func (*testMachineProbeExecutor) Execute(context.Context, *entity.MachineProbe, string) error {
	return nil
}

func TestValidateMachineProbeTarget(t *testing.T) {
	ctx := context.Background()
	base := &entity.MachineProbe{Type: entity.MachineProbeTypeTCP, Target: "127.0.0.1", Port: 22, TimeoutSeconds: 1}
	ip, err := validateMachineProbeTarget(ctx, base, "127.0.0.1")
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", ip)
	base.Target = "127.0.0.2"
	_, err = validateMachineProbeTarget(ctx, base, "127.0.0.1")
	require.Error(t, err)
	base.Target = "localhost"
	ip, err = validateMachineProbeTarget(ctx, base, "127.0.0.1")
	require.NoError(t, err)
	require.NotEmpty(t, ip)

	httpProbe := &entity.MachineProbe{Type: entity.MachineProbeTypeHTTP, Target: "http://127.0.0.1:8080/health", TimeoutSeconds: 1}
	ip, err = validateMachineProbeTarget(ctx, httpProbe, "127.0.0.1")
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", ip)
	httpProbe.Target = "http://user:pass@127.0.0.1/health"
	_, err = validateMachineProbeTarget(ctx, httpProbe, "127.0.0.1")
	require.Error(t, err)
	httpProbe.Target = "file:///etc/passwd"
	_, err = validateMachineProbeTarget(ctx, httpProbe, "127.0.0.1")
	require.Error(t, err)
}

func TestPrepareProbeNotificationPersistsTransition(t *testing.T) {
	app := &machineProbeAppImpl{}
	// 新建探针落库默认未知（-1）：首次判定失败即告警
	probe := &entity.MachineProbe{Name: "ssh", Target: "127.0.0.1:22", NotifyTmplCode: "tpl", Status: entity.MachineProbeStatusUnknown}
	check := &entity.MachineProbeCheck{Success: false, Error: "refused", CheckTime: time.Now()}
	app.prepareProbeNotification(probe, "host", entity.MachineProbeStatusDown, check)
	require.Equal(t, entity.MachineProbeNotifyPending, check.NotifyStatus)
	var params map[string]any
	require.NoError(t, json.Unmarshal([]byte(check.NotifyParams), &params))
	require.Equal(t, "ssh", params["probeName"])
	require.Equal(t, "host", params["machineName"])
	require.Equal(t, "refused", params["error"])

	// 持续故障不得每周期重复通知（通知风暴）
	probe.Status = entity.MachineProbeStatusDown
	steadyDown := &entity.MachineProbeCheck{Success: false}
	app.prepareProbeNotification(probe, "host", entity.MachineProbeStatusDown, steadyDown)
	require.Zero(t, steadyDown.NotifyStatus, "持续故障不得重复通知")

	probe.Status = entity.MachineProbeStatusUp
	steady := &entity.MachineProbeCheck{Success: true}
	app.prepareProbeNotification(probe, "host", entity.MachineProbeStatusUp, steady)
	require.Zero(t, steady.NotifyStatus, "状态未变化不得重复通知")

	// 健康转故障是最必须告警的边沿
	failed := &entity.MachineProbeCheck{Success: false, Error: "timeout", CheckTime: time.Now()}
	app.prepareProbeNotification(probe, "host", entity.MachineProbeStatusDown, failed)
	require.Equal(t, entity.MachineProbeNotifyPending, failed.NotifyStatus, "健康转故障必须通知")

	probe.Status = entity.MachineProbeStatusDown
	recovered := &entity.MachineProbeCheck{Success: true}
	app.prepareProbeNotification(probe, "host", entity.MachineProbeStatusUp, recovered)
	require.Equal(t, entity.MachineProbeNotifyPending, recovered.NotifyStatus)
}

func TestTruncateProbeErrorKeepsRuneBoundary(t *testing.T) {
	// 900 字节边界落在多字节字符中间时，必须回退到合法 rune 边界而非产生非法 UTF-8
	message := strings.Repeat("错", 400) // 1200 字节
	got := truncateProbeError(message)
	require.True(t, utf8.ValidString(got), "截断后不得出现非法 UTF-8")
	require.LessOrEqual(t, len(got), 900)
	require.Equal(t, strings.Repeat("错", 300), got)
	require.Equal(t, "short", truncateProbeError("short"))
}

func TestMachineProbeBatchTimeoutCoversConfiguredTimeoutAndQueue(t *testing.T) {
	require.Equal(t, 10*time.Second, machineProbeBatchTimeout(nil))
	require.Equal(t, 35*time.Second, machineProbeBatchTimeout([]*entity.MachineProbe{{TimeoutSeconds: machineProbeMaxTimeout}}))

	probes := make([]*entity.MachineProbe, batchConcurrency+1)
	for i := range probes {
		probes[i] = &entity.MachineProbe{TimeoutSeconds: machineProbeMaxTimeout}
	}
	require.Equal(t, 65*time.Second, machineProbeBatchTimeout(probes), "排队批次也不能被小于单次超时的总 Context 提前取消")
}

func TestMachineProbeRunGuardPreventsConcurrentRuns(t *testing.T) {
	guard := &taskx.RunGuard[string]{LockTTL: time.Minute}
	runID, ok := guard.AcquireWithRunId("machine-probe:1")
	require.True(t, ok)
	_, ok = guard.AcquireWithRunId("machine-probe:1")
	require.False(t, ok)
	guard.ReleaseWithRunId("machine-probe:1", runID)
	_, ok = guard.AcquireWithRunId("machine-probe:1")
	require.True(t, ok)
	guard.Release("machine-probe:1")
}
