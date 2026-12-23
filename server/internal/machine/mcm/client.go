package mcm

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"github.com/spf13/cast"
	"golang.org/x/crypto/ssh"
)

// ErrRunTimeout 命令执行超时。由 RunWithTimeout 在主动关闭会话后返回，
// 调用方可用 errors.Is 识别后将结果标记为超时而非普通失败
var ErrRunTimeout = errors.New("the command execution timed out")

// Cli 机器客户端
//
// Cli 会被多个使用方（终端、sftp、状态采集、批量执行）与池回收方并发持有，
// 所以 sshConn/sftpClient 必须经 mu 访问：关闭时两个字段会被摘空，裸读写是数据竞争
type Cli struct {
	Info *MachineInfo // 机器信息

	mu         sync.Mutex
	sshConn    *sshConn     // ssh连接（含底层网络连接，关闭时用于强制断开）
	sftpClient *sftp.Client // sftp客户端
}

// currentConn 返回当前 ssh 连接；已关闭时返回 nil
func (c *Cli) currentConn() *sshConn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sshConn
}

/******************* pool.Conn impl *******************/

func (c *Cli) Ping() error {
	return c.currentConn().ping()
}

// Close 关闭client并从缓存中移除，如果使用隧道则也关闭。
//
// 返回的错误只用于如实上报「没关干净」（超过关闭预算，底层资源仍被那次关闭持有）；
// 池回收路径会记录它并在下一轮健康检查重试
func (c *Cli) Close() error {
	m := c.Info
	logx.Debugf("close machine cli -> code=%s, name=%s, ip=%s", m.Code, m.Name, m.Ip)

	// 先把引用摘走：本方法可能在池回收路径上与其它协程并发触发，关闭后不得再被复用
	c.mu.Lock()
	sshConn := c.sshConn
	sftpClient := c.sftpClient
	c.sshConn = nil
	c.sftpClient = nil
	c.mu.Unlock()

	// 顺序有意为之：先给 sftp 一次优雅关闭的机会——它的 Close 会走 channel 层，
	// 向对端发 SSH_MSG_CHANNEL_CLOSE，跳板机的会话审计与子系统资源回收依赖它拿到干净结束；
	// 健康链路上这一步是毫秒级。对端静默时它内部的 wg.Wait 没有上界，
	// 由 pool.GracefulClose 的优雅窗口兜住（窗口过后强断底层，让阻塞的读写立即失败）。
	// 两个收尾的预算与错误语义统一收在池层，本模块只负责提供「怎么打断」
	// 关闭预算按一次 Cli.Close 共享：sftp 与 ssh 两段收尾合进同一份 ConnCloseTimeout，
	// 不把各段的默认预算相加——两段相加会顶破外层整池关闭超时，让回收被误报超时
	deadline := time.Now().Add(pool.ConnCloseTimeout)
	var closeErr error
	if sftpClient != nil {
		if err := pool.GracefulCloseWithin(time.Until(deadline), sshConn.forceDisconnect, sftpClient.Close); err != nil {
			closeErr = err
			logx.Errorf("close machine[%s] sftp client failed: %v", m.Code, err)
		}
	}
	// 到这一步 sftp 已收尾（或已强断）：再关 ssh 客户端，仍是「先优雅、再有界强断」
	if err := sshConn.closeWithin(time.Until(deadline)); err != nil {
		if closeErr == nil {
			closeErr = err
		}
		logx.Errorf("close machine[%s] ssh client failed: %v", m.Code, err)
	}

	CloseSshTunnel(m)

	return closeErr
}

