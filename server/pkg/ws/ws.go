package ws

import (
	"net/http"

	"github.com/gorilla/websocket"
)

var Upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024 * 1024 * 10,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

var Manager = NewClientManager() // 管理者

func init() {
	go Manager.Start()
}

// 添加ws客户端
//
// readHandler 必须在 Read() 启动读协程之前装配：读协程读取 ReadMsgHandler 没有任何同步，
// 后置赋值属于数据竞争，且装配之前到达的首帧会被静默丢弃。
func AddClient(userId UserId, clientId string, conn *websocket.Conn, readHandler ...ReadMsgHandlerFunc) *Client {
	if len(clientId) == 0 {
		return nil
	}
	cli := NewClient(userId, clientId, conn)
	if len(readHandler) > 0 && readHandler[0] != nil {
		cli.WithReadHandlerFunc(readHandler[0])
	}
	cli.Read()
	Manager.AddClient(cli)
	return cli
}

func CloseClient(uid UserId) {
	Manager.CloseByUid(uid)
}

// 对指定用户发送json类型消息
func SendJsonMsg(userId UserId, clientId string, msg any) {
	Manager.SendJsonMsg(userId, clientId, msg)
}
