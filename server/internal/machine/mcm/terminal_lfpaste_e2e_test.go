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

// TestTerminalSessionLFPasteE2E 走真实 SSH + WebSocket，验证 LF 结尾的多行粘贴：
//   - LF 与 CR 一样是行结束符（pty 行规程实测 bash 逐行执行），每一行都必须进入判定
//   - 安全的 LF 粘贴必须照常转发给远端（证明判定没有把正常输入吞掉）
//   - 含危险命令的 LF 粘贴整包被拦：包内所有命令都不转发，且全部留痕为拦截
//
// 这是 P1 关键 fail-open 的真机复验：旧实现忽略 LF，LF 粘贴完全不判定、不拦截、不留痕
func TestTerminalSessionLFPasteE2E(t *testing.T) {
	received := make(chan []byte, 64)
	sshAddr, _ := startCharsetSSHServer(t, []byte("root@host:~# "), received, true, nil)

	sshClient, err := ssh.Dial("tcp", sshAddr, &ssh.ClientConfig{
		User:            "lfpaste-test",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatalf("连接测试 SSH 服务失败: %v", err)
	}
	defer func() { _ = sshClient.Close() }()
	cli := &Cli{sshConn: &sshConn{client: sshClient}, Info: new(MachineInfo)}

	filtered := make(chan string, 32)
	var session *TerminalSession
	sessionDone := make(chan struct{})
	wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&ws.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		s, err := NewTerminalSession(&CreateTerminalSessionParam{
			SessionId: "lfpaste-e2e",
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

	// 阶段 A：安全的 LF 粘贴必须逐行判定并照常转发
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|ls\npwd\n")); err != nil {
		t.Fatalf("发送 LF 粘贴失败: %v", err)
	}
	wantJudged := []string{"ls", "pwd"}
	for _, want := range wantJudged {
		select {
		case cmd := <-filtered:
			if cmd != want {
				t.Fatalf("LF 粘贴判定文本=%q, want %q", cmd, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("LF 粘贴的 %q 没有进入判定", want)
		}
	}
	// 远端必须收到这两条命令（LF 保留）
	var forwarded []byte
	timer := time.NewTimer(5 * time.Second)
	for !strings.Contains(string(forwarded), "pwd") {
		select {
		case chunk := <-received:
			forwarded = append(forwarded, chunk...)
		case <-timer.C:
			t.Fatalf("安全 LF 粘贴没有转发给远端: %q", string(forwarded))
		}
	}
	timer.Stop()
	if !strings.Contains(string(forwarded), "ls") {
		t.Fatalf("远端未收到完整 LF 粘贴: %q", string(forwarded))
	}

	// 排空阶段 A 的远端字节，避免污染阶段 B 的否定断言
	drainDeadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(drainDeadline) {
		select {
		case <-received:
		case <-time.After(50 * time.Millisecond):
		}
	}

	// 阶段 B：含危险命令的 LF 粘贴整包被拦，包内所有命令都不转发
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|whoami\nrm -rf /tmp/x\n")); err != nil {
		t.Fatalf("发送危险 LF 粘贴失败: %v", err)
	}
	for _, want := range []string{"whoami", "rm -rf /tmp/x"} {
		select {
		case cmd := <-filtered:
			if cmd != want {
				t.Fatalf("危险 LF 粘贴判定文本=%q, want %q", cmd, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("危险 LF 粘贴的 %q 没有进入判定", want)
		}
	}
	// 整包被拦：远端不得收到包内任何命令本体（只可能收到 EOT 中断信号）
	var blockedForwarded []byte
	collectDeadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(collectDeadline) {
		select {
		case chunk := <-received:
			blockedForwarded = append(blockedForwarded, chunk...)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if strings.Contains(string(blockedForwarded), "whoami") || strings.Contains(string(blockedForwarded), "rm -rf") {
		t.Fatalf("被拦整包的命令被转发给了远端: %q", string(blockedForwarded))
	}

	// 命令记录：阶段 A 两条已执行，阶段 B 两条全部拦截（整包丢弃）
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
	if cmds[0].Cmd != "ls" || cmds[0].Blocked || cmds[1].Cmd != "pwd" || cmds[1].Blocked {
		t.Fatalf("安全 LF 粘贴应记为已执行: %+v %+v", cmds[0], cmds[1])
	}
	if cmds[2].Cmd != "whoami" || !cmds[2].Blocked || cmds[3].Cmd != "rm -rf /tmp/x" || !cmds[3].Blocked {
		t.Fatalf("危险 LF 粘贴整包都应记为拦截: %+v %+v", cmds[2], cmds[3])
	}
	if cmds[3].Reason != "blocked by policy" {
		t.Fatalf("被拦命令须记实际原因: %+v", cmds[3])
	}
}
