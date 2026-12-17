package mcm

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	ws "github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// TestTerminalSessionCharsetRoundTrip 走真实 SSH + WebSocket 会话，验证 GBK 输出解码与输入编码。
// 只使用本机临时端口，不依赖外部机器或 sshd。
func TestTerminalSessionCharsetRoundTrip(t *testing.T) {
	charset, err := resolveTerminalCharset("gbk")
	if err != nil {
		t.Fatalf("解析字符集失败: %v", err)
	}
	encodedOutput, err := charset.Encoding.NewEncoder().Bytes([]byte("root@charset:~# 中文"))
	if err != nil {
		t.Fatalf("编码 SSH 输出失败: %v", err)
	}
	received := make(chan []byte, 8)
	sshAddr, envRequests := startCharsetSSHServer(t, encodedOutput, received, true, nil)

	sshClient, err := ssh.Dial("tcp", sshAddr, &ssh.ClientConfig{
		User:            "charset-test",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatalf("连接测试 SSH 服务失败: %v", err)
	}
	defer func() { _ = sshClient.Close() }()
	cli := &Cli{sshConn: &sshConn{client: sshClient}, Info: new(MachineInfo)}

	sessionErr := make(chan error, 1)
	filteredCommands := make(chan string, 1)
	var recorderBuf bytes.Buffer
	recorder := NewRecorder(&recorderBuf)
	wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&ws.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			sessionErr <- err
			return
		}
		defer func() { _ = conn.Close() }()
		session, err := NewTerminalSession(&CreateTerminalSessionParam{
			SessionId: "charset-round-trip",
			Cli:       cli,
			WsConn:    conn,
			Rows:      24,
			Cols:      80,
			Charset:   "gbk",
			Recorder:  recorder,
			LogCmd:    true,
			CmdFilterFuncs: []CmdFilterFunc{func(cmd string) (string, error) {
				filteredCommands <- cmd
				return "", nil
			}},
		})
		if err != nil {
			sessionErr <- err
			return
		}
		defer session.Stop()
		session.Start()
	}))
	defer wsServer.Close()

	conn, _, err := ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(wsServer.URL, "http"), nil)
	if err != nil {
		t.Fatalf("连接测试 WebSocket 失败: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("设置读取超时失败: %v", err)
	}

	decoded := false
	for !decoded {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取终端输出失败: %v", err)
		}
		decoded = strings.Contains(string(data), "中文")
	}
	if !decoded {
		t.Fatal("未收到解码后的中文终端输出")
	}

	select {
	case env := <-envRequests:
		if env != "LANG=zh_CN.GBK" {
			t.Fatalf("SSH locale 请求=%q, want LANG=zh_CN.GBK", env)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未观察到 LANG 设置请求")
	}

	if err := conn.WriteMessage(ws.TextMessage, []byte("2|中文")); err != nil {
		t.Fatalf("发送终端输入失败: %v", err)
	}
	if err := conn.WriteMessage(ws.TextMessage, []byte("2|\r")); err != nil {
		t.Fatalf("发送终端回车失败: %v", err)
	}
	select {
	case command := <-filteredCommands:
		if !utf8.ValidString(command) || !strings.Contains(command, "中文") {
			t.Fatalf("命令策略应收到编码前 Unicode 原文，实际=%q", command)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("命令策略未收到输入")
	}
	want := []byte{0xd6, 0xd0, 0xce, 0xc4, '\r'}
	got := make([]byte, 0, len(want))
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for len(got) < len(want) {
		select {
		case chunk := <-received:
			got = append(got, chunk...)
		case <-timer.C:
			t.Fatalf("SSH 未收到完整 GBK 输入: got=%x want=%x", got, want)
		}
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("SSH 输入=%x, want %x", got, want)
	}

	// 录像与命令审计必须保存解码后的 UTF-8，不能落 GBK 原始字节
	deadline := time.Now().Add(5 * time.Second)
	for {
		recorder.Lock()
		recorded := recorderBuf.String()
		recorder.Unlock()
		if strings.Contains(recorded, "中文") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("录像未记录 UTF-8 中文输出: %q", recorded)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// startCharsetSSHServer 启动测试用 SSH 服务。
// responder 非 nil 时，每次收到客户端输入都会回调一次，其返回值作为响应写回客户端
func startCharsetSSHServer(t *testing.T, output []byte, received chan<- []byte, rejectEnv bool, responder func(input []byte) []byte) (string, <-chan string) {
	t.Helper()
	hostKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成 SSH 主机密钥失败: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatalf("创建 SSH 签名器失败: %v", err)
	}
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(signer)
	envRequests := make(chan string, 1)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听测试 SSH 端口失败: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveCharsetSSHConn(conn, serverConfig, output, received, envRequests, rejectEnv, responder)
		}
	}()
	return listener.Addr().String(), envRequests
}

func serveCharsetSSHConn(conn net.Conn, config *ssh.ServerConfig, output []byte, received chan<- []byte, envRequests chan<- string, rejectEnv bool, responder func(input []byte) []byte) {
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
				switch request.Type {
				case "env":
					var env struct {
						Name  string
						Value string
					}
					if err := ssh.Unmarshal(request.Payload, &env); err != nil {
						_ = request.Reply(false, nil)
						continue
					}
					envRequests <- env.Name + "=" + env.Value
					_ = request.Reply(!rejectEnv, nil)
				case "pty-req", "window-change":
					_ = request.Reply(true, nil)
				case "shell":
					if err := request.Reply(true, nil); err != nil {
						return
					}
					if _, err := channel.Write(output); err != nil {
						return
					}
					buf := make([]byte, 64)
					for {
						n, err := channel.Read(buf)
						if n > 0 {
							chunk := append([]byte(nil), buf[:n]...)
							received <- chunk
							if responder != nil {
								if resp := responder(chunk); len(resp) > 0 {
									if _, werr := channel.Write(resp); werr != nil {
										return
									}
								}
							}
						}
						if err != nil {
							return
						}
					}
				default:
					_ = request.Reply(false, nil)
				}
			}
		}()
	}
}
