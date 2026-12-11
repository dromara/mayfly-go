package application

import (
	"context"
	"crypto/tls"
	"fmt"
	"mayfly-go/internal/machine/domain/entity"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"
)

// MachineProbeExecutor 探测执行器扩展点。新增探测类型只需实现接口并注册，应用层无需改动。
type MachineProbeExecutor interface {
	Type() int8
	LabelKey() string
	Execute(ctx context.Context, probe *entity.MachineProbe, targetIP string) error
}

// ProbeTypeInfo 探测类型展示元信息，与执行器注册项同源。
type ProbeTypeInfo struct {
	Value    int8
	LabelKey string
}

var machineProbeExecutors = struct {
	sync.RWMutex
	items map[int8]MachineProbeExecutor
}{items: make(map[int8]MachineProbeExecutor)}

func RegisterMachineProbeExecutor(executor MachineProbeExecutor) {
	machineProbeExecutors.Lock()
	defer machineProbeExecutors.Unlock()
	machineProbeExecutors.items[executor.Type()] = executor
}

func getMachineProbeExecutor(probeType int8) (MachineProbeExecutor, error) {
	machineProbeExecutors.RLock()
	defer machineProbeExecutors.RUnlock()
	executor := machineProbeExecutors.items[probeType]
	if executor == nil {
		return nil, fmt.Errorf("unsupported machine probe type: %d", probeType)
	}
	return executor, nil
}

func GetMachineProbeTypes() []ProbeTypeInfo {
	machineProbeExecutors.RLock()
	defer machineProbeExecutors.RUnlock()
	types := make([]ProbeTypeInfo, 0, len(machineProbeExecutors.items))
	for _, executor := range machineProbeExecutors.items {
		types = append(types, ProbeTypeInfo{Value: executor.Type(), LabelKey: executor.LabelKey()})
	}
	slices.SortFunc(types, func(a, b ProbeTypeInfo) int { return int(a.Value) - int(b.Value) })
	return types
}

func init() {
	RegisterMachineProbeExecutor(&tcpMachineProbeExecutor{})
	RegisterMachineProbeExecutor(&httpMachineProbeExecutor{})
	RegisterMachineProbeExecutor(&tlsMachineProbeExecutor{})
}

type tcpMachineProbeExecutor struct{}

func (*tcpMachineProbeExecutor) Type() int8       { return entity.MachineProbeTypeTCP }
func (*tcpMachineProbeExecutor) LabelKey() string { return "machine.probeTypeTcp" }

func (*tcpMachineProbeExecutor) Execute(ctx context.Context, probe *entity.MachineProbe, targetIP string) error {
	dialer := net.Dialer{Timeout: time.Duration(probe.TimeoutSeconds) * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(targetIP, fmt.Sprint(probe.Port)))
	if err != nil {
		return err
	}
	return conn.Close()
}

type httpMachineProbeExecutor struct{}

func (*httpMachineProbeExecutor) Type() int8       { return entity.MachineProbeTypeHTTP }
func (*httpMachineProbeExecutor) LabelKey() string { return "machine.probeTypeHttp" }

func (*httpMachineProbeExecutor) Execute(ctx context.Context, probe *entity.MachineProbe, targetIP string) error {
	parsed, err := url.Parse(probe.Target)
	if err != nil {
		return err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("HTTP probe target must use http or https")
	}
	originalHost := parsed.Host
	originalHostname := parsed.Hostname()
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	parsed.Host = net.JoinHostPort(targetIP, port)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return err
	}
	request.Host = originalHost
	request.Header.Set("User-Agent", "mayfly-go-probe/1.0")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(dialCtx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Duration(probe.TimeoutSeconds) * time.Second}).DialContext(dialCtx, network, net.JoinHostPort(targetIP, port))
	}
	if parsed.Scheme == "https" {
		transport.TLSClientConfig = &tls.Config{ServerName: originalHostname, MinVersion: tls.VersionTLS12}
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   time.Duration(probe.TimeoutSeconds) * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 400 {
		return fmt.Errorf("unexpected HTTP status: %d", response.StatusCode)
	}
	return nil
}

type tlsMachineProbeExecutor struct{}

func (*tlsMachineProbeExecutor) Type() int8       { return entity.MachineProbeTypeTLS }
func (*tlsMachineProbeExecutor) LabelKey() string { return "machine.probeTypeTls" }

func (*tlsMachineProbeExecutor) Execute(ctx context.Context, probe *entity.MachineProbe, targetIP string) error {
	host := probe.Target
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: time.Duration(probe.TimeoutSeconds) * time.Second},
		Config: &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		},
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(targetIP, fmt.Sprint(probe.Port)))
	if err != nil {
		return err
	}
	return conn.Close()
}
