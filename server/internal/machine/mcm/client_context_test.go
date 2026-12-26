package mcm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestRunWithContextCancellationAndTimeout(t *testing.T) {
	addr := startExecSSHServer(t, func(channel ssh.Channel, _ string) {
		_ = channel
		time.Sleep(30 * time.Second)
	})
	client := newExecTestClient(t, addr)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	started := time.Now()
	_, err := client.RunWithContext(ctx, 5*time.Second, "sleep 30")
	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, time.Since(started), 2*time.Second)

	client = newExecTestClient(t, addr)
	started = time.Now()
	_, err = client.RunWithContext(context.Background(), 100*time.Millisecond, "sleep 30")
	require.ErrorIs(t, err, ErrRunTimeout)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestRunWithContextSuccess(t *testing.T) {
	addr := startExecSSHServer(t, func(channel ssh.Channel, command string) {
		_, _ = io.WriteString(channel, "ok:"+command)
		_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
		_ = channel.Close()
	})
	client := newExecTestClient(t, addr)
	output, err := client.RunWithContext(context.Background(), time.Second, "echo ok")
	require.NoError(t, err)
	require.Equal(t, "ok:echo ok", output)
}

func newExecTestClient(t *testing.T, addr string) *Cli {
	t.Helper()
	sshClient, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "exec-test", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	require.NoError(t, err)
	conn := &sshConn{client: sshClient}
	t.Cleanup(func() { _ = conn.Close() })
	return &Cli{sshConn: conn, Info: new(MachineInfo)}
}

// TestGetMachineCliRetryUsesCurrentCallerCtx 建池失败后池对象仍在池组里且缓存为空，重试复用旧工厂；
// 工厂回调必须吃本次取连接方的 ctx，不能吃建池首请求已被取消的 ctx（否则重试恒报 context canceled）。
func TestGetMachineCliRetryUsesCurrentCallerCtx(t *testing.T) {
	const code = "machine_cli_stale_ctx"
	defer DeleteCli(code)

	type ctxKey struct{}
	firstCtx, cancelFirst := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "first"))
	var seen []any
	getMachine := func(ctx context.Context) (*MachineInfo, error) {
		seen = append(seen, ctx.Value(ctxKey{}))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("ssh unreachable")
	}

	if _, err := GetMachineCli(firstCtx, code, "fp", getMachine); err == nil {
		t.Fatal("首轮应失败")
	}
	poolKey := CliPoolKey(code, "fp")
	firstPool, ok := poolGroup.Get(poolKey)
	if !ok {
		t.Fatal("首轮失败后连接池对象应留在池组中供重试复用")
	}
	cancelFirst()

	retryCtx := context.WithValue(context.Background(), ctxKey{}, "retry")
	_, err := GetMachineCli(retryCtx, code, "fp", getMachine)
	if retryPool, ok := poolGroup.Get(poolKey); !ok || retryPool != firstPool {
		t.Fatal("重试必须复用首轮建池的工厂实例，否则本用例未覆盖旧工厂路径")
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("重试吃到了首轮已取消的 ctx，报 context canceled 而非真实错误: %v", err)
	}
	if err == nil || err.Error() != "ssh unreachable" {
		t.Fatalf("重试应返回真实建连错误，实际: %v", err)
	}
	if len(seen) != 2 || seen[0] != "first" || seen[1] != "retry" {
		t.Fatalf("工厂回调应依次收到本次取连接方的 ctx，实际: %v", seen)
	}
	DeleteCli(code)
	if _, ok := poolGroup.Get(poolKey); ok {
		t.Fatal("DeleteCli 必须回收从未建成过连接的空池")
	}
}

// TestGetSshTunnelMachineByCodeRetryUsesCurrentCallerCtx 同上，锁隧道池工厂的 ctx 透传。
func TestGetSshTunnelMachineByCodeRetryUsesCurrentCallerCtx(t *testing.T) {
	const code = "machine_tunnel_stale_ctx"
	defer CloseSshTunnelMachineByCode(code)

	type ctxKey struct{}
	firstCtx, cancelFirst := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "first"))
	var seen []any
	getMachine := func(ctx context.Context) (*MachineInfo, error) {
		seen = append(seen, ctx.Value(ctxKey{}))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("ssh tunnel unreachable")
	}

	if _, err := GetSshTunnelMachineByCode(firstCtx, code, "fp", getMachine); err == nil {
		t.Fatal("首轮应失败")
	}
	poolKey := TunnelPoolKey(code, "fp")
	firstPool, ok := tunnelPoolGroup.Get(poolKey)
	if !ok {
		t.Fatal("首轮失败后隧道池对象应留在池组中供重试复用")
	}
	cancelFirst()

	retryCtx := context.WithValue(context.Background(), ctxKey{}, "retry")
	_, err := GetSshTunnelMachineByCode(retryCtx, code, "fp", getMachine)
	if retryPool, ok := tunnelPoolGroup.Get(poolKey); !ok || retryPool != firstPool {
		t.Fatal("重试必须复用首轮建池的工厂实例，否则本用例未覆盖旧工厂路径")
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("重试吃到了首轮已取消的 ctx，报 context canceled 而非真实错误: %v", err)
	}
	if err == nil || err.Error() != "ssh tunnel unreachable" {
		t.Fatalf("重试应返回真实建连错误，实际: %v", err)
	}
	if len(seen) != 2 || seen[0] != "first" || seen[1] != "retry" {
		t.Fatalf("工厂回调应依次收到本次取连接方的 ctx，实际: %v", seen)
	}
	CloseSshTunnelMachineByCode(code)
	if _, ok := tunnelPoolGroup.Get(poolKey); ok {
		t.Fatal("CloseSshTunnelMachineByCode 必须回收从未建成过连接的空池")
	}
}

func startExecSSHServer(t *testing.T, handle func(ssh.Channel, string)) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go serveExecSSHConn(conn, config, handle)
		}
	}()
	return listener.Addr().String()
}

func serveExecSSHConn(conn net.Conn, config *ssh.ServerConfig, handle func(ssh.Channel, string)) {
	defer func() { _ = conn.Close() }()
	sshConn, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer func() { _ = sshConn.Close() }()
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "only session is supported")
			continue
		}
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer func() { _ = channel.Close() }()
			for request := range channelRequests {
				if request.Type != "exec" {
					_ = request.Reply(false, nil)
					continue
				}
				var payload struct{ Command string }
				if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
					_ = request.Reply(false, nil)
					return
				}
				if err := request.Reply(true, nil); err != nil {
					return
				}
				handle(channel, payload.Command)
				return
			}
		}()
	}
}
