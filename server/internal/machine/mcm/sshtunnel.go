package mcm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
	"mayfly-go/pkg/utils/collx"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

type SshTunnelAble interface {
	// GetSshTunnelMachineCode 获取 ssh 隧道机器资源 code（统一资源模型口径）
	GetSshTunnelMachineCode() string

	// 获取ssh隧道的远程地址
	GetRemoteAddr() string
}

var (
	tunnelPoolGroup = pool.NewPoolGroup[*SshTunnelMachine]()
)

// TunnelPoolKey 隧道池键：机器 code + 连接配置指纹（名称/备注/自定义属性变化不换指纹）
func TunnelPoolKey(machineCode, fingerprint string) string {
	return fmt.Sprintf("machine-tunnel-%s-%s", machineCode, fingerprint)
}

// GetSshTunnelMachineByCode 按机器 code 获取 ssh 隧道机器（统一资源模型口径：隧道机器以 code 标识）。
//
// 池键为 machine-tunnel-<code>-<fingerprint>：机器连接配置或凭证变化时指纹变化，新请求不会命中旧池；
// 机器保存/删除后的回收由 CloseSshTunnelMachineByCode 按前缀完成。
// getMachine 必须使用回调入参 ctx（本次取连接方的请求上下文），不能在调用方闭包里捕获外层 ctx：
// 隧道池会按 key 长期复用建池时的工厂，首个请求结束后旧 ctx 被取消，后续重试会以 context canceled 封死
func GetSshTunnelMachineByCode(ctx context.Context, machineCode, fingerprint string, getMachine func(ctx context.Context) (*MachineInfo, error)) (*SshTunnelMachine, error) {
	if machineCode == "" {
		return nil, errors.New("ssh tunnel machine code is empty")
	}
	key := TunnelPoolKey(machineCode, fingerprint)
	pool, err := tunnelPoolGroup.GetCachePool(key, func(ctx context.Context) (*SshTunnelMachine, error) {
		mi, err := getMachine(ctx)
		if err != nil {
			return nil, err
		}
		return buildSshTunnelMachine(mi, machineCode)
	}, pool.WithIdleTimeout[*SshTunnelMachine](0), pool.WithHealthCheckInterval[*SshTunnelMachine](1*time.Minute))
	if err != nil {
		return nil, err
	}
	return pool.Get(ctx)
}

// CloseSshTunnelMachineByCode 回收机器全部指纹对应的隧道池（机器配置变更/删除后调用）
func CloseSshTunnelMachineByCode(machineCode string) int {
	if machineCode == "" {
		return 0
	}
	return tunnelPoolGroup.CloseByPrefix(fmt.Sprintf("machine-tunnel-%s-", machineCode))
}

// buildSshTunnelMachine 按机器信息（含隧道跳板链）逐跳建链并组装隧道机器
func buildSshTunnelMachine(mi *MachineInfo, machineCode string) (*SshTunnelMachine, error) {
	if mi == nil {
		return nil, errors.New("error get machine info")
	}
	logx.Infof("ssh tunnel machine - connect to machine for the first time - [%s][%s:%d]", machineCode, mi.Ip, mi.Port)

	var conns []*sshConn
	// 任何一跳建链失败都要回收前面已建好的跳：这条链未进入池，没有其他回收路径
	buildOK := false
	defer func() {
		if buildOK {
			return
		}
		for i := len(conns) - 1; i >= 0; i-- {
			_ = conns[i].Close()
		}
	}()

	// 收集所有机器信息（从内到外）
	var machines []*MachineInfo
	for mi != nil {
		machines = append(machines, mi)
		mi = mi.SshTunnelMachine
	}

	// 从最外层跳板机开始，逐层向内建立连接
	var prev *sshConn
	for i := len(machines) - 1; i >= 0; i-- {
		conn, err := machines[i].GetSshConn(prev)
		if err != nil {
			return nil, err
		}
		conns = append(conns, conn)
		prev = conn
	}

	buildOK = true
	return &SshTunnelMachine{conns: conns, machineCode: machineCode, tunnels: map[string]*Tunnel{}}, nil
}

// CloseSshTunnel 关闭 ssh 隧道（隐式隧道适配：以「机器 code/远程地址」为 key）
func CloseSshTunnel(sshTunnelAble SshTunnelAble) {
	machineCode := sshTunnelAble.GetSshTunnelMachineCode()
	remoteAddr := sshTunnelAble.GetRemoteAddr()
	if machineCode == "" || remoteAddr == "" {
		return
	}
	CloseSshTunnelByCode(machineCode, remoteAddr)
}