// GetSftpCli 获取sftp client
func (c *Cli) GetSftpCli() (*sftp.Client, error) {
	c.mu.Lock()
	sshConn, sftpClient := c.sshConn, c.sftpClient
	c.mu.Unlock()
	if sshConn == nil {
		return nil, errorx.NewBiz("please connect to the machine client first")
	}
	if sftpClient != nil {
		return sftpClient, nil
	}

	// 建 sftp 客户端要握一次手，不在锁内做；并发首用时先落地的那条生效，另一条当场关掉
	created, serr := sftp.NewClient(sshConn.client)
	if serr != nil {
		return nil, errorx.NewBizf("failed to obtain the sftp client: %s", serr.Error())
	}

	c.mu.Lock()
	if c.sftpClient != nil {
		existing := c.sftpClient
		c.mu.Unlock()
		_ = pool.BoundedClose(created.Close)
		return existing, nil
	}
	if c.sshConn != sshConn {
		// 期间被关闭：这条 sftp 属于已废弃的连接
		c.mu.Unlock()
		_ = pool.BoundedClose(created.Close)
		return nil, errorx.NewBiz("please connect to the machine client first")
	}
	c.sftpClient = created
	c.mu.Unlock()

	return created, nil
}

// GetSession 获取session
func (c *Cli) GetSession() (*ssh.Session, error) {
	conn := c.currentConn()
	if conn == nil {
		return nil, errorx.NewBiz("please connect to the machine client first")
	}
	session, err := conn.client.NewSession()
	if err != nil {
		return nil, errorx.NewBizf("the acquisition session failed: %s, please try again later...", err.Error())
	}
	return session, nil
}

// 内建只读命令的单一真源：调用方前置 CheckMachineCmd 时必须传同一份命令文本，
// 否则策略按另一串文本判定会与实际执行漂移。
const (
	UsersShell  = "cat /etc/passwd"
	GroupsShell = "cat /etc/group"
)

// Run 执行shell
//   - shell shell脚本命令
//
// @return 返回执行成功或错误的消息
func (c *Cli) Run(shell string) (string, error) {
	session, err := c.GetSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	// 将可能存在的windows换行符替换为linux格式
	buf, err := session.CombinedOutput(strings.ReplaceAll(shell, "\r\n", "\n"))
	if err != nil {
		return string(buf), err
	}
	return string(buf), nil
}

// RunWithTimeout 在限时内执行shell，超时则主动关闭session。
//
// CombinedOutput 会阻塞在会话读上，外层 select 超时只会让调用方先返回而 session 永远泄漏，
// 因此超时时必须主动 Close 会话令阻塞读立即返回（Close 幂等，与 defer 的收尾并发安全）。
// 归 mcm 的通用能力，不与任何具体业务场景（如批量执行）耦合
func (c *Cli) RunWithTimeout(timeout time.Duration, shell string) (string, error) {
	session, err := c.GetSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	timedOut := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		close(timedOut)
		session.Close()
	})
	defer timer.Stop()

	// 将可能存在的windows换行符替换为linux格式
	buf, runErr := session.CombinedOutput(strings.ReplaceAll(shell, "\r\n", "\n"))
	// 超时触发的会话中断按超时错误上报，而非误导性的底层 EOF/reset
	select {
	case <-timedOut:
		return string(buf), ErrRunTimeout
	default:
	}
	if runErr != nil {
		return string(buf), runErr
	}
	return string(buf), nil
}

