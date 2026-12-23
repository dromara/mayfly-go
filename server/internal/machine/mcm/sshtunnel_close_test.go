package mcm

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/pool"

	"golang.org/x/crypto/ssh"
)

// startHalfOpenProxy 起一个 TCP 中继：正常转发，直到 blackhole 被调用后彻底静默
// （既不转发也不再关闭连接）。用来忠实模拟「链路半开」：客户端发出去的一切都没有回音
func startHalfOpenProxy(t *testing.T, upstream string) (proxyAddr string, blackhole func()) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听代理端口失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	dead := make(chan struct{})
	var once sync.Once
	blackhole = func() { once.Do(func() { close(dead) }) }

	go func() {
		for {
			down, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			up, dialErr := net.Dial("tcp", upstream)
			if dialErr != nil {
				_ = down.Close()
				continue
			}

			relay := func(dst, src net.Conn) {
				buf := make([]byte, 4096)
				for {
					select {
					case <-dead:
						return // 静默：不转发、不关闭
					default:
					}
					_ = src.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
					n, readErr := src.Read(buf)
					if n > 0 {
						if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
							return
						}
					}
					if readErr != nil {
						var netErr net.Error
						if errors.As(readErr, &netErr) && netErr.Timeout() {
							continue
						}
						return
					}
				}
			}

			go relay(up, down)
			go relay(down, up)
		}
	}()

	return ln.Addr().String(), blackhole
}

