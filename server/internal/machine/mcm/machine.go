package mcm

import (
	"context"
	"errors"
	"fmt"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/pool"
	"mayfly-go/pkg/utils/netx"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cast"
	"golang.org/x/crypto/ssh"
)

// sshConnectTimeout SSH 建链总超时：TCP 连接与后续握手共用这一上限（20s 覆盖跨境/弱网链路）。
// ssh.ClientConfig.Timeout 只约束 TCP dial（x/crypto/ssh Dial 内部就是 DialTimeout），
// 对端接受连接却不回 banner 时握手会无限阻塞，因此必须由连接层自己兑底。
var sshConnectTimeout = 20 * time.Second

// sshKeepaliveTimeout 是 keepalive 请求等待对端回复的预算。
// 必须严格小于 pool.HealthCheckTimeout：探活由池的健康检查驱动，外层先到点就会
// 变成「探活超时」而看不到 keepalive 自己的判定，两种失败原因就混在一起了
var sshKeepaliveTimeout = 4 * time.Second

// sshConn 一条已建立的 ssh 客户端及其底层网络连接。
//
// 保留 netConn 只为一件事：关闭卡住时能强制打断客户端内部的等待。x/crypto 的
// handshakeTransport.Close() 会 <-kexLoopDone，而握手层从不设置读写 deadline，
// 对端半死时这个等待没有上界（会一直挂到整个池的回收超时），
// 先关底层连接能让内部读写立即出错，Close 才能真正返回。
type sshConn struct {
	client  *ssh.Client
	netConn net.Conn
}

// forceDisconnect 只断开底层网络连接，不做任何等待。
// 依赖它的读写（含 sftp 的接收协程）会立即失败，这比等它们自然结束可靠
func (c *sshConn) forceDisconnect() {
	if c != nil && c.netConn != nil {
		closeQuietly(c.netConn)
	}
}

// interrupt 立即打断连接上阻塞中的 IO（取消/超时等紧急路径）。
//
// 优先断底层句柄（无等待）；若该 sshConn 没有保留底层句柄（构造路径遗漏 netConn），
// 退化为后台关闭客户端：client.Close 自身会先关 socket，放到后台是为了不在紧急路径上
// 等它的收尾——否则一次缺字段就会让“立即中断”变成等满预算
func (c *sshConn) interrupt() {
	if c == nil {
		return
	}
	c.forceDisconnect()
	if c.netConn == nil && c.client != nil {
		client := c.client
		gox.Go(func() {
			_ = client.Close()
		})
	}
}

// Close 关闭 ssh 连接：先给正常关闭一个优雅窗口（健康链路毫秒级，
// mux 与收发协程能正常收尾），卡住再强断底层连接。
//
// x/crypto 的客户端 Close 不发 SSH_MSG_DISCONNECT（只有服务端在握手失败时发），
// 它是先关 socket、再等 kexLoop 退出；协议层的优雅结束发生在 channel 层
// （sftp/session 的 Close 会发 SSH_MSG_CHANNEL_CLOSE），那一段由 Cli.Close 里的 sftp 收尾负责
func (c *sshConn) Close() error {
	return c.closeWithin(pool.ConnCloseTimeout)
}

// closeWithin 是 Close 的预算可传入版本：多段收尾（多跳隧道）用同一 deadline 依次扣减，
// 总耗时不超过单连接预算
func (c *sshConn) closeWithin(total time.Duration) error {
	if c == nil {
		return nil
	}
	if c.client == nil {
		c.forceDisconnect()
		return nil
	}

	// 底层可能已被并发断开（Cli.Close 的 sftp 收尾已强断过），
	// 此时 client.Close 返回的 closed-network 一类错误属于预期，不上报；
	// 只有真正没关完（超过预算）才如实交给调用方
	err := pool.GracefulCloseWithin(total, c.forceDisconnect, c.client.Close)
	if errors.Is(err, pool.ErrCloseTimeout) {
		return err
	}
	if err != nil {
		logx.Debugf("close ssh client: %v", err)
	}
	return nil
}