// RunWithContext 在上下文取消或超时时关闭底层 SSH 客户端，覆盖会话创建与命令执行全过程。
// 调用方应使用独立连接，避免取消影响共享连接池中的其它会话。
//
// 取消/超时是紧急路径，走 interrupt：优先断底层句柄，缺句柄时后台关客户端。
// 不走 pool.GracefulClose 是为了语义清晰且不赌 SDK 内部行为（当前 x/crypto 的 Close
// 会先关 socket 再等 kexLoop 退出，此处无需那层等待）
func (c *Cli) RunWithContext(ctx context.Context, timeout time.Duration, shell string) (string, error) {
	type runResult struct {
		output string
		err    error
	}
	done := make(chan runResult, 1)
	gox.Go(func() {
		session, err := c.GetSession()
		if err != nil {
			done <- runResult{err: err}
			return
		}
		defer session.Close()
		output, runErr := session.CombinedOutput(strings.ReplaceAll(shell, "\r\n", "\n"))
		done <- runResult{output: string(output), err: runErr}
	}, func(panicErr error) {
		done <- runResult{err: panicErr}
	})

	var timeoutC <-chan time.Time
	var timer *time.Timer
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		timeoutC = timer.C
	}

	select {
	case result := <-done:
		return result.output, result.err
	case <-ctx.Done():
		if conn := c.currentConn(); conn != nil {
			conn.interrupt()
		}
		select {
		case result := <-done:
			return result.output, ctx.Err()
		case <-time.After(2 * time.Second):
			return "", ctx.Err()
		}
	case <-timeoutC:
		if conn := c.currentConn(); conn != nil {
			conn.interrupt()
		}
		select {
		case result := <-done:
			return result.output, ErrRunTimeout
		case <-time.After(2 * time.Second):
			return "", ErrRunTimeout
		}
	}
}

// GetAllStats 获取机器的所有状态信息。
//
// 采集失败必须回 error，不能返一个空壳：调用方无法区分「采样成功且指标真是 0」与
// 「根本没采到」，带零值写进缓存后下游机器告警拿到 cpu/mem 全 0，只会静默漏报而不会报错
func (c *Cli) GetAllStats() (*Stats, error) {
	res, err := c.Run(StatsShell)
	if err != nil {
		return nil, err
	}

	stats := new(Stats)
	infos := strings.Split(res, "-----")
	if len(infos) < 8 {
		return nil, fmt.Errorf("machine [code=%s, name=%s] stats output unexpected: got %d segments, want >= 8", c.Info.Code, c.Info.Name, len(infos))
	}
	parsers := []struct {
		name  string
		parse func(string, *Stats) error
		info  string
	}{
		{"uptime", getUptime, infos[0]},
		{"hostname", getHostname, infos[1]},
		{"load", getLoad, infos[2]},
		{"meminfo", getMemInfo, infos[3]},
		{"fsinfo", getFSInfo, infos[4]},
		{"interfaces", getInterfaces, infos[5]},
		{"interfaceinfo", getInterfaceInfo, infos[6]},
		{"cpu", getCPU, infos[7]},
	}
	for _, parser := range parsers {
		if err := parser.parse(parser.info, stats); err != nil {
			return nil, fmt.Errorf("machine [code=%s, name=%s] parse stats %s failed: %w", c.Info.Code, c.Info.Name, parser.name, err)
		}
	}
	return stats, nil
}

// GetUsers 读取/etc/passwd，获取系统所有用户信息
func (c *Cli) GetUsers() ([]*UserInfo, error) {
	res, err := c.Run(UsersShell)
	if err != nil {
		return nil, err
	}
	var users []*UserInfo
	userLines := strings.Split(res, "\n")
	for _, userLine := range userLines {
		if userLine == "" {
			continue
		}
		fields := strings.Split(userLine, ":")
		if len(fields) < 7 {
			continue
		}
		user := &UserInfo{
			Username: fields[0],
			UID:      cast.ToUint32(fields[2]),
			GID:      cast.ToUint32(fields[3]),
			HomeDir:  fields[5],
			Shell:    fields[6],
		}
		users = append(users, user)
	}

	return users, nil
}

// GetGroups 读取/etc/group，获取系统所有组信息
func (c *Cli) GetGroups() ([]*GroupInfo, error) {
	res, err := c.Run(GroupsShell)
	if err != nil {
		return nil, err
	}

	var groups []*GroupInfo
	groupLines := strings.Split(res, "\n")
	for _, groupLine := range groupLines {
		if groupLine == "" {
			continue
		}
		fields := strings.Split(groupLine, ":")
		if len(fields) < 3 {
			continue
		}
		group := &GroupInfo{
			Groupname: fields[0],
			GID:       cast.ToUint32(fields[2]),
		}
		groups = append(groups, group)
	}

	return groups, nil
}