// ssh隧道机器
type SshTunnelMachine struct {
	machineCode string
	conns       []*sshConn         // ssh客户端，可能跳转多个
	tunnels     map[string]*Tunnel // 隧道id -> 隧道
	closed      atomic.Bool

	// mutex 只保护 conns/tunnels 的读写，绝不在持锁期间做网络 IO：
	// 关闭一条半死的 ssh 连接可能耗时数秒，持锁关闭会把所有拨号与释放一起堵住
	mutex sync.RWMutex
}

/******************* pool.Conn impl *******************/

func (stm *SshTunnelMachine) Ping() error {
	// 必须带回复等待：链路半开时 keepalive 不返回，而本方法由池健康检查调用
	return stm.lastConn().ping()
}

// Close 关闭ssh隧道机器及其所有隧道
func (stm *SshTunnelMachine) Close() error {
	stm.mutex.Lock()
	tunnels := stm.tunnels
	conns := stm.conns
	stm.tunnels = map[string]*Tunnel{}
	stm.conns = nil
	alreadyClosed := stm.closed.Swap(true)
	stm.mutex.Unlock()

	if alreadyClosed {
		return nil
	}

	// 以下全是 IO，必须在锁外做
	for id, tunnel := range tunnels {
		if tunnel == nil {
			continue
		}
		tunnel.Close()
		logx.Infof("ssh tunnel machine - close tunnel: %s", id)
	}

	if len(conns) > 0 {
		logx.Infof("ssh tunnel machine [%s] is not in use, close tunnel...", stm.machineCode)
	}
	// 多跳收尾共享同一份预算：各跳各用默认值会按跳数相乘，顶破外层整池关闭超时
	deadline := time.Now().Add(pool.ConnCloseTimeout)
	for _, conn := range conns {
		if err := conn.closeWithin(time.Until(deadline)); err != nil {
			logx.Errorf("ssh tunnel machine [%s] close failed: %s", stm.machineCode, err.Error())
		}
	}

	return nil
}

// GetClient 获取ssh客户端
func (stm *SshTunnelMachine) GetClient() *ssh.Client {
	stm.mutex.RLock()
	defer stm.mutex.RUnlock()
	return stm.lastClientLocked()
}

// lastClientLocked 返回最后一跳（即直连目标的那一跳）的 ssh 客户端，调用方需持有锁
func (stm *SshTunnelMachine) lastClientLocked() *ssh.Client {
	if len(stm.conns) == 0 {
		return nil
	}
	return stm.conns[len(stm.conns)-1].client
}

// lastConn 返回最后一跳的连接句柄，用于有界 keepalive
func (stm *SshTunnelMachine) lastConn() *sshConn {
	stm.mutex.RLock()
	defer stm.mutex.RUnlock()
	if len(stm.conns) == 0 {
		return nil
	}
	return stm.conns[len(stm.conns)-1]
}

// OpenSshTunnelByCode 在指定机器 code 的隧道上打开（或复用）隐式隧道，返回本地暴露的 ip 与端口。
//
// 与 OpenSshTunnel 的区别：不依赖机器数字 id，隧道键以机器 code 为身份（统一资源模型口径），
// 关闭时用 CloseSshTunnelByCode 按 (machineCode, remoteAddr) 精确释放引用计数。
func (stm *SshTunnelMachine) OpenSshTunnelByCode(remoteAddr string) (exposedIp string, exposedPort int, err error) {
	if remoteAddr == "" {
		return "", 0, errors.New("ssh tunnel remote addr is empty")
	}
	tunnel, err := stm.openTunnel(buildTunnelKey(stm.identity(), remoteAddr), "127.0.0.1:0", remoteAddr)
	if err != nil {
		return "", 0, err
	}
	return tunnel.LocalHost, tunnel.LocalPort, nil
}

// CloseSshTunnelByCode 关闭指定机器 code 下的隐式隧道引用。
//
// 机器隧道池按 (code, fingerprint) 组键，指纹变化后旧池仍在池组中；
// 这里按前缀遍历该机器全部指纹池，命中隧道键即释放一次引用（与 OpenSshTunnelByCode 对称）。
func CloseSshTunnelByCode(machineCode, remoteAddr string) {
	if machineCode == "" || remoteAddr == "" {
		return
	}
	key := buildTunnelKey(machineCode, remoteAddr)
	prefix := fmt.Sprintf("machine-tunnel-%s-", machineCode)
	for _, poolKey := range tunnelPoolGroup.Keys() {
		if !strings.HasPrefix(poolKey, prefix) {
			continue
		}
		sshTunnelMachinePool, ok := tunnelPoolGroup.Get(poolKey)
		if !ok {
			continue
		}
		// 关闭路径上绝不新建连接
		ctx, cancel := context.WithTimeout(context.Background(), pool.ConnCloseTimeout)
		sshTunnelMachine, err := sshTunnelMachinePool.Get(ctx, pool.WithGetNoNewConn())
		cancel()
		if err != nil {
			continue
		}
		sshTunnelMachine.closeTunnel(key)
	}
}