// ping 发送 keepalive 请求并等待回复。
//
// SendRequest(wantReply=true) 在链路半开时不会返回，而本方法由连接池健康检查调用，
// 无上界会每轮漏一个协程；超时即报错，由池回收该连接（回收会强制断开底层连接）
func (c *sshConn) ping() error {
	if c == nil || c.client == nil {
		return errors.New("ssh client is not connected")
	}

	done := make(chan error, 1)
	gox.Go(func() {
		_, _, err := c.client.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}, func(panicErr error) {
		done <- panicErr
	})

	timer := time.NewTimer(sshKeepaliveTimeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return fmt.Errorf("ssh keepalive timeout after %s", sshKeepaliveTimeout)
	}
}

// 机器信息
type MachineInfo struct {
	model.ExtraData

	Name    string `json:"name"`
	Code    string `json:"code"`
	Variant string `json:"variant"` // 连接协议：ssh / rdp / vnc

	// Fingerprint 连接配置指纹（含凭证）：连接池与隧道池按 (code, fingerprint) 组键
	Fingerprint string `json:"-"`

	Ip   string `json:"ip"` // IP地址
	Port int    `json:"-"`  // 端口号

	AuthCertCode string `json:"authCertCode"`
	AuthMethod   int8   `json:"-"` // 授权认证方式
	Username     string `json:"-"` // 用户名
	Password     string `json:"-"`
	Passphrase   string `json:"-"` // 私钥口令

	SshTunnelMachine *MachineInfo `json:"-"` // ssh隧道机器
	RemoteAddr       string       `json:"-"` // ssh隧道远程地址，格式 ip:port
	EnableRecorder   bool         `json:"-"` // 是否启用终端回放记录
	CodePath         []string     `json:"codePath"`

	// HostKeyCallback 主机公钥校验回调，由 application 层按信任策略（首次信任/指纹比对/失配拒绝）装配。
	// 未装配即连接属于编程错误，连接层按拒绝处理而非静默放行
	HostKeyCallback ssh.HostKeyCallback `json:"-"`

	// Proxy 出网代理拨号器，由 application 层按机器 extra 装配；nil 表示直连。
	// 仅作用于直连机器：跳板链内部通道、以及已被 SSH 隧道改写为本地暴露地址的目标机都走隧道，代理不叠加
	Proxy netx.OutboundDialer `json:"-"`
}

var _ (SshTunnelAble) = (*MachineInfo)(nil)

// GetSshTunnelMachineCode 返回隧道机器的资源 code（未走隧道时为空串）
func (mi *MachineInfo) GetSshTunnelMachineCode() string {
	if mi.SshTunnelMachine == nil {
		return ""
	}
	return mi.SshTunnelMachine.Code
}

// CipherList 返回启用的 SSH 加密算法清单（ciphers 内置属性，tags 类型存 JSON 数组）
func (mi *MachineInfo) CipherList() []string {
	return mi.stringListExtra("ciphers")
}

// KeyExchangeList 返回启用的 SSH 密钥交换算法清单（keyExchanges 内置属性）
func (mi *MachineInfo) KeyExchangeList() []string {
	return mi.stringListExtra("keyExchanges")
}

