package mcm

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"

	"github.com/spf13/cast"

	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/text/encoding"
	"golang.org/x/text/transform"
)

const (
	MsgTypeResize = 1
	MsgTypeData   = 2
	MsgTypePing   = 3

	MsgSplit = "|"
)

type TerminalSession struct {
	ID       string
	wsConn   *websocket.Conn
	terminal *Terminal
	handler  *TerminalHandler
	recorder *Recorder
	ctx      context.Context
	cancel   context.CancelFunc
	dataChan chan string
	tick     *time.Ticker
	stdout   io.Reader
	encoder  *encoding.Encoder
	writeMu  sync.Mutex

	// 命令记录增量落库：命令一被记录就投递全量快照，
	// 由单独一个 goroutine 串行落库（既不阻塞终端输入，也保证落库顺序）
	cmdRecordCh     chan []*ExecutedCmd
	cmdRecordDone   chan struct{}
	cmdRecordMu     sync.Mutex
	cmdRecordClosed bool
	onCmdRecorded   func(cmds []*ExecutedCmd)
	stopOnce        sync.Once
}

type CreateTerminalSessionParam struct {
	SessionId      string
	Cli            *Cli
	WsConn         *websocket.Conn
	Rows           int
	Cols           int
	Charset        string
	Recorder       *Recorder
	LogCmd         bool            // 是否记录命令
	CmdFilterFuncs []CmdFilterFunc // 命令过滤器
	Lang           string          // 提示文案使用的语言

	// OnCmdRecorded 命令记录变更回调（每次记录或拦截都会触发，回调参数为全量命令快照）。
	// 用于把命令记录增量落库：进程异常退出时，已执行的命令不能丢
	OnCmdRecorded func(cmds []*ExecutedCmd)
}