// OpenSshTunnel 打开ssh隧道，返回暴露的ip和端口。
// 隐式隧道适配：以「机器id/远程地址」为 key，本地监听 127.0.0.1
func (stm *SshTunnelMachine) OpenSshTunnel(sshTunnelAble SshTunnelAble) (exposedIp string, exposedPort int, err error) {
	remoteAddr := sshTunnelAble.GetRemoteAddr()
	tunnel, err := stm.openTunnel(buildTunnelKey(stm.identity(), remoteAddr), "127.0.0.1:0", remoteAddr)
	if err != nil {
		return "", 0, err
	}
	return tunnel.LocalHost, tunnel.LocalPort, nil
}

// openTunnel 打开（或复用）指定 key 的隧道，返回该隧道。
//
// 这是隧道管理的唯一核心入口：key 契约由调用方定义（隐式隧道用 buildTunnelKey），
// 引用计数按 key 独立维护；未来新增转发形态（动态 SOCKS、远程转发等）只需增加适配，
// 不改本方法与 tunnels 的契约。
//
//   - key    隧道唯一标识（同 key 复用同一隧道，引用计数加一）
//   - localAddr 本地监听地址 host:port，port 为 0 时自动分配空闲端口
//   - remoteAddr 经隧道转发的远程目标地址 ip:port
func (stm *SshTunnelMachine) openTunnel(key, localAddr, remoteAddr string) (*Tunnel, error) {
	stm.mutex.Lock()
	defer stm.mutex.Unlock()

	if stm.closed.Load() {
		return nil, errors.New("ssh tunnel machine is closed")
	}

	tunnel := stm.tunnels[key]
	// 已存在且未关闭的隧道直接复用；已关闭但仍留在表中的条目丢弃后重建，
	// 否则会拿到监听器已关闭的隧道（如外部直接调用 Release 后的残留条目）
	if tunnel != nil {
		if !tunnel.Closed.Load() {
			tunnel.refCount.Add(1)
			logx.Debugf("ssh tunnel [%s] exist, refCount: %v, localConns: %d, localAddr: %s:%d", key, tunnel.refCount.Load(), tunnel.localConns.Len(), tunnel.LocalHost, tunnel.LocalPort)
			return tunnel, nil
		}
		delete(stm.tunnels, key)
	}

	sshClient := stm.lastClientLocked()
	if sshClient == nil {
		return nil, errors.New("ssh tunnel machine has no available ssh client")
	}

	tunnel, err := newTunnel(stm, key, sshClient, localAddr, remoteAddr)
	if err != nil {
		return nil, err
	}
	stm.tunnels[key] = tunnel
	return tunnel, nil
}

// closeTunnel 释放指定 key 的隧道引用，引用归零关闭后从隧道表中移除
func (stm *SshTunnelMachine) closeTunnel(key string) {
	stm.mutex.Lock()
	defer stm.mutex.Unlock()

	t := stm.tunnels[key]
	if t == nil {
		return
	}
	t.Release()
	if t.Closed.Load() {
		logx.Infof("ssh tunnel machine - delete tunnel: %s", key)
		delete(stm.tunnels, key)
	}
}

// releaseIfUnused 供 janitor 回收无引用隧道：在锁内复核引用计数与表内归属后
// 关闭并移除，避免与并发 openTunnel 的引用 +1 竞态，也避免已关闭隧道残留在表中
// 被后续 openTunnel 复用。
func (stm *SshTunnelMachine) releaseIfUnused(key string, tunnel *Tunnel) {
	stm.mutex.Lock()
	defer stm.mutex.Unlock()

	if stm.tunnels[key] != tunnel || !tunnel.shouldClose() {
		return
	}
	delete(stm.tunnels, key)
	tunnel.Close()
	logx.Infof("ssh tunnel machine - delete tunnel: %s", key)
}

// GetDialConn 获取通过ssh隧道连接远程地址的连接
func (stm *SshTunnelMachine) GetDialConn(network string, addr string) (net.Conn, error) {
	client := stm.GetClient()
	if client == nil {
		return nil, errors.New("ssh tunnel machine is closed")
	}
	return client.Dial(network, addr)
}

type Tunnel struct {
	Id string // 唯一标识

	LocalHost  string // 本地监听地址
	LocalPort  int    // 本地端口
	RemoteAddr string // 远程连接地址

	refCount atomic.Int64 // 引用计数
	Closed   atomic.Bool  // 是否已关闭

	// owner 所属隧道机器（nil 表示独立创建，无表项需要维护）
	owner *SshTunnelMachine

	localListener net.Listener
	localConns    collx.SM[net.Conn, any] // net.Conn -> struct{}
}

