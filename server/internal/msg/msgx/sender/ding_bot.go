package sender

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mayfly-go/internal/msg/msgx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
)

type dingBotMsgReq struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
	Markdown struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	} `json:"markdown"`
	At struct {
		// AtUserIds []string `json:"atUserIds"`
		AtMobiles []string `json:"atMobiles"`
		IsAtAll   bool     `json:"isAtAll"`
	} `json:"at"`
}

// DingBotSender 钉钉机器人消息发送
type DingBotSender struct{}

var _ msgx.MsgSender = DingBotSender{}

func (d DingBotSender) Send(ctx context.Context, channel *msgx.Channel, msg *msgx.Msg) error {
	// https://open.dingtalk.com/document/robots/custom-robot-access#title-72m-8ag-pqw
	msgReq := dingBotMsgReq{}

	receiver := collx.ArrayMapFilter(msg.Receivers, func(a msgx.Receiver) (string, bool) {
		return a.Mobile, a.Mobile != ""
	})

	var receiverText string
	if len(receiver) > 0 {
		msgReq.At.AtMobiles = receiver
		// 替换文本中的receiver，使用@mobile用于@指定用户
		receiverText = strings.Join(collx.ArrayMap(receiver, func(a string) string { return "@" + a }), "")
	} else {
		msgReq.At.IsAtAll = true
	}

	content, err := stringx.TemplateResolve(msg.Content, withReceiver(msg.Params, receiverText))
	if err != nil {
		return err
	}

	if msg.Type == msgx.MsgTypeMarkdown {
		msgReq.MsgType = "markdown"
		msgReq.Markdown.Title = msg.Title
		msgReq.Markdown.Text = content
	} else {
		msgReq.MsgType = "text"
		msgReq.Text.Content = content
	}

	timestamp := time.Now().UnixMilli()
	sign, err := d.sign(channel.Extra.GetStr(msgx.ExtraKeySecret), timestamp)
	if err != nil {
		return err
	}

	return postBotWebhook(fmt.Sprintf("%s&timestamp=%d&sign=%s", channel.URL, timestamp, sign), msgReq)
}

func (d DingBotSender) sign(secret string, timestamp int64) (string, error) {
	// https://open.dingtalk.com/document/robots/customize-robot-security-settings
	// timestamp + key -> sha256 -> URL encode
	stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
	h := hmac.New(sha256.New, []byte(secret))
	_, err := h.Write([]byte(stringToSign))
	if err != nil {
		return "", err
	}
	signature := base64.StdEncoding.EncodeToString(h.Sum(nil))
	signature = url.QueryEscape(signature)
	return signature, nil
}
