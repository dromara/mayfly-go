package sender

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"mayfly-go/internal/msg/msgx"
)

func TestWithReceiverDoesNotMutateParams(t *testing.T) {
	params := map[string]any{"title": "t"}
	resolved := withReceiver(params, "@13800000000")

	if _, ok := params[msgx.ReceiverKey]; ok {
		t.Fatal("withReceiver 不应改写调用方传入的 Params")
	}
	if got := resolved[msgx.ReceiverKey]; got != "@13800000000" {
		t.Fatalf("resolved receiver = %v, want @13800000000", got)
	}
	if resolved["title"] != "t" {
		t.Fatalf("resolved 丢失了原有参数: %v", resolved)
	}
}

// 同一消息会被并发分发到多个渠道。共享的 msg.Params 不得被任一渠道改写，
// 否则飞书/企微会读到钉钉清零后的 receiver（@all 丢失），并发写还会直接触发
// fatal error: concurrent map writes —— 本用例配合 -race 运行。
func TestBotSendersConcurrentSharedMsg(t *testing.T) {
	feishuCh := make(chan map[string]any, 64)
	qywxCh := make(chan map[string]any, 64)
	dingCh := make(chan map[string]any, 64)

	newServer := func(ch chan<- map[string]any, resp string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read body: %v", err)
				return
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("decode body: %v", err)
				return
			}
			ch <- body
			_, _ = w.Write([]byte(resp))
		}))
	}

	feishuSrv := newServer(feishuCh, `{"code":0,"msg":"ok"}`)
	defer feishuSrv.Close()
	qywxSrv := newServer(qywxCh, `{"errcode":0,"errmsg":"ok"}`)
	defer qywxSrv.Close()
	dingSrv := newServer(dingCh, `{"errcode":0,"errmsg":"ok"}`)
	defer dingSrv.Close()

	ctx := context.Background()
	channels := []*msgx.Channel{
		{Type: msgx.ChannelTypeFeishuBot, URL: feishuSrv.URL, Extra: map[string]any{"secret": "s"}},
		{Type: msgx.ChannelTypeQywxBot, URL: qywxSrv.URL},
		// 钉钉加签后的 URL 直接在 query 后追加 &timestamp=&sign=，因此必须已带 query
		{Type: msgx.ChannelTypeDingBot, URL: dingSrv.URL + "/robot?access_token=t", Extra: map[string]any{"secret": "s"}},
	}
	senders := []msgx.MsgSender{FeishuBotSender{}, QywxBotSender{}, DingBotSender{}}

	const rounds = 20
	for i := 0; i < rounds; i++ {
		// 模拟 msgTmplAppImpl.SendMsg 共享同一个 msg 并发发往多渠道（无接收人，走 fallback）
		msg := &msgx.Msg{
			Title:   "T",
			Type:    msgx.MsgTypeText,
			Content: "{{.receiver}}E2E:{{.title}}",
			Params:  map[string]any{"title": "T"},
		}

		var wg sync.WaitGroup
		for idx := range channels {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if err := senders[idx].Send(ctx, channels[idx], msg); err != nil {
					t.Errorf("channel %s send: %v", channels[idx].Type, err)
				}
			}(idx)
		}
		wg.Wait()

		if _, ok := msg.Params[msgx.ReceiverKey]; ok {
			t.Fatal("渠道发送后共享的 msg.Params 被改写")
		}

		feishuText := textContent(t, <-feishuCh, "content")
		if !strings.HasPrefix(feishuText, `<at user_id="all"></at>`) || !strings.HasSuffix(feishuText, "E2E:T") {
			t.Fatalf("飞书内容被污染: %q", feishuText)
		}

		qywxText := textContent(t, <-qywxCh, "text")
		if qywxText != "E2E:T" {
			t.Fatalf("企微内容被污染: %q", qywxText)
		}

		dingBody := <-dingCh
		dingText := textContent(t, dingBody, "text")
		if dingText != "E2E:T" {
			t.Fatalf("钉钉内容被污染: %q", dingText)
		}
		if at, ok := dingBody["at"].(map[string]any); !ok || at["isAtAll"] != true {
			t.Fatalf("钉钉无手机号时应 @all: %v", dingBody["at"])
		}
	}
}

func textContent(t *testing.T, body map[string]any, key string) string {
	t.Helper()
	section, ok := body[key].(map[string]any)
	if !ok {
		t.Fatalf("body 缺少 %s 字段: %v", key, body)
	}
	if key == "content" {
		text, _ := section["text"].(string)
		return text
	}
	text, _ := section["content"].(string)
	return text
}
