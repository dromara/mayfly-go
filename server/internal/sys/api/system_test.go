package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mayfly-go/pkg/ws"

	"github.com/gorilla/websocket"
)

// TestIsPingMsg 心跳探测消息的判定必须容忍字段增减与顺序变化
//
// 缺陷形态：早期实现用整串字面量比较 `string(data) == {"type":"ping"}`，
// 前端一旦给 ping 增加字段（如带上时间戳）或改变序列化顺序，判定就会静默失效：
// 心跳永远收不到 pong，前端每隔一段时间把健康连接误判为假连接并重连。
func TestIsPingMsg(t *testing.T) {
	cases := []struct {
		name string
		data string
		want bool
	}{
		{"前端心跳原样", `{"type":"ping"}`, true},
		{"增加字段", `{"type":"ping","ts":1795506849091}`, true},
		{"字段顺序不同", `{"ts":1,"type":"ping"}`, true},
		{"pong 不是 ping", `{"type":"pong"}`, false},
		{"业务消息", `{"category":"machineFileUploadProgress","params":{"uploadId":"u1"}}`, false},
		{"空对象", `{}`, false},
		{"非 JSON 文本", `ping`, false},
		{"空数据", ``, false},
	}

	for _, c := range cases {
		if got := isPingMsg([]byte(c.data)); got != c.want {
			t.Fatalf("%s: isPingMsg(%q) = %v, want %v", c.name, c.data, got, c.want)
		}
	}
}

// TestReplyPongOnPing 心跳闭环：客户端发 ping，服务端必须经 Manager 单写队列回 pong
//
// 这是假连接自救链路的最后一环：前端收不到 pong 就会把健康连接当成假连接并重连，
// 所以“读处理函数已装配 + 消息走单写队列”两件事必须真跑起来验证，不能只看单测解析结果。
func TestReplyPongOnPing(t *testing.T) {
	loginId := ws.UserId(9527)
	clientId := "pong-test-client"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := ws.Upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		ws.AddClient(loginId, clientId, conn, replyPongOnPing(loginId, clientId))
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("建立 ws 连接失败: %v", err)
	}
	defer conn.Close()
	defer ws.Manager.CloseByUid(loginId)

	// 新连接注册到 Manager 是异步的，注册完成前的 pong 会被丢弃；多发几次 ping 消除这个竞态
	for i := 0; i < 10; i++ {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"ping"}`)); err != nil {
			t.Fatalf("第 %d 次发送 ping 失败: %v", i+1, err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("1 秒内发满 10 次 ping 仍未收到 pong: %v", err)
	}
	if !strings.Contains(string(data), "pong") {
		t.Fatalf("期望收到 pong，实际: %s", data)
	}
}
