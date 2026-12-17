package mcm

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ws "github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// TestTerminalSessionCommandInterceptionE2E 端到端验证命令拦截与命令留痕。
//
// 走真实 SSH + 真实 WebSocket 会话（只用本机临时端口，不依赖外部机器）：
//   - 命中黑名单的命令不得转发给远端 —— 远端 shell 一个字节都收不到，
//     这是「命令根本没被执行」的唯一可信证据
//   - 粘贴形态（命令与回车在同一个数据包）同样必须被拦：旧实现整包放行，
//     粘贴多行与前端一次性下发的初始命令因此完全绕过治理
//   - 被拦截的命令必须留在命令记录里（被拦截标记 + 原因）
func TestTerminalSessionCommandInterceptionE2E(t *testing.T) {
	received := make(chan []byte, 32)
	sshAddr, _ := startCharsetSSHServer(t, []byte("root@host:~# "), received, true, nil)

	sshClient, err := ssh.Dial("tcp", sshAddr, &ssh.ClientConfig{
		User:            "intercept-test",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatalf("连接测试 SSH 服务失败: %v", err)
	}
	defer func() { _ = sshClient.Close() }()
	cli := &Cli{sshConn: &sshConn{client: sshClient}, Info: new(MachineInfo)}

	filtered := make(chan string, 16)
	var session *TerminalSession
	sessionDone := make(chan struct{})
	wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&ws.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		s, err := NewTerminalSession(&CreateTerminalSessionParam{
			SessionId: "intercept-e2e",
			Cli:       cli,
			WsConn:    conn,
			Rows:      24,
			Cols:      80,
			LogCmd:    true,
			CmdFilterFuncs: []CmdFilterFunc{func(cmd string) (string, error) {
				filtered <- cmd
				if strings.Contains(cmd, "rm -rf") {
					return "", errors.New("blocked by policy")
				}
				return "", nil
			}},
		})
		if err != nil {
			return
		}
		session = s
		s.Start()
		close(sessionDone)
	}))
	defer wsServer.Close()

	conn, _, err := ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(wsServer.URL, "http"), nil)
	if err != nil {
		t.Fatalf("连接测试 WebSocket 失败: %v", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatalf("设置读取超时失败: %v", err)
	}

	// 1) 粘贴形态：命令与回车在同一个数据包（旧实现整包放行）
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|rm -rf /tmp/probe\r")); err != nil {
		t.Fatalf("发送粘贴命令失败: %v", err)
	}
	select {
	case cmd := <-filtered:
		if cmd != "rm -rf /tmp/probe" {
			t.Fatalf("判定文本=%q, want %q", cmd, "rm -rf /tmp/probe")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("粘贴的命令没有进入拦截判定")
	}

	// 2) 终端上必须能看到拦截提示与命令原文
	var out strings.Builder
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "blocked by policy") {
		if time.Now().After(deadline) {
			t.Fatalf("终端未收到拦截提示: %q", out.String())
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取终端输出失败: %v", err)
		}
		out.Write(data)
	}
	if !strings.Contains(out.String(), "rm -rf /tmp/probe") {
		t.Fatalf("拦截提示必须带上命令原文: %q", out.String())
	}

	// 3) 被拦截的命令不得出现在远端（远端不得收到命令本体；
	//    会话会补发一个 EOT 中断信号，这是设计行为：用于取消远端已缓存的半截命令）
	var blockedForwarded []byte
	collectDeadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(collectDeadline) {
		select {
		case chunk := <-received:
			blockedForwarded = append(blockedForwarded, chunk...)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if strings.Contains(string(blockedForwarded), "rm -rf") {
		t.Fatalf("被拦截的命令被转发给了远端: %q", string(blockedForwarded))
	}

	// 4) 正常命令必须照常转发（证明上一条否定断言不是「通道根本没通」）
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|ls -la\r")); err != nil {
		t.Fatalf("发送正常命令失败: %v", err)
	}
	var forwarded []byte
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for !strings.Contains(string(forwarded), "ls -la") {
		select {
		case chunk := <-received:
			forwarded = append(forwarded, chunk...)
		case <-timer.C:
			t.Fatalf("正常命令没有转发给远端: %q", string(forwarded))
		}
	}

	// 5) 命令记录：被拦截的命令必须留痕（带拦截标记与原因），执行的命令也在
	_ = conn.Close()
	select {
	case <-sessionDone:
	case <-time.After(5 * time.Second):
		t.Fatal("终端会话没有正常结束")
	}
	cmds := session.GetExecCmds()
	if len(cmds) != 2 {
		t.Fatalf("命令记录条数=%d, want 2 (%v)", len(cmds), cmds)
	}
	if cmds[0].Cmd != "rm -rf /tmp/probe" || !cmds[0].Blocked || cmds[0].Reason == "" {
		t.Fatalf("被拦截的命令记录不正确: %+v", cmds[0])
	}
	if cmds[1].Cmd != "ls -la" || cmds[1].Blocked {
		t.Fatalf("已执行命令记录不正确: %+v", cmds[1])
	}
}
