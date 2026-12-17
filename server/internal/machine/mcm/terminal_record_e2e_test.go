package mcm

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ws "github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// syncBuffer 线程安全的缓冲区：录像写入来自多个 goroutine，测试读取也要并发安全
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestTerminalSessionRecordAndCastE2E 端到端验证命令记录的增量回调与录像的输入流。
//
//   - 命令记录必须增量回调：命令一执行就通知落库，
//     会话没结束时回调就已发生（否则进程被杀会丢掉整段会话的命令记录）
//   - 录像必须记输入流：此前只录输出，回放里完全看不到用户敲了什么
//   - 拦截提示也要进录像：否则回放里只剩输入没有下文，看不出命令为何没执行
func TestTerminalSessionRecordAndCastE2E(t *testing.T) {
	received := make(chan []byte, 32)
	sshAddr, _ := startCharsetSSHServer(t, []byte("root@host:~# "), received, true, nil)

	sshClient, err := ssh.Dial("tcp", sshAddr, &ssh.ClientConfig{
		User:            "record-test",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatalf("连接测试 SSH 服务失败: %v", err)
	}
	defer func() { _ = sshClient.Close() }()
	cli := &Cli{sshConn: &sshConn{client: sshClient}, Info: new(MachineInfo)}

	castBuf := &syncBuffer{}
	recorder := NewRecorder(castBuf)

	var snapshotsMu sync.Mutex
	var snapshots [][]*ExecutedCmd

	var session *TerminalSession
	sessionDone := make(chan struct{})
	wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&ws.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		s, err := NewTerminalSession(&CreateTerminalSessionParam{
			SessionId: "record-e2e",
			Cli:       cli,
			WsConn:    conn,
			Rows:      24,
			Cols:      80,
			LogCmd:    true,
			Recorder:  recorder,
			CmdFilterFuncs: []CmdFilterFunc{func(cmd string) (string, error) {
				if strings.Contains(cmd, "rm -rf") {
					return "", &filterError{msg: "blocked by policy"}
				}
				return "", nil
			}},
			OnCmdRecorded: func(cmds []*ExecutedCmd) {
				snapshotsMu.Lock()
				defer snapshotsMu.Unlock()
				snapshots = append(snapshots, cmds)
			},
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

	// 1) 正常命令：增量回调在会话结束前就要发生
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|ls -la\r")); err != nil {
		t.Fatalf("发送命令失败: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshotsMu.Lock()
		got := len(snapshots)
		snapshotsMu.Unlock()
		if got > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("命令记录没有增量回调")
		}
		time.Sleep(20 * time.Millisecond)
	}
	snapshotsMu.Lock()
	first := snapshots[0]
	snapshotsMu.Unlock()
	if len(first) != 1 || first[0].Cmd != "ls -la" {
		t.Errorf("首个增量快照=%+v, want [ls -la]", first)
	}

	// 2) 被拦截的命令：同样要增量回调，并标记为已拦截
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|rm -rf /tmp/x\r")); err != nil {
		t.Fatalf("发送被拦截命令失败: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		snapshotsMu.Lock()
		got := len(snapshots)
		snapshotsMu.Unlock()
		if got >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("被拦截的命令没有增量回调")
		}
		time.Sleep(20 * time.Millisecond)
	}
	snapshotsMu.Lock()
	last := snapshots[len(snapshots)-1]
	snapshotsMu.Unlock()
	if len(last) != 2 || !last[1].Blocked || last[1].Reason == "" {
		t.Errorf("被拦截命令的快照不正确: %+v", last)
	}

	// 3) 录像必须含输入流（"i"）与输出（"o"），且拦截提示要进录像
	cast := castBuf.String()
	if !strings.Contains(cast, `"i"`) {
		t.Errorf("录像缺少输入流事件: %q", cast)
	}
	if !strings.Contains(cast, `"o"`) {
		t.Errorf("录像缺少输出事件: %q", cast)
	}
	if !strings.Contains(cast, "ls -la") {
		t.Errorf("录像的输入流应含命令原文: %q", cast)
	}
	if !strings.Contains(cast, "blocked by policy") {
		t.Errorf("录像应含拦截提示: %q", cast)
	}

	// 4) 会话结束：最终记录补齐结束时间与全部命令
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
	if cmds[0].Cmd != "ls -la" || cmds[0].Blocked {
		t.Errorf("已执行命令记录不正确: %+v", cmds[0])
	}
	if cmds[1].Cmd != "rm -rf /tmp/x" || !cmds[1].Blocked {
		t.Errorf("被拦截命令记录不正确: %+v", cmds[1])
	}
}