// dialSilentPeer 经半开代理连上测试 SSH 服务后立刻让链路静默，返回客户端连接与黑洞开关
func dialSilentPeer(t *testing.T) (*sshConn, func()) {
	t.Helper()

	sshAddr := startTestSSHServer(t)
	proxyAddr, blackhole := startHalfOpenProxy(t, sshAddr)

	host, portStr, err := net.SplitHostPort(proxyAddr)
	if err != nil {
		t.Fatalf("解析代理地址失败: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("解析代理端口失败: %v", err)
	}

	mi := &MachineInfo{
		Name:            "half-open",
		Ip:              host,
		Port:            port,
		Username:        "audit",
		Password:        "secret",
		AuthMethod:      int8(tagentity.AuthCertCiphertextTypePassword),
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	conn, err := mi.GetSshConn(nil)
	if err != nil {
		t.Fatalf("经代理建 SSH 连接失败: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return conn, blackhole
}

// TestRunWithContextCancelInterruptsSilentPeer 取消必须能立即打断半开链路上阻塞中的执行（<1s）。
//
// 它锁的是不变量（取消后必定很快返回且错误为 context.Canceled），而不是区分
// forceDisconnect 与 Close 的实现差异：当前 x/crypto 的 Close 本身就会先关 socket，
// 两种写法都能打断；这里把优雅窗口调大只是为了确保将来若误接入优雅路径会暴露出来
func TestRunWithContextCancelInterruptsSilentPeer(t *testing.T) {
	oldGraceful := pool.GracefulCloseTimeout
	pool.GracefulCloseTimeout = 2 * time.Second
	defer func() { pool.GracefulCloseTimeout = oldGraceful }()

	started := make(chan struct{}, 1)
	sshAddr := startExecSSHServer(t, func(channel ssh.Channel, _ string) {
		select {
		case started <- struct{}{}:
		default:
		}
		time.Sleep(30 * time.Second)
	})
	cli, blackhole := dialCliThroughHalfOpen(t, sshAddr)

	ctx, cancel := context.WithCancel(context.Background())
	execDone := make(chan error, 1)
	go func() {
		_, err := cli.RunWithContext(ctx, 30*time.Second, "sleep 30")
		execDone <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("命令未进入执行，无法验证取消打断")
	}
	blackhole() // 链路半开：命令输出永远回不来

	start := time.Now()
	cancel()
	select {
	case err := <-execDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("取消必须原样返回 context.Canceled，实际: %v", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("取消必须立即强断，不能走优雅窗口；实际等待 %v", elapsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消后半开链路下的执行没有返回")
	}
}

// dialCliThroughHalfOpen 经半开代理连上测试 SSH 服务，返回 Cli 与黑洞开关
func dialCliThroughHalfOpen(t *testing.T, sshAddr string) (*Cli, func()) {
	t.Helper()

	proxyAddr, blackhole := startHalfOpenProxy(t, sshAddr)
	host, portStr, err := net.SplitHostPort(proxyAddr)
	if err != nil {
		t.Fatalf("解析代理地址失败: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("解析代理端口失败: %v", err)
	}

	mi := &MachineInfo{
		Name:            "half-open-exec",
		Ip:              host,
		Port:            port,
		Username:        "exec",
		Password:        "secret",
		AuthMethod:      int8(tagentity.AuthCertCiphertextTypePassword),
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	conn, err := mi.GetSshConn(nil)
	if err != nil {
		t.Fatalf("经代理建 SSH 连接失败: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return &Cli{Info: mi, sshConn: conn}, blackhole
}

// TestSshConnCloseReturnsWithSilentPeer 对端静默（链路半开）时，关闭必须有界返回。
//
// 关闭动作跑在连接池回收路径上：x/crypto 的 Close 在关 socket 之后会等 kexLoop 退出，
// 这个等待没有 deadline，所以必须有「窗口过后强断底层」的兜底，不能把池回收交给它
func TestSshConnCloseReturnsWithSilentPeer(t *testing.T) {
	conn, blackhole := dialSilentPeer(t)
	blackhole()
	time.Sleep(50 * time.Millisecond) // 给中继线程一点时间停下来

	start := time.Now()
	err := conn.Close()
	elapsed := time.Since(start)

	if err != nil && !errors.Is(err, pool.ErrCloseTimeout) {
		t.Fatalf("关闭不应报意外错误: %v", err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("对端静默时关闭也必须快速返回，实际等待 %v", elapsed)
	}
}

// TestSshConnPingBounded 链路半开时 keepalive 不能无限等：它是连接池健康检查的入口，
// 无上界时每轮健康检查都会漏一个挂住的协程
func TestSshConnPingBounded(t *testing.T) {
	old := sshKeepaliveTimeout
	sshKeepaliveTimeout = 100 * time.Millisecond
	defer func() { sshKeepaliveTimeout = old }()

	conn, blackhole := dialSilentPeer(t)
	blackhole()
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	err := conn.ping()
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("链路静默时 keepalive 必须报错")
	}
	if elapsed > time.Second {
		t.Fatalf("keepalive 必须按预算返回，实际等待 %v", elapsed)
	}
}

// TestSshTunnelMachineCloseWithSilentPeer 隧道机器的关闭必须在预算内完成，
// 且关闭后所有隧道操作都要快速失败而不是空指针 panic 或无休止等待
func TestSshTunnelMachineCloseWithSilentPeer(t *testing.T) {
	conn, blackhole := dialSilentPeer(t)
	blackhole()
	time.Sleep(50 * time.Millisecond)

	stm := &SshTunnelMachine{machineCode: "machine_7", conns: []*sshConn{conn}, tunnels: map[string]*Tunnel{}}

	// 关闭前先占一条隧道，验证隧道会被一并关掉
	tunnelKey := buildTunnelKey(stm.identity(), "10.0.0.1:3306")
	tunnel, err := stm.openTunnel(tunnelKey, "127.0.0.1:0", "10.0.0.1:3306")
	if err != nil {
		t.Fatalf("建立隧道失败: %v", err)
	}
	tunnel.refCount.Store(5) // 引用计数再高也要在机器关闭时释放

	start := time.Now()
	if err := stm.Close(); err != nil {
		t.Fatalf("关闭隧道机器失败: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Fatalf("关闭隧道机器必须在预算内返回，实际等待 %v", elapsed)
	}
	if !tunnel.Closed.Load() {
		t.Fatal("机器关闭必须把持有的隧道一起关掉")
	}

	// 关闭后：所有入口都快速失败
	if _, err := stm.openTunnel("k", "127.0.0.1:0", "10.0.0.1:3306"); err == nil {
		t.Fatal("关闭后不得再建立隧道")
	}
	if _, err := stm.GetDialConn("tcp", "10.0.0.1:3306"); err == nil {
		t.Fatal("关闭后不得再拨号")
	}
	if err := stm.Ping(); err == nil {
		t.Fatal("关闭后 keepalive 必须报错而不是 panic")
	}
	// 关闭后释放隧道引用不能阻塞、不能 panic（tunnels 已被置空）
	stm.closeTunnel(tunnelKey)

	// 重复关闭幂等
	if err := stm.Close(); err != nil {
		t.Fatalf("重复关闭应幂等返回 nil，实际: %v", err)
	}
}

// TestCloseMachineTunnelDoesNotCreateConn 关闭路径不得反向建连：
// 缓存为空时如果允许新建，就会在关闭动作里重新拨号一条 ssh（上游往往正是要废弃的死链路）
func TestCloseMachineTunnelDoesNotCreateConn(t *testing.T) {
	const machineCode = "machine_4242"
	key := TunnelPoolKey(machineCode, "fp-close")

	var factoryCalls int32
	if _, err := tunnelPoolGroup.GetCachePool(key, func(context.Context) (*SshTunnelMachine, error) {
		factoryCalls++
		return &SshTunnelMachine{machineCode: machineCode, tunnels: map[string]*Tunnel{}}, nil
	}); err != nil {
		t.Fatalf("注册隧道池失败: %v", err)
	}
	defer func() { _ = tunnelPoolGroup.Close(key) }()

	// 缓存为空（上面只建了池，没有取连接）
	CloseSshTunnelMachineByCode(machineCode)

	if factoryCalls != 0 {
		t.Fatalf("关闭路径不得触发建连，实际调用工厂 %d 次", factoryCalls)
	}
}

// TestDeleteCliClosesPoolEvenWhenEmpty 池里没有连接时也必须把该 key 关掉：
// 按机器 code 前缀关闭该机器全部指纹对应的连接池
func TestDeleteCliClosesPoolEvenWhenEmpty(t *testing.T) {
	const machineCode = "machine-deletecli-empty-test"
	key := CliPoolKey(machineCode, "fp-deletecli")
	if _, err := poolGroup.GetCachePool(key, func(context.Context) (*Cli, error) {
		return &Cli{Info: &MachineInfo{}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := poolGroup.Get(key); !ok {
		t.Fatal("池应已注册")
	}

	DeleteCli(machineCode)

	if _, ok := poolGroup.Get(key); ok {
		t.Fatal("DeleteCli 必须按机器 code 前缀关掉空池")
	}
	if err := poolGroup.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("关闭协程应收尾: %v", err)
	}
}