// stringListExtra 读取 tags 类型内置属性：兼容 JSON 字符串数组与旧版逗号分隔字符串
func (mi *MachineInfo) stringListExtra(key string) []string {
	v, ok := mi.Extra[key]
	if !ok || v == nil {
		return nil
	}
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			if s := strings.TrimSpace(cast.ToString(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		return splitCommaList(val)
	default:
		return splitCommaList(cast.ToString(val))
	}
}

func splitCommaList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (mi *MachineInfo) GetRemoteAddr() string {
	if mi.RemoteAddr != "" {
		return mi.RemoteAddr
	}
	return fmt.Sprintf("%s:%d", mi.Ip, mi.Port)
}

func (mi *MachineInfo) UseSshTunnel() bool {
	return mi.SshTunnelMachine != nil
}

// HostKeyAddr 返回主机公钥信任键：连接改写前的原始目标地址（ip:port）。
// 不能用 ssh 回调传入的 hostname：跳板隧道会把连接地址改写为本地暴露地址；
// RemoteAddr 在改写前已被记录为原始地址，未走隧道时 Ip/Port 本身即原始值
func (mi *MachineInfo) HostKeyAddr() string {
	if mi.RemoteAddr != "" {
		return mi.RemoteAddr
	}
	return fmt.Sprintf("%s:%d", mi.Ip, mi.Port)
}

// GetSshConn 获取ssh客户端连接
func (mi *MachineInfo) GetSshConn(jumpConn *sshConn) (*sshConn, error) {
	if mi.HostKeyCallback == nil {
		// 信任策略未装配即发起连接属于装配缺陷而非可降级场景：
		// 跳过校验等于对中间人攻击不设防，宁可让这台机器连不上
		return nil, errorx.NewBizf("machine [%s] host key verify policy is not configured, connection rejected", mi.Name)
	}
	config := &ssh.ClientConfig{
		User:            mi.Username,
		HostKeyCallback: mi.HostKeyCallback,
		Timeout:         sshConnectTimeout,
	}
	if ciphers := mi.CipherList(); len(ciphers) > 0 {
		config.Ciphers = ciphers
	}
	if keyExchanges := mi.KeyExchangeList(); len(keyExchanges) > 0 {
		config.KeyExchanges = keyExchanges
	}

	if mi.AuthMethod == int8(tagentity.AuthCertCiphertextTypePassword) {
		config.Auth = []ssh.AuthMethod{ssh.Password(mi.Password)}
	} else if mi.AuthMethod == int8(tagentity.AuthCertCiphertextTypePrivateKey) {
		var key ssh.Signer
		var err error

		if len(mi.Passphrase) > 0 {
			key, err = ssh.ParsePrivateKeyWithPassphrase([]byte(mi.Password), []byte(mi.Passphrase))
		} else {
			key, err = ssh.ParsePrivateKey([]byte(mi.Password))
		}
		if err != nil {
			return nil, err
		}
		config.Auth = []ssh.AuthMethod{ssh.PublicKeys(key)}
	}

	addr := fmt.Sprintf("%s:%d", mi.Ip, mi.Port)
	// 拨号地址用 JoinHostPort：IPv6 需要方括号；addr 仍作为 SSH hostname（与信任库 HostKeyAddr 同口径）
	dialAddr := net.JoinHostPort(mi.Ip, strconv.Itoa(mi.Port))

	// 一次建链只给一份总预算：拨通道 + SSH 握手串行共享，避免每段各超时导致实际等待翻倍
	deadline := time.Now().Add(sshConnectTimeout)
	var netConn net.Conn
	var err error
	switch {
	case jumpConn != nil:
		// 跳板通道本身的 Dial 同样没有 deadline，必须自己兜住（否则会挂住连接池创建锁）
		netConn, err = dialViaJump(jumpConn.client, dialAddr, time.Until(deadline))
	case mi.shouldUseProxy():
		netConn, err = mi.Proxy.DialContext(context.Background(), "tcp", dialAddr, time.Until(deadline))
	default:
		netConn, err = net.DialTimeout("tcp", dialAddr, time.Until(deadline))
	}
	if err != nil {
		return nil, err
	}

	client, err := handshakeWithTimeout(netConn, addr, config, time.Until(deadline))
	if err != nil {
		return nil, err
	}
	return &sshConn{client: client, netConn: netConn}, nil
}

// shouldUseProxy 仅直连目标机时使用出网代理：跳板链内部通道、以及已被隧道改写为
// 本地暴露地址（127.0.0.1:exposePort）的目标机都走隧道，代理不叠加。
func (mi *MachineInfo) shouldUseProxy() bool {
	return mi.Proxy != nil && !mi.UseSshTunnel()
}

// dialViaJump 在给定预算内打开跳板通道。
// ssh.Client.Dial 走 mux.OpenChannel，没有 deadline：跳板进程假死时 channel open 会永久等待，
// 而本函数位于连接池创建锁内，必须自己兜底。超时后回收迟到的连接，避免连接与 goroutine 泄漏。
func dialViaJump(jumpClient *ssh.Client, addr string, timeout time.Duration) (net.Conn, error) {
	if timeout <= 0 {
		timeout = sshConnectTimeout
	}
	type dialResult struct {
		conn net.Conn
		err  error
	}
	done := make(chan dialResult, 1)
	gox.Go(func() {
		conn, err := jumpClient.Dial("tcp", addr)
		done <- dialResult{conn: conn, err: err}
	}, func(panicErr error) {
		done <- dialResult{err: panicErr}
	})

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-done:
		return r.conn, r.err
	case <-timer.C:
		// channel open 无法主动取消；等它返回后立即关闭
		gox.Go(func() {
			r := <-done
			if r.conn != nil {
				closeQuietly(r.conn)
			}
		})
		return nil, errorx.NewBizf("jump host dial %s timed out after %s", addr, timeout)
	}
}

