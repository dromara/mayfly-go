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

// TestTerminalSessionFullScreenProgramE2E 端到端验证全屏程序（vim/less/top…）里的输入处理。
//
// 全屏程序运行期间，键盘输入属于该程序而不是 shell：
//   - 这些输入不是 shell 命令，不能按命令黑名单判定，
//     否则用户编辑一个含危险命令的脚本时会莫名其妙被拦下
//   - 也不能进命令执行记录，否则记录里全是编辑器按键
//   - 但输入必须照常转发给远端，否则编辑器用不了
//
// 退出全屏程序（远端切回主屏幕）后，shell 命令恢复判定与留痕
func TestTerminalSessionFullScreenProgramE2E(t *testing.T) {
	received := make(chan []byte, 64)
	// 模拟远端：执行 vim 时切到备用屏幕，退出时切回主屏幕（实测 vim/less 均如此）
	responder := func(input []byte) []byte {
		switch {
		case strings.Contains(string(input), "vim"):
			return []byte("\x1b[?1049h\x1b[2J\x1b[1;1H")
		case strings.Contains(string(input), ":q"):
			return []byte("\x1b[?1049l")
		}
		return nil
	}
	sshAddr, _ := startCharsetSSHServer(t, []byte("root@host:~# "), received, true, responder)

	sshClient, err := ssh.Dial("tcp", sshAddr, &ssh.ClientConfig{
		User:            "editor-test",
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
			SessionId: "editor-e2e",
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
	if err := conn.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatalf("设置读取超时失败: %v", err)
	}

	// 1) 执行 vim：这条是 shell 命令，正常判定与留痕；远端切到备用屏幕后进入全屏模式
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|vim\r")); err != nil {
		t.Fatalf("发送 vim 命令失败: %v", err)
	}
	select {
	case cmd := <-filtered:
		if cmd != "vim" {
			t.Fatalf("判定文本=%q, want %q", cmd, "vim")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("启动 vim 的命令没有进入判定")
	}
	waitForWsOutput(t, conn, "1049h")

	// 2) 在 vim 里输入一行含危险命令的脚本文本：
	//    不得进入判定、不得被拦、不得进记录，但必须转发给远端
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|rm -rf /tmp/x\r")); err != nil {
		t.Fatalf("发送编辑器输入失败: %v", err)
	}
	select {
	case cmd := <-filtered:
		t.Fatalf("全屏程序里的输入不应进入命令判定: %q", cmd)
	case <-time.After(500 * time.Millisecond):
	}
	if !waitRemoteContains(received, "rm -rf /tmp/x", 3*time.Second) {
		t.Fatal("全屏程序里的输入没有转发给远端")
	}

	// 3) 退出 vim：远端切回主屏幕，shell 命令恢复判定
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|:q\r")); err != nil {
		t.Fatalf("发送退出 vim 指令失败: %v", err)
	}
	waitForWsOutput(t, conn, "1049l")
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|ls -la\r")); err != nil {
		t.Fatalf("发送 shell 命令失败: %v", err)
	}
	select {
	case cmd := <-filtered:
		if cmd != "ls -la" {
			t.Fatalf("判定文本=%q, want %q", cmd, "ls -la")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("退出全屏程序后，shell 命令没有进入判定")
	}

	// 3.1) 编辑器里的 shell 转义必须照常判定：
	//     黑名单管住了命令行却管不住 ":!cmd"，就等于留了绕行口子
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|vim\r")); err != nil {
		t.Fatalf("再次启动 vim 失败: %v", err)
	}
	select {
	case cmd := <-filtered:
		if cmd != "vim" {
			t.Fatalf("判定文本=%q, want %q", cmd, "vim")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("启动 vim 的命令没有进入判定")
	}
	waitForWsOutput(t, conn, "1049h")
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|:!rm -rf /tmp/escape\r")); err != nil {
		t.Fatalf("发送编辑器 shell 转义失败: %v", err)
	}
	select {
	case cmd := <-filtered:
		if cmd != "rm -rf /tmp/escape" {
			t.Fatalf("shell 转义的判定文本=%q, want %q", cmd, "rm -rf /tmp/escape")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("编辑器里的 shell 转义没有进入判定")
	}
	// 转义命令不得转发给远端
	if waitRemoteContains(received, "rm -rf /tmp/escape", 500*time.Millisecond) {
		t.Fatal("编辑器里的 shell 转义被转发给了远端")
	}

	// 4) 命令记录：只有 shell 命令与 shell 转义，
	//    全屏程序里的普通输入不污染记录
	_ = conn.Close()
	select {
	case <-sessionDone:
	case <-time.After(5 * time.Second):
		t.Fatal("终端会话没有正常结束")
	}
	cmds := session.GetExecCmds()
	if len(cmds) != 4 {
		t.Fatalf("命令记录条数=%d, want 4 (%v)", len(cmds), cmds)
	}
	if cmds[0].Cmd != "vim" {
		t.Fatalf("首条命令记录=%q, want %q", cmds[0].Cmd, "vim")
	}
	if cmds[1].Cmd != "ls -la" {
		t.Fatalf("第二条命令记录=%q, want %q", cmds[1].Cmd, "ls -la")
	}
	if cmds[3].Cmd != "rm -rf /tmp/escape" {
		t.Fatalf("第四条命令记录=%q, want %q", cmds[3].Cmd, "rm -rf /tmp/escape")
	}
	for _, c := range cmds {
		if strings.Contains(c.Cmd, "rm -rf /tmp/x") {
			t.Fatalf("全屏程序里的普通输入不应进命令记录: %+v", c)
		}
	}
}

// waitForWsOutput 等待 WebSocket 输出中出现指定片段
func waitForWsOutput(t *testing.T, conn *ws.Conn, want string) {
	t.Helper()
	var out strings.Builder
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("终端输出未出现 %q: %q", want, out.String())
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取终端输出失败: %v", err)
		}
		out.Write(data)
	}
}

// waitRemoteContains 等待远端收到包含指定片段的输入
func waitRemoteContains(received chan []byte, want string, timeout time.Duration) bool {
	var buf []byte
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case chunk := <-received:
			buf = append(buf, chunk...)
			if strings.Contains(string(buf), want) {
				return true
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	return false
}
