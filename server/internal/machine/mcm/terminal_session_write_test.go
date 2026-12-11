package mcm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ws "github.com/gorilla/websocket"
)

// TestTerminalSessionSerializesWebsocketWrites 输出协程与输入错误/提醒协程必须串行写同一连接。
// gorilla/websocket 并发写会 panic 并中断终端输出，因此用真实连接并发写入验证互斥生效。
func TestTerminalSessionSerializesWebsocketWrites(t *testing.T) {
	serverConnCh := make(chan *ws.Conn, 1)
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&ws.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		serverConnCh <- conn
		<-done
	}))
	defer server.Close()
	defer close(done)

	clientConn, _, err := ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("连接测试 WebSocket 失败: %v", err)
	}
	defer func() { _ = clientConn.Close() }()
	serverConn := <-serverConnCh
	session := &TerminalSession{wsConn: serverConn}

	const writes = 20
	errCh := make(chan error, writes)
	var wg sync.WaitGroup
	for i := 0; i < writes; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if err := session.WriteToWs(fmt.Sprintf("msg-%d", index)); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("并发写入失败: %v", err)
	}

	if err := clientConn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("设置读取超时失败: %v", err)
	}
	seen := make(map[string]bool, writes)
	for i := 0; i < writes; i++ {
		_, data, err := clientConn.ReadMessage()
		if err != nil {
			t.Fatalf("读取第 %d 条消息失败: %v", i+1, err)
		}
		seen[string(data)] = true
	}
	if len(seen) != writes {
		t.Fatalf("收到 %d 条不同消息, want %d", len(seen), writes)
	}
}
