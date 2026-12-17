package mcm

import (
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"mayfly-go/pkg/pool"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// silentReader 先吐出一段预置字节（模拟握手响应），之后永久静默
type silentReader struct {
	mu  sync.Mutex
	buf []byte
}

func (r *silentReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	if len(r.buf) > 0 {
		n := copy(p, r.buf)
		r.buf = r.buf[n:]
		r.mu.Unlock()
		return n, nil
	}
	r.mu.Unlock()
	select {} // 对端不再发任何报文，也不关闭连接
}

// nopWriteCloser 丢弃所有写出，只满足 io.WriteCloser
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// recordConn 记录底层连接是否已被关闭以及首次关闭的时刻
type recordConn struct {
	net.Conn

	mu       sync.Mutex
	closed   bool
	closedAt time.Time
}

func (c *recordConn) Close() error {
	c.mu.Lock()
	c.closed = true
	if c.closedAt.IsZero() {
		c.closedAt = time.Now()
	}
	c.mu.Unlock()
	return nil
}

func (c *recordConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// closeTime 返回首次关闭时刻（未关闭时为 time.Time{}）
func (c *recordConn) closeTime() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closedAt
}

// newSilentSftpClient 造一个“对端静默”的 sftp 客户端：握手版本包由我们喂进去，
// 之后接收协程会永远阻塞在读上——这正是 pkg/sftp 的 Close 会 wg.Wait 卡住的真实形态
func newSilentSftpClient(t *testing.T) *sftp.Client {
	t.Helper()

	// SSH_FXP_VERSION: uint32 length=5, byte type=2, uint32 version=3
	versionPacket := []byte{0x00, 0x00, 0x00, 0x05, 0x02, 0x00, 0x00, 0x00, 0x03}
	reader := &silentReader{buf: versionPacket}

	client, err := sftp.NewClientPipe(reader, nopWriteCloser{io.Discard})
	if err != nil {
		t.Fatalf("构造静默 sftp 客户端失败: %v", err)
	}

	// 这里故意不做 Cleanup 关闭：这个客户端的 Close 永远等不到对端，
	// 只能在用例里通过有界关闭验证；进程退出时它随之消失
	return client
}

// TestCliCloseBoundedWhenSftpPeerSilent sftp 的 Close 会等接收协程退出，对端静默时没有上界；
// 它跑在机器连接池的回收路径上，一条卡住就会拖住整池回收。
// 断言两件事：① 窗口内不碰底层（先给 sftp 收尾机会）；② 窗口过后强断，总时长有界
func TestCliCloseBoundedWhenSftpPeerSilent(t *testing.T) {
	old := pool.ConnCloseTimeout
	pool.ConnCloseTimeout = 200 * time.Millisecond
	defer func() { pool.ConnCloseTimeout = old }()
	oldGraceful := pool.GracefulCloseTimeout
	pool.GracefulCloseTimeout = 200 * time.Millisecond
	defer func() { pool.GracefulCloseTimeout = oldGraceful }()

	underlying := &recordConn{}
	cli := &Cli{
		Info:       new(MachineInfo),
		sshConn:    &sshConn{netConn: underlying}, // client 为 nil：只验证底层断开与有界性
		sftpClient: newSilentSftpClient(t),
	}

	start := time.Now()
	// 伪 sftp 的接收协程读的是内存 reader（不是底层 netConn），强断也无法打断它；
	// 所以这里允许如实上报 ErrCloseTimeout，关键是有界返回且底层已断
	if err := cli.Close(); err != nil && !errors.Is(err, pool.ErrCloseTimeout) {
		t.Fatalf("关闭不应报意外错误: %v", err)
	}
	elapsed := time.Since(start)

	if !underlying.isClosed() {
		t.Fatal("优雅窗口内没关完时必须强断底层，让依赖它的读写立即失败")
	}
	// 强断时机必须落在优雅窗口之后（早于窗口即说明没给 sftp 收尾机会）
	if d := underlying.closeTime().Sub(start); d < pool.GracefulCloseTimeout*8/10 {
		t.Fatalf("必须先给 sftp 优雅窗口、窗口过后再强断；实际 %v 就断开了", d)
	}
	if elapsed > 4*pool.GracefulCloseTimeout {
		t.Fatalf("sftp 对端静默时关闭也必须在预算内返回，实际等待 %v", elapsed)
	}
	if cli.sshConn != nil || cli.sftpClient != nil {
		t.Fatal("关闭后必须摘掉引用，避免被继续复用")
	}
}

// TestSshConnInterruptClosesUnderlyingImmediately 锁定 interrupt 的不变量：
// 有底层句柄时必须同步断开（不得丢给后台协程慢慢关），因为取消路径靠它立即打断阻塞读
func TestSshConnInterruptClosesUnderlyingImmediately(t *testing.T) {
	underlying := &recordConn{}
	conn := &sshConn{netConn: underlying}

	conn.interrupt()

	if !underlying.isClosed() {
		t.Fatal("interrupt 必须立即断开底层句柄")
	}
}

// TestCliConcurrentCloseAndUse 关闭与使用并发时必须无数据竞争。
//
// Cli 本是共享对象（终端/sftp/采集都在用），而 Close 会摘掉 sshConn/sftpClient，
// 两个字段若裸读写就是数据竞争。本用例需要在 -race 下运行才有诊断意义
func TestCliConcurrentCloseAndUse(t *testing.T) {
	addr := startExecSSHServer(t, func(channel ssh.Channel, _ string) {
		_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
		_ = channel.Close()
	})
	cli := newExecTestClient(t, addr)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _ = cli.GetSftpCli()
				if session, err := cli.GetSession(); err == nil {
					_ = session.Close()
				}
				_ = cli.Ping()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
		_ = cli.Close()
	}()
	wg.Wait()

	if cli.currentConn() != nil {
		t.Fatal("关闭后不得再持有连接")
	}
}

// TestKeepaliveTimeoutWithinHealthCheckBudget keepalive 自己的判定必须先于池探活超时到达：
// 若 sshKeepaliveTimeout >= pool.HealthCheckTimeout，健康检查会先按外层超时判死，
// 「keepalive 超时」这条更准确的失败原因永远看不到
func TestKeepaliveTimeoutWithinHealthCheckBudget(t *testing.T) {
	if sshKeepaliveTimeout >= pool.HealthCheckTimeout {
		t.Fatalf("sshKeepaliveTimeout(%v) 必须小于 pool.HealthCheckTimeout(%v)", sshKeepaliveTimeout, pool.HealthCheckTimeout)
	}
}
