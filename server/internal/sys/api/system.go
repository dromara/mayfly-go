package api

import (
	"encoding/json"

	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/anyx"
	"mayfly-go/pkg/ws"

	"github.com/gorilla/websocket"
)

type System struct {
}

func (s *System) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", s.ConnectWs).NoRes(),
	}
	return req.NewConfs("sysmsg", reqs[:]...)
}

// isPingMsg 判断是否为前端的心跳探测消息
//
// 用结构化解析而非整串字面量比较：前端一旦给 ping 增加字段或调整序列化顺序，
// 字面量比较会静默失效，表现为心跳永远收不到 pong、每隔一段时间无谓断链重连。
func isPingMsg(data []byte) bool {
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return false
	}
	return probe.Type == "ping"
}

// 连接websocket
func (s *System) ConnectWs(rc *req.Ctx) {
	wsConn, err := ws.Upgrader.Upgrade(rc.GetWriter(), rc.GetRequest(), nil)
	defer func() {
		if err := recover(); err != nil {
			errInfo := anyx.ToString(err)
			logx.Errorf("websocket connect error: %s", errInfo)
			if wsConn != nil {
				wsConn.WriteMessage(websocket.TextMessage, []byte(errInfo))
				wsConn.Close()
			}
		}
	}()

	biz.ErrIsNil(err)
	clientId := rc.Query("clientId")
	biz.NotEmpty(clientId, "clientId cannot be empty")

	// 权限校验
	err = req.PermissionHandler(rc)
	biz.ErrIsNil(err, "sys-websocket connect without permission")

	// 登录账号信息
	la := rc.GetLoginAccount()
	loginId := ws.UserId(la.Id)
	ws.AddClient(loginId, clientId, wsConn, replyPongOnPing(loginId, clientId))
}

// replyPongOnPing 返回心跳处理函数：收到前端的 ping 时经 Manager 单写队列回 pong
//
// 前端用应用层 ping/pong 检测「连接对象仍为 OPEN、实际链路已失效」的假连接。
// 回复必须走 Manager 的单写队列：gorilla/websocket 不允许并发写同一连接，
// 在读协程里直接 WriteMessage 会与业务消息的写入竞争。
func replyPongOnPing(loginId ws.UserId, clientId string) ws.ReadMsgHandlerFunc {
	return func(data []byte) {
		if !isPingMsg(data) {
			return
		}
		ws.SendJsonMsg(loginId, clientId, map[string]string{"type": "pong"})
	}
}
