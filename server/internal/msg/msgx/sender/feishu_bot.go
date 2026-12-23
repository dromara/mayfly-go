package sender

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"mayfly-go/internal/msg/msgx"

	"github.com/spf13/cast"
)

type feishuBotMsgReq struct {
	MsgType string `json:"msg_type"`
	Content struct {
		Text string `json:"text"`
	} `json:"content"`
	Timestamp string `json:"timestamp"`
	Sign      string `json:"sign"`
}

// FeishuBotSender 发送飞书机器人消息
type FeishuBotSender struct{}

var _ msgx.MsgSender = FeishuBotSender{}

func (f FeishuBotSender) Send(ctx context.Context, channel *msgx.Channel, msg *msgx.Msg) error {
	// https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot
	msgReq := feishuBotMsgReq{
		MsgType: "text",
	}

	// 使用 receiver 参数替换消息内容中可能存在的接收人信息；无指定用户时 @all
	content, err := resolveBotContent(msg, mentionReceiver(msg.Receivers, "feishuUserId", `<at user_id="%s"></at>`, `<at user_id="all"></at>`))
	if err != nil {
		return err
	}
	msgReq.Content.Text = content

	if secret := channel.Extra.GetStr(msgx.ExtraKeySecret); secret != "" {
		timestamp := time.Now().Unix()
		sign, err := f.sign(secret, timestamp)
		if err != nil {
			return err
		}
		msgReq.Sign = sign
		msgReq.Timestamp = cast.ToString(timestamp)
	}

	return postBotWebhook(channel.URL, msgReq)
}

func (e FeishuBotSender) sign(secret string, timestamp int64) (string, error) {
	//timestamp + key 做sha256, 再进行base64 encode
	stringToSign := fmt.Sprintf("%v", timestamp) + "\n" + secret
	var data []byte
	h := hmac.New(sha256.New, []byte(stringToSign))
	_, err := h.Write(data)
	if err != nil {
		return "", err
	}
	signature := base64.StdEncoding.EncodeToString(h.Sum(nil))
	return signature, nil
}