func NewTerminalSession(param *CreateTerminalSessionParam) (*TerminalSession, error) {
	sessionId, rows, cols := param.SessionId, param.Rows, param.Cols
	// 尺寸兜底：pty 与终端模拟器都按这个尺寸工作，尺寸为 0 会让屏幕渲染不出任何内容，
	// 命令回显也就永远提取不出来
	if rows <= 0 {
		rows = 32
	}
	if cols <= 0 {
		cols = 80
	}
	cli, ws, recorder := param.Cli, param.WsConn, param.Recorder

	charset, err := resolveTerminalCharset(param.Charset)
	if err != nil {
		return nil, err
	}

	terminal, err := NewTerminal(cli)
	if err != nil {
		return nil, err
	}
	// 尽量让远端 shell 也输出所选locale；OpenSSH 常通过 AcceptEnv 限制环境变量，
	// 因此设置失败不阻断连接，客户端仍会按所选字符集进行流式解码。
	if charset.locale != "" {
		if err := terminal.SetEnv("LANG", charset.locale); err != nil {
			logx.Debugf("set ssh terminal locale failed: %v", err)
		}
	}
	err = terminal.RequestPty("xterm-256color", rows, cols)
	if err != nil {
		if closeErr := terminal.Close(); closeErr != nil {
			logx.Warnf("close ssh terminal after pty request failed: %v", closeErr)
		}
		return nil, err
	}
	err = terminal.Shell()
	if err != nil {
		if closeErr := terminal.Close(); closeErr != nil {
			logx.Warnf("close ssh terminal after shell start failed: %v", closeErr)
		}
		return nil, err
	}

	if recorder != nil {
		recorder.WriteHeader(rows-3, cols)
	}

	var handler *TerminalHandler
	// 记录命令或者存在命令过滤器时，则创建对应的终端处理器
	if param.LogCmd || param.CmdFilterFuncs != nil {
		// 模拟器尺寸必须与 pty 一致：pty 在真实宽度处折行，
		// 尺寸不符时长命令会被拆成多行，屏幕最后一行只剩命令尾部
		handler = &TerminalHandler{
			Parser:  NewParser(cols, rows),
			Filters: param.CmdFilterFuncs,
			Lang:    param.Lang,
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	tick := time.NewTicker(time.Millisecond * time.Duration(60))
	ts := &TerminalSession{
		ID:            sessionId,
		wsConn:        ws,
		terminal:      terminal,
		handler:       handler,
		recorder:      recorder,
		ctx:           ctx,
		cancel:        cancel,
		dataChan:      make(chan string),
		tick:          tick,
		stdout:        transform.NewReader(terminal, charset.Encoding.NewDecoder()),
		encoder:       charset.Encoding.NewEncoder(),
		cmdRecordCh:   make(chan []*ExecutedCmd, 64),
		cmdRecordDone: make(chan struct{}),
		onCmdRecorded: param.OnCmdRecorded,
	}
	if handler != nil {
		handler.OnCmdRecorded = ts.submitCmdRecord
	}

	// 清除终端内容
	ts.WriteToWs("\033[2J\033[3J\033[1;1H")
	return ts, nil
}

func (r *TerminalSession) Start() {
	gox.Go(func() {
		r.readFromTerminal()
	})
	gox.Go(func() {
		r.writeToWebsocket()
	})
	gox.Go(func() {
		r.flushCmdRecords()
	})
	r.receiveWsMsg()
}

func (r *TerminalSession) Stop() {
	r.stopOnce.Do(func() {
		logx.Debug("close machine ssh terminal session")
		r.tick.Stop()
		r.cancel()
		if r.terminal != nil {
			if err := r.terminal.Close(); err != nil {
				if err != io.EOF {
					logx.Errorf("failed to close the machine ssh terminal: %s", err.Error())
				}
			}
		}
	})
}

// submitCmdRecord 投递命令记录快照（非阻塞）。
//
// 每次投递携带的都是全量快照，丢一次中间态不影响最终结果，
// 因此宁可丢也不阻塞终端输入：落库慢不该拖慢用户敲命令
func (r *TerminalSession) submitCmdRecord(cmds []*ExecutedCmd) {
	r.cmdRecordMu.Lock()
	defer r.cmdRecordMu.Unlock()
	if r.cmdRecordClosed {
		return
	}
	select {
	case r.cmdRecordCh <- cmds:
	default:
	}
}

// flushCmdRecords 串行落库命令记录快照。
//
// 单独一个 goroutine：一是落库耗时不占用终端输入的 goroutine，
// 二是保证多次落库的先后顺序（乱序写会用旧快照覆盖新快照，命令记录就少了最后几条）
func (r *TerminalSession) flushCmdRecords() {
	defer close(r.cmdRecordDone)
	for {
		select {
		case <-r.ctx.Done():
			return
		case cmds, ok := <-r.cmdRecordCh:
			if !ok {
				return
			}
			if r.onCmdRecorded != nil {
				r.onCmdRecorded(cmds)
			}
		}
	}
}

// CloseCmdRecordSink 关闭命令记录落库通道并等待排空，随后执行 final。
//
// final 必须在增量落库排空后执行：最终记录是全量快照，
// 若与增量写并发，先前的旧快照会覆盖它，命令记录就少了最后几条
func (r *TerminalSession) CloseCmdRecordSink(final func() error) error {
	r.cmdRecordMu.Lock()
	if !r.cmdRecordClosed {
		r.cmdRecordClosed = true
		close(r.cmdRecordCh)
	}
	r.cmdRecordMu.Unlock()

	<-r.cmdRecordDone
	if final != nil {
		return final()
	}
	return nil
}

// 获取终端会话执行的所有命令
func (r *TerminalSession) GetExecCmds() []*ExecutedCmd {
	if r.handler != nil {
		return r.handler.ExecutedCmds
	}
	return []*ExecutedCmd{}
}

func (ts *TerminalSession) readFromTerminal() {
	buf := make([]byte, 4096)
	for {
		select {
		case <-ts.ctx.Done():
			return
		default:
			n, err := ts.stdout.Read(buf)
			if n > 0 {
				select {
				case ts.dataChan <- string(buf[:n]):
				case <-ts.ctx.Done():
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					logx.Error("the machine ssh terminal failed to read the message: ", err)
				}
				return
			}
		}
	}
}

func (ts *TerminalSession) writeToWebsocket() {
	var buf []byte
	for {
		select {
		case <-ts.ctx.Done():
			return
		case <-ts.tick.C:
			if len(buf) == 0 {
				continue
			}
			if ts.handler != nil {
				if err := ts.handler.HandleRead(buf); err != nil {
					logx.Errorf("handle terminal output failed: %v", err)
				}
			}

			s := string(buf)
			if err := ts.WriteToWs(s); err != nil {
				logx.Error("the machine ssh endpoint failed to send a message to the websocket: ", err)
				return
			}

			// 如果记录器存在，则记录操作回放信息
			ts.recordToCast(OutPutType, s)

			buf = []byte{}
		case data := <-ts.dataChan:
			buf = append(buf, data...)
		}
	}
}

type WsMsg struct {
	Type int    `json:"type"`
	Msg  string `json:"msg"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// receiveWsMsg 接收客户端ws发送过来的消息，并写入终端会话中。
func (ts *TerminalSession) receiveWsMsg() {
	for {
		select {
		case <-ts.ctx.Done():
			return
		default:
			// read websocket msg
			_, wsData, err := ts.wsConn.ReadMessage()
			if err != nil {
				logx.Debugf("the machine ssh terminal failed to read the websocket message: %s", err.Error())
				return
			}
			// 解析消息
			msgObj, err := ParseMsg(wsData)
			if err != nil {
				ts.WriteToWs(GetErrorContentRn("failed to parse the message content..."))
				logx.Error("machine ssh terminal message parsing failed: ", err)
				return
			}

			switch msgObj.Type {
			case MsgTypeResize:
				if msgObj.Cols > 0 && msgObj.Rows > 0 {
					if err := ts.terminal.WindowChange(msgObj.Rows, msgObj.Cols); err != nil {
						logx.Error("ssh pty change windows size failed")
					}
					// 同步终端模拟器尺寸：pty 已按新宽度折行，模拟器不同步时屏幕上的
					// 折行位置与真实终端不一致，长命令的提取会只剩片段
					if ts.handler != nil {
						ts.handler.Parser.SetSize(msgObj.Rows, msgObj.Cols)
					}
				}
			case MsgTypeData:
				data := []byte(msgObj.Msg)
				// 输入流先入录像：此前只录输出，回放里完全看不到用户敲了什么
				ts.recordToCast(InputType, msgObj.Msg)
				if ts.handler != nil {
					notice, handleErr := ts.handler.PreWriteHandle(data)
					if handleErr != nil {
						ts.WriteToWs(handleErr.Error())
						// 拦截提示也入录像：否则回放里只剩输入没有下文，
						// 看不出命令为何没执行
						ts.recordToCast(OutPutType, handleErr.Error())
						// 发送命令终止指令
						if _, err := ts.terminal.Write([]byte{EOT}); err != nil {
							logx.Debug("write terminal EOT failed:", err)
						}
						continue
					}
					// 不阻断的提示（如触发策略「仅提醒」命中）写回终端，命令照常执行
					if notice != "" {
						ts.WriteToWs(GetWarnContentRn(notice))
					}
				}

				encoded, err := ts.encoder.Bytes([]byte(msgObj.Msg))
				if err != nil {
					ts.WriteToWs(GetErrorContentRn(fmt.Sprintf("failed to encode terminal input: %s", err.Error())))
					if ts.handler != nil {
						ts.handler.resetPendingInput()
					}
					continue
				}
				_, err = ts.terminal.Write(encoded)
				if err != nil {
					logx.Errorf("failed to write data to the ssh terminal: %s", err)
					ts.WriteToWs(GetErrorContentRn(fmt.Sprintf("failed to write data to the ssh terminal: %s", err.Error())))
					// 远端没收到这些字节，shell 侧未完成的输入已作废：
					// 不清掉残留的逻辑命令/heredoc 状态，会拼到下一条命令上造成误判
					if ts.handler != nil {
						ts.handler.resetPendingInput()
					}
				}
			case MsgTypePing:
				_, err := ts.terminal.SshSession.SendRequest("ping", true, nil)
				if err != nil {
					ts.WriteToWs(GetErrorContentRn("the terminal connection has been disconnected..."))
					return
				}
			}
		}
	}
}

// WriteToWs 将消息写入websocket连接
func (ts *TerminalSession) WriteToWs(msg string) error {
	ts.writeMu.Lock()
	defer ts.writeMu.Unlock()
	return ts.wsConn.WriteMessage(websocket.TextMessage, []byte(msg))
}

// recordToCast 写入录像文件。
//
// 输入（"i"）与输出（"o"）都要记：只看输出看不出用户敲了什么，
// 只看输入看不出命令执行成没成，两者合起来才是完整的会话事实
func (ts *TerminalSession) recordToCast(rectype RecType, data string) {
	if ts.recorder == nil {
		return
	}
	ts.recorder.Lock()
	defer ts.recorder.Unlock()
	ts.recorder.WriteData(rectype, data)
}

// 解析消息
func ParseMsg(msg []byte) (*WsMsg, error) {
	// 消息格式为 msgType|msgContent， 如果msgType为resize则为msgType|rows|cols
	msgStr := string(msg)
	// 查找第一个 "|" 的位置
	index := strings.Index(msgStr, MsgSplit)
	if index == -1 {
		return nil, errorx.NewBiz("the message content does not conform to the specified rules")
	}

	// 获取消息类型, 提取第一个 "|" 之前的内容
	msgType := cmp.Or(cast.ToInt(msgStr[:index]), MsgTypePing)
	// 其余内容则为消息内容
	msgContent := msgStr[index+1:]

	wsMsg := &WsMsg{Type: msgType, Msg: msgContent}
	if msgType == MsgTypeResize {
		rowsAndCols := strings.Split(msgContent, MsgSplit)
		wsMsg.Rows = cmp.Or(cast.ToInt(rowsAndCols[0]), 80)
		// 缺第二段时不能越界取值（"1|80" 曾直接 panic 断掉整个会话），列宽兜底 80
		if len(rowsAndCols) > 1 {
			wsMsg.Cols = cmp.Or(cast.ToInt(rowsAndCols[1]), 80)
		} else {
			wsMsg.Cols = 80
		}
	}
	return wsMsg, nil
}
