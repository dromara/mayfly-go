package sender

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"mayfly-go/internal/msg/msgx"
	"mayfly-go/pkg/httpx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
)

// botWebhookResp 机器人 Webhook 的统一响应形状：飞书用 code/msg，钉钉与企业微信用 errcode/errmsg。
type botWebhookResp struct {
	Code    int    `json:"code"`
	Message string `json:"msg"`
	ErrCode int    `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}

// err 非零业务码转错误文案。
func (r botWebhookResp) err() error {
	code, message := r.Code, r.Message
	if code == 0 {
		code, message = r.ErrCode, r.ErrMsg
	}
	if code != 0 {
		return errors.New(message)
	}
	return nil
}

// withReceiver 复制一份消息参数并写入 receiver，不改动调用方共享的 Params。
// 同一消息会并发分发到多个渠道（见 msgTmplAppImpl.SendMsg），各渠道的 receiver 文本
// 互不相同：直接改写共享 map 会让后写的渠道污染先读的渠道（如飞书读到钉钉清零后的
// receiver，@all 占位丢失），并发写还会触发 fatal error: concurrent map writes。
func withReceiver(params map[string]any, receiver string) map[string]any {
	resolved := make(map[string]any, len(params)+1)
	maps.Copy(resolved, params)
	resolved[msgx.ReceiverKey] = receiver
	return resolved
}

// resolveBotContent 将接收人占位符替换为 receiver 文本后渲染消息模板。
func resolveBotContent(msg *msgx.Msg, receiver string) (string, error) {
	return stringx.TemplateResolve(msg.Content, withReceiver(msg.Params, receiver))
}

// postBotWebhook 向机器人 Webhook POST 消息体，并按统一响应形状判断业务失败。
func postBotWebhook(url string, body any) error {
	var res botWebhookResp
	if err := httpx.NewReq(url).PostObj(body).BodyTo(&res); err != nil {
		return err
	}
	return res.err()
}

// mentionReceiver 将接收人 Extra 中指定 key 的用户ID按 format 组装为 @ 文本；
// 无可用用户时返回 fallback（飞书/企微机器人共用）。
func mentionReceiver(receivers []msgx.Receiver, extraKey, format, fallback string) string {
	if len(receivers) > 0 {
		if to := collx.ArrayMapFilter(receivers, func(a msgx.Receiver) (string, bool) {
			if uid := a.Extra.GetStr(extraKey); uid != "" {
				return fmt.Sprintf(format, uid), true
			}
			return "", false
		}); len(to) > 0 {
			return strings.Join(to, "")
		}
	}
	return fallback
}
