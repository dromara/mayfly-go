package sender

import (
	"context"

	"mayfly-go/internal/msg/msgx"
)

type qywxBotMsgReq struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content             string   `json:"content"`
		MentionedMobileList []string `json:"mentioned_mobile_list"`
	} `json:"text"`
	Markdown struct {
		Content string `json:"content"`
	} `json:"markdown"`
}

// QywxBotSender 企业微信机器人消息发送
type QywxBotSender struct{}

var _ msgx.MsgSender = QywxBotSender{}

func (e QywxBotSender) Send(ctx context.Context, channel *msgx.Channel, msg *msgx.Msg) error {
	// https://developer.work.weixin.qq.com/document/path/91770
	msgReq := qywxBotMsgReq{}

	// 使用 receiver 参数替换消息内容中可能存在的接收人信息（<@userId> 用于 @ 指定用户）
	content, err := resolveBotContent(msg, mentionReceiver(msg.Receivers, "qywxUserId", "<@%s>", ""))
	if err != nil {
		return err
	}

	if msg.Type == msgx.MsgTypeMarkdown {
		msgReq.MsgType = "markdown"
		msgReq.Markdown.Content = content
	} else {
		msgReq.MsgType = "text"
		msgReq.Text.Content = content
	}

	return postBotWebhook(channel.URL, msgReq)
}