// handshakeWithTimeout 在限定时间内完成 SSH 握手。
//
// 为什么不能只靠 ClientConfig.Timeout：x/crypto/ssh 的 Dial 只用它做 TCP dial，
// 握手阶段不受约束；而连接池的 factory 是在创建锁内执行的，一次挂起的握手会把
// 终端、计划任务、状态采集全部堵在同一把锁上。超时后关闭底层连接即可让仍在阻塞的
// NewClientConn 立即以 IO 错误退出，等待方不会泄漏。
func handshakeWithTimeout(netConn net.Conn, addr string, config *ssh.ClientConfig, timeout time.Duration) (*ssh.Client, error) {
	if timeout <= 0 {
		timeout = config.Timeout
	}
	if timeout <= 0 {
		timeout = sshConnectTimeout
	}

	type handshakeResult struct {
		conn  ssh.Conn
		chans <-chan ssh.NewChannel
		reqs  <-chan *ssh.Request
		err   error
	}
	done := make(chan handshakeResult, 1)
	gox.Go(func() {
		conn, chans, reqs, err := ssh.NewClientConn(netConn, addr, config)
		done <- handshakeResult{conn: conn, chans: chans, reqs: reqs, err: err}
	}, func(panicErr error) {
		done <- handshakeResult{err: panicErr}
	})

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-done:
		if r.err != nil {
			closeQuietly(netConn)
			return nil, r.err
		}
		return ssh.NewClient(r.conn, r.chans, r.reqs), nil
	case <-timer.C:
		// 关闭底层连接打断仍在进行的握手，避免 goroutine 与连接泄漏
		closeQuietly(netConn)
		<-done
		return nil, errorx.NewBizf("ssh handshake with %s timed out after %s", addr, timeout)
	}
}

// closeQuietly 关闭底层连接：失败只记日志，不覆盖调用方正在返回的握手错误
func closeQuietly(conn net.Conn) {
	if err := conn.Close(); err != nil {
		logx.Debugf("close ssh connection failed: %v", err)
	}
}

// 连接
func (mi *MachineInfo) Conn(ctx context.Context) (*Cli, error) {
	logx.Infof("the machine[%s] is connecting: %s:%d", mi.Name, mi.Ip, mi.Port)

	// 如果使用了ssh隧道，则修改机器ip port为暴露的ip port
	err := mi.IfUseSshTunnelChangeIpPort(ctx, false)
	if err != nil {
		return nil, errorx.NewBizf("ssh tunnel connection failed: %s", err.Error())
	}

	cli := &Cli{Info: mi}
	sshConn, err := mi.GetSshConn(nil)
	if err != nil {
		CloseSshTunnel(mi)
		return nil, err
	}
	cli.sshConn = sshConn
	return cli, nil
}

// 如果使用了ssh隧道，则修改机器ip port为暴露的ip port
func (mi *MachineInfo) IfUseSshTunnelChangeIpPort(ctx context.Context, out bool) error {
	if !mi.UseSshTunnel() {
		return nil
	}

	mi.RemoteAddr = mi.GetRemoteAddr()

	stm := mi.SshTunnelMachine
	sshTunnelMachine, err := GetSshTunnelMachineByCode(ctx, stm.Code, stm.Fingerprint, func(context.Context) (*MachineInfo, error) {
		return stm, nil
	})
	if err != nil {
		return err
	}
	exposeIp, exposePort, err := sshTunnelMachine.OpenSshTunnelByCode(mi.RemoteAddr)
	if err != nil {
		return err
	}

	// 是否获取局域网的本地IP
	if out {
		exposeIp = netx.GetOutBoundIP()
	}

	// 修改机器ip地址
	mi.Ip = exposeIp
	mi.Port = exposePort
	return nil
}