// 创建一个隧道，localAddr 为本地监听地址 host:port（port 为 0 时自动分配空闲端口）
func NewTunnel(id string, sshClient *ssh.Client, localAddr, remoteAddr string) (*Tunnel, error) {
	return newTunnel(nil, id, sshClient, localAddr, remoteAddr)
}

// newTunnel 创建隧道并绑定所属隧道机器（owner 可为 nil），便于 janitor 在锁内同步清理表项。
func newTunnel(owner *SshTunnelMachine, id string, sshClient *ssh.Client, localAddr, remoteAddr string) (*Tunnel, error) {
	localListener, err := net.Listen("tcp", localAddr)
	if err != nil {
		return nil, err
	}
	// 从监听器反取实际监听地址：port 为 0 时此处才能拿到系统分配的端口
	listenAddr, ok := localListener.Addr().(*net.TCPAddr)
	if !ok {
		localListener.Close()
		return nil, errors.New("failed to parse the local listening address")
	}

	tunnel := &Tunnel{
		Id:            id,
		LocalHost:     listenAddr.IP.String(),
		LocalPort:     listenAddr.Port,
		RemoteAddr:    remoteAddr,
		owner:         owner,
		localListener: localListener,
	}
	tunnel.refCount.Store(1)

	gox.Go(func() {
		tunnel.Start(sshClient)
	})
	gox.Go(tunnel.startJanitor)

	logx.Infof("ssh tunnel [%s] new -> localAddr: %s", tunnel.Id, listenAddr.String())
	return tunnel, nil
}

// Start 启动隧道
func (t *Tunnel) Start(sshClient *ssh.Client) {
	localAddr := fmt.Sprintf("%s:%d", t.LocalHost, t.LocalPort)
	for {
		localConn, err := t.localListener.Accept()
		if err != nil {
			if t.Closed.Load() {
				return
			}
			logx.Errorf("ssh tunnel [%s] - localListner accept error: %v", t.Id, err)
			continue
		}
		t.localConns.Store(localConn, struct{}{})
		logx.Debugf("ssh tunnel [%s] - add local conn %v", t.Id, localConn.RemoteAddr().String())

		gox.Go(func() {
			defer func() {
				localConn.Close()
				t.localConns.Delete(localConn)
				logx.Debugf("ssh tunnel [%s] - localConn close, localConns: %d", t.Id, t.localConns.Len())
			}()

			logx.Debugf("ssh tunnel [%s] - waiting for client access %v", t.Id, localAddr)
			logx.Debugf("ssh tunnel [%s] - connecting to remote address %v ...", t.Id, t.RemoteAddr)

			remote, err := sshClient.Dial("tcp", t.RemoteAddr)
			if err != nil {
				return
			}
			defer remote.Close()

			// 使用 channel 同步双向 copy
			done := make(chan struct{}, 2)

			// 本地 -> 远程
			gox.Go(func() {
				if _, copyErr := io.Copy(remote, localConn); copyErr != nil {
					logx.Debugf("ssh tunnel [%s] - copy local to remote ended: %v", t.Id, copyErr)
				}
				done <- struct{}{}
			})

			// 远程 -> 本地
			gox.Go(func() {
				if _, copyErr := io.Copy(localConn, remote); copyErr != nil {
					logx.Debugf("ssh tunnel [%s] - copy remote to local ended: %v", t.Id, copyErr)
				}
				done <- struct{}{}
			})

			// 等待任意一端结束
			<-done
		})
	}
}

// Release 释放隧道引用计数
func (t *Tunnel) Release() {
	t.refCount.Add(-1)
	logx.Debugf("ssh tunnel [%s] release, refCount: %v, localConns: %d", t.Id, t.refCount.Load(), t.localConns.Len())
	if t.shouldClose() {
		t.Close()
	}
}

// Close 关闭隧道
func (t *Tunnel) Close() {
	if t.Closed.Swap(true) {
		return
	}
	logx.Infof("ssh tunnel [%s] - closed", t.Id)

	_ = t.localListener.Close()
	t.localConns.Range(func(conn net.Conn, _ any) bool {
		conn.Close()
		return true
	})
}

// startJanitor 定时检查隧道是否需要关闭
func (t *Tunnel) startJanitor() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		if t.Closed.Load() {
			return
		}

		if t.shouldClose() {
			if t.owner != nil {
				t.owner.releaseIfUnused(t.Id, t)
			} else {
				t.Close()
			}
			return
		}
	}
}

// shouldClose 检查是否需要关闭
func (t *Tunnel) shouldClose() bool {
	return t.refCount.Load() <= 0
}

func buildTunnelKey(machineKey, remoteAddr string) string {
	return fmt.Sprintf("%s/%s", machineKey, remoteAddr)
}

// identity 隧道键前缀：机器资源 code
func (stm *SshTunnelMachine) identity() string {
	return stm.machineCode
}
