package mcm

import (
	"bytes"
	"fmt"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/mcm/ansiterm"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/i18n"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// 命令过滤函数，若返回error，则不执行该命令
// CmdFilterFunc 命令前置校验。返回 error 表示禁止执行；
// 返回的 notice 是不阻断的提示（如触发策略的「仅提醒」命中），由终端会话写回页面
type CmdFilterFunc func(cmd string) (notice string, err error)

const (
	CR  = 0x0d // 单个字节 13 通常表示发送一个 CR（Carriage Return，回车）字符 \r
	EOT = 0x03 // 通过向标准输入发送单个字节 3 通常表示发送一个 EOT（End of Transmission）信号。EOT 是一种控制字符，在通信中用于指示数据传输的结束。发送 EOT 信号可以被用来终止当前的交互或数据传输
)

// echoWaitTimeout 等待终端回显出命令文本的上限。
//
// 终端回显要经过 pty 回传与刷新节拍；等待由输出事件（AppendOutData）唤醒，
// 不会主动轮询。超过上限仍读不到，就按「无法确认命令」拒绝执行 —— 判不出命令时放行等于没有拦截
const echoWaitTimeout = 300 * time.Millisecond

type ExecutedCmd struct {
	Cmd     string `json:"cmd"`     // 执行的命令
	Time    int64  `json:"time"`    // 执行时间戳
	Blocked bool   `json:"blocked"` // 是否被拦截（true 表示命令未执行）
	Reason  string `json:"reason"`  // 拦截原因（Blocked 为 true 时有值）
}

// TerminalHandler 终端处理器
type TerminalHandler struct {
	Filters      []CmdFilterFunc
	ExecutedCmds []*ExecutedCmd // 已执行的命令

	Parser *Parser

	// Lang 提示文案使用的语言。终端会话的请求上下文在会话期间仍可用，
	// 但把语言取出来单独存一份，避免会话生命周期与请求生命周期耦合
	Lang string

	editor             lineEditor     // 输入行解析器：还原用户这一行实际输入了什么
	logical            string         // 跨物理行拼接出的逻辑命令（反斜杠续行、未闭合引号、悬挂操作符）
	logicalEdited      bool           // 逻辑命令中含被 readline 编辑过的行
	logicalEditVersion uint64         // 逻辑命令中最近一次内容型编辑对应的终端输出版本
	heredocs           []heredocDelim // 待结束的 heredoc 定界符队列（正文行不判定、不留痕）

	// OnCmdRecorded 命令记录变更后的回调（每次记录或拦截都会触发）。
	// 用于把命令记录增量落库：进程异常退出时，已执行的命令不能丢
	OnCmdRecorded func(cmds []*ExecutedCmd)
}

// PreWriteHandle 写入数据至终端前的处理，可进行过滤等操作。
// 第二个返回值是需要写回终端但不阻断命令执行的提示（如触发策略的「仅提醒」命中）
//
// 输入按「行」处理，而不是按「数据包」处理：
// 一个数据包可能包含多条命令（粘贴多行、前端一次性下发初始命令），
// 也可能只是半个命令（用户正在输入）。此前只有内容恰好是单个回车的数据包才会进入判定，
// 其余整包放行 —— 粘贴多行与初始命令因此完全绕过拦截与留痕。
func (tf *TerminalHandler) PreWriteHandle(p []byte) (notice string, err error) {
	// 第一阶段：逐行判定，先不记录。一个数据包可能含多条命令（粘贴多行），
	// 必须等整包都判完再统一记录：只要其中一条被拦，整包都不会转发给远端，
	// 先前「已通过」的命令实际也没执行，不能记成已执行
	var results []*lineJudgment
	outputVersion := tf.Parser.OutputVersion()
	for _, event := range tf.editor.feed(p, outputVersion) {
		if event.aborted {
			// Ctrl+C：shell 丢弃了当前未完成的命令（续行、未闭合引号、heredoc 正文都就此作废）。
			// 不清掉的话，残留的前缀会被拼到下一条命令上，判定与记录都会失真
			tf.resetPendingInput()
			continue
		}
		res, lineErr := tf.handleInputLine(*event.line)
		if lineErr != nil {
			return "", lineErr
		}
		if res != nil {
			results = append(results, res)
			if res.err == nil && !tf.Parser.EditorMode() {
				// 通过的命令若开了 heredoc，后续物理行是正文而非命令，先登记定界符
				tf.enqueueHeredocs(res.cmd)
			}
		}
	}

	// 第二阶段：统一记录。任一条被拦 → 整包丢弃，先前通过的命令改记为「随批丢弃」
	blockedIdx := -1
	for i, res := range results {
		if res.err != nil {
			blockedIdx = i
			break
		}
	}
	var warns []string
	for i, res := range results {
		if blockedIdx >= 0 {
			// 整包被拦：包内所有命令都没转发执行。首条被拦命令记实际原因，
			// 其余（无论在被拦之前还是之后）都记为「随批丢弃」，不能记成已执行
			if i == blockedIdx {
				tf.recordCmd(res.cmd, true, res.reason)
			} else {
				tf.recordCmd(res.cmd, true, i18n.TL(tf.Lang, imsg.TerminalCmdBatchDropped))
			}
			continue
		}
		tf.recordCmd(res.cmd, false, "")
		if res.notice != "" {
			warns = append(warns, res.notice)
		}
	}

	// 一条命令处理完：已渲染的输出可以丢弃，否则会随会话时长一直增长
	tf.Parser.TrimFedOutput()

	if blockedIdx >= 0 {
		tf.resetPendingInput()
		return "", results[blockedIdx].err
	}
	return strings.Join(warns, "\r\n"), nil
}

// lineJudgment 一条命令的判定结果（第一阶段产出，第二阶段统一记录）。
// 判定与记录分离：整包输入里只要有一条被拦，整包都不转发，
// 先前通过的命令实际未执行，记录时必须改判为「随批丢弃」而不是已执行
type lineJudgment struct {
	cmd    string // 实际判定（也将执行）的命令文本
	notice string // 不阻断的提示
	err    error  // 非 nil 表示被拦截/拒绝，整包不转发
	reason string // 拦截原因（留痕用）
}

// handleInputLine 处理一个已结束（回车）的物理行，返回判定结果（无需判定时返回 nil）。
//
// 判定单元必须是 shell 真正执行的那条命令：
//   - 反斜杠续行、未闭合引号、悬挂操作符都会让 shell 继续等待输入（PS2），
//     必须拼完整再判，否则拆行即可绕过按整串匹配的黑名单
//   - 判定文本取自原始输入（服务端转发给 pty 的字节），不是终端回显：
//     回显要经过 pty 回传与刷新节拍，按回车时屏幕上往往还没有这一行
func (tf *TerminalHandler) handleInputLine(line inputLine) (*lineJudgment, error) {
	// 全屏程序（vim/less/top…）运行时，键盘输入属于该程序而不是 shell：
	// 不是 shell 命令，不按命令黑名单判定，也不进命令执行记录。
	// 退出全屏程序（远端切回主屏幕）后，shell 的命令恢复正常判定。
	// 例外是程序自带的 shell 转义（vim 的 ":!cmd"、less 的 "!cmd"），那确实会执行 shell 命令
	if tf.Parser.EditorMode() {
		tf.resetPendingInput()
		if escapeCmd, ok := parseShellEscape(line.text); ok {
			return tf.judgeCmd(escapeCmd, false, 0), nil
		}
		return nil, nil
	}

	// heredoc 正文（含定界符行）是命令的输入数据，不是命令本身，不判定也不留痕
	if len(tf.heredocs) > 0 {
		tf.consumeHeredocLine(line.text)
		return nil, nil
	}

	// 累积原始行文本（不预先 TrimRight：行尾「反斜杠+空格」里反斜杠转义的是空格，
	// 命令立即执行，先 TrimRight 会把它误判成续行而吞掉下一条命令）。
	// 是否拼完整由 ShellCommandComplete 统一判断（续行/未闭合引号/悬挂操作符）
	tf.logical += line.text + "\n"
	tf.logicalEdited = tf.logicalEdited || line.edited
	if line.edited && line.editVersion > tf.logicalEditVersion {
		tf.logicalEditVersion = line.editVersion
	}
	if !ShellCommandComplete(tf.logical) {
		// 逻辑命令未完成：等下一行接上（shell 侧此时也还没执行任何东西）
		return nil, nil
	}

	// 去掉行终止符与尾随空白：累积的 "\n" 是物理行 terminator，不是命令的一部分；
	// 内部换行（未闭合引号的多行命令）保留，那是命令的真实组成
	cmd := strings.TrimRight(NormalizeLogicalCommand(tf.logical), " \t\n\r")
	edited := tf.logicalEdited
	editVersion := tf.logicalEditVersion
	tf.logical = ""
	tf.logicalEdited = false
	tf.logicalEditVersion = 0

	if strings.TrimSpace(cmd) == "" && !edited {
		// 空命令（直接回车）：没有命令可判，也不留痕。
		// 但行编辑过的行除外：方向键取历史时可见文本本就是空的，
		// 实际命令在终端回显里，不能因为「看不见」就当作空命令放行
		return nil, nil
	}

	return tf.judgeCmd(cmd, edited, editVersion), nil
}

// judgeCmd 对一条命令走过滤器判定，返回判定结果（不在此记录，由 PreWriteHandle 统一记录）。
//
// 判定对象与执行对象、留痕对象必须是同一条命令：
// 判了什么就执行什么、记的也是它 —— 记录与实际执行对不上，审计就没有意义
func (tf *TerminalHandler) judgeCmd(cmd string, edited bool, editVersion uint64) *lineJudgment {
	judged, err := tf.resolveJudgedCmd(cmd, edited, editVersion)
	if err != nil {
		// 判不出命令内容（行编辑过但回显读不到）：fail-closed 拒绝，同样留痕
		return &lineJudgment{cmd: cmd, err: err, reason: i18n.TL(tf.Lang, imsg.TerminalCmdUnconfirmed)}
	}

	// 执行命令过滤器：任一过滤器拒绝即中止本次输入；不阻断的提示按顺序拼接后一并写回
	var warns []string
	for _, filter := range tf.Filters {
		warn, filterErr := filter(judged)
		if filterErr != nil {
			return &lineJudgment{
				cmd:    judged,
				err:    errorx.NewBiz(tf.blockedMsg(judged, filterErr)),
				reason: filterErr.Error(),
			}
		}
		if warn != "" {
			warns = append(warns, warn)
		}
	}
	return &lineJudgment{cmd: judged, notice: strings.Join(warns, "\r\n")}
}

// resolveJudgedCmd 确定「实际会被 shell 执行」的命令文本。
//
// 判定对象必须与执行对象一致：
//   - 未经 readline 编辑时，服务端转发给 pty 的原始输入就是 shell 收到的命令，直接用它判定
//   - 被 readline 编辑过（补全、历史、光标移动）时，可见文本只是前缀甚至与实际命令无关，
//     只能以终端回显为准；回显读不到时判不出命令，此时必须 fail-closed 拒绝，
//     绝不能因为「取不到」就放行
func (tf *TerminalHandler) resolveJudgedCmd(cmd string, edited bool, editVersion uint64) (string, error) {
	if !edited {
		return cmd, nil
	}
	// 行编辑过且跨多行：终端回显只有最后一行，判不出完整命令，必须 fail-closed
	if strings.ContainsAny(cmd, "\n\r") {
		return "", tf.unconfirmedErr()
	}
	// 必须等待比编辑发生时刻更新的回显：屏幕上的旧命令行不能当作本次编辑后的实际命令
	screenCmd, ok := tf.Parser.WaitPromptCmdAfter(editVersion, echoWaitTimeout)
	if !ok || screenCmd == "" {
		return "", tf.unconfirmedErr()
	}
	return screenCmd, nil
}

// unconfirmedErr 判不出命令内容时的拒绝提示（fail-closed）
func (tf *TerminalHandler) unconfirmedErr() error {
	return errorx.NewBiz("\r\n" + GetErrorContent(i18n.TL(tf.Lang, imsg.TerminalCmdUnconfirmed)))
}

// recordCmd 记录一条命令（已执行的与被拦截的都记）
func (tf *TerminalHandler) recordCmd(cmd string, blocked bool, reason string) {
	tf.ExecutedCmds = append(tf.ExecutedCmds, &ExecutedCmd{
		Cmd:     cmd,
		Time:    time.Now().Unix(),
		Blocked: blocked,
		Reason:  reason,
	})
	if tf.OnCmdRecorded != nil {
		// 传快照而不是切片本身：回调可能异步落库，
		// 直接给出内部切片会与后续追加产生数据竞争
		snapshot := make([]*ExecutedCmd, len(tf.ExecutedCmds))
		copy(snapshot, tf.ExecutedCmds)
		tf.OnCmdRecorded(snapshot)
	}
}

// blockedMsg 生成被拦截命令的终端提示。
//
// 必须带上命令原文：拦截时输入不会被转发给远端，终端上不会留下回显，
// 只给一句「已被禁止」的话，操作者根本看不出到底哪条命令被拦了
func (tf *TerminalHandler) blockedMsg(cmd string, filterErr error) string {
	msg := i18n.TL(tf.Lang, imsg.TerminalCmdBlocked, "cmd", cmd)
	return fmt.Sprintf("\r\n%s（%s）", GetErrorContent(msg), filterErr.Error())
}

// resetPendingInput 清空未完成的逻辑命令与 heredoc 队列。
// Ctrl+C、进入全屏程序、整包被拦时调用：这些场景下 shell 侧未完成的输入都已作废，
// 残留前缀不得拼到下一条命令上
func (tf *TerminalHandler) resetPendingInput() {
	tf.logical = ""
	tf.logicalEdited = false
	tf.logicalEditVersion = 0
	tf.heredocs = nil
}

// heredocDelim 一个待结束的 heredoc 定界符
type heredocDelim struct {
	word string // 定界符词（已还原引号）
	dash bool   // <<- 形式：正文行可带前导制表符
}

// enqueueHeredocs 从已通过的命令里识别 heredoc 定界符并登记。
// 含命令替换/参数展开的命令不做识别：其内部结构无法静态确定，
// 误登记定界符会让后续真实命令被当正文跳过（fail-open），宁可正文被多判（过度拦截方向）
func (tf *TerminalHandler) enqueueHeredocs(cmd string) {
	if strings.Contains(cmd, "$(") || strings.Contains(cmd, "${") || strings.Contains(cmd, "`") {
		return
	}
	tokens := Tokenize(cmd)
	for i := 0; i+1 < len(tokens); i++ {
		op := tokens[i]
		if op != "<<" && op != "<<-" {
			continue // <<< 是 here-string，不产生正文行
		}
		word := unquoteWord(tokens[i+1])
		if word == "" {
			continue
		}
		tf.heredocs = append(tf.heredocs, heredocDelim{word: word, dash: op == "<<-"})
	}
}

// consumeHeredocLine 消费一行 heredoc 正文：匹配队首定界符则结束该 heredoc。
// 退出匹配比 shell 宽松（TrimSpace）：宽松只会让正文提前结束、后续行恢复判定（过度拦截方向），
// 严格匹配则可能永远退不出 heredoc，把后续真实命令全部当正文跳过（fail-open）
func (tf *TerminalHandler) consumeHeredocLine(text string) {
	head := tf.heredocs[0]
	line := text
	if head.dash {
		line = strings.TrimLeft(line, "\t")
	}
	if strings.TrimSpace(line) == head.word {
		tf.heredocs = tf.heredocs[1:]
	}
}

// HandleRead 处理从终端读取的数据进行操作
func (tf *TerminalHandler) HandleRead(data []byte) error {
	tf.Parser.AppendOutData(data)
	return nil
}

type Parser struct {
	Output     *ansiterm.ByteStream
	OutputData []byte

	// editorMode 远端是否正在运行全屏程序（vim/less/top/nano…）。
	// 此时的键盘输入属于该程序而不是 shell，不是 shell 命令
	editorMode bool
	mu         sync.Mutex

	// fedLen 已经喂给终端模拟器的输出字节数。
	// 模拟器不是幂等的：同一段输出喂两次，屏幕上就会出现两份，
	// 命令提取因此会把提示符当成命令的一部分（记录里出现 "root@host:~# ls"）
	fedLen int
	// outputChanged 输出变更通知：AppendOutData 写入/重置输出时非阻塞唤醒等待者。
	// 容量 1 合并连续通知，惰性初始化以兼容直接构造的 Parser。
	outputChanged chan struct{}
	// outputVersion 输出写入次数（AppendOutData 每次递增）：编辑行判定据此要求
	// 「编辑发生之后」的新回显，避免把编辑前的旧命令行当成实际命令
	outputVersion uint64
}

func NewParser(width, height int) *Parser {
	return &Parser{
		Output:     NewParserByteStream(width, height),
		editorMode: false,
	}
}

func NewParserByteStream(width, height int) *ansiterm.ByteStream {
	screen := ansiterm.NewScreen(width, height)
	stream := ansiterm.InitByteStream(screen, false)
	stream.Attach(screen)
	return stream
}

var (
	// 全屏程序（vim/less/top/nano…）进入时会切到备用屏幕缓冲区，退出时切回主屏幕。
	// 这两个方向的备用屏幕标记是可靠信号（实测 vim/less 都会发 ?1049h/?1049l）。
	//
	// 「隐藏光标」（?25l）不能作为依据：普通交互程序也会隐藏光标，
	// 一旦把它误判成全屏，该会话里的命令就不再经过拦截（治理静默失效）
	altScreenEnterMarks = [][]byte{
		[]byte("\x1b[?1049h"), // 切换到备用屏幕缓冲区
		[]byte("\x1b[?1048h"), // 保存当前屏幕并切到备用屏幕
		[]byte("\x1b[?1047h"), // 切换到备用屏幕
		[]byte("\x1b[?47h"),   // 切换到备用屏幕
	}

	altScreenExitMarks = [][]byte{
		[]byte("\x1b[?1049l"), // 切回主屏幕缓冲区
		[]byte("\x1b[?1048l"),
		[]byte("\x1b[?1047l"),
		[]byte("\x1b[?47l"),
	}
)

func (p *Parser) AppendOutData(data []byte) {
	p.mu.Lock()
	editorMode, reset := p.stateLocked(data)
	// 进入全屏程序时不保留输出；退出时 stateLocked 已按退出标记之后的字节重建了
	// OutputData（同一数据包可能紧跟 shell 提示符），不能再把整包追加一遍造成重复。
	if !editorMode && !reset {
		p.OutputData = append(p.OutputData, data...)
	}
	p.outputVersion++
	p.notifyOutputChangedLocked()
	p.mu.Unlock()
}

// OutputVersion 当前终端输出版本号（每次 AppendOutData 递增）
func (p *Parser) OutputVersion() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.outputVersion
}

// notifyOutputChangedLocked 通知等待输出的调用方（调用方须持有 p.mu）。
func (p *Parser) notifyOutputChangedLocked() {
	if p.outputChanged == nil {
		p.outputChanged = make(chan struct{}, 1)
	}
	select {
	case p.outputChanged <- struct{}{}:
	default:
	}
}

// PromptCmd 取终端回显出的命令文本。
//
// 第二个返回值表示是否命中了 shell 提示符：没命中说明屏幕上的最后一行不是命令行
// （可能是上一条命令的输出、或远端登录 banner），此时不能把它当命令去判定 ——
// 拿输出当命令判，会把「输出里恰好含有黑名单关键字」误判成命中，也会污染执行命令记录
func (p *Parser) PromptCmd() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	s := strings.TrimSpace(p.getOutputLocked())
	if s == "" {
		return "", false
	}
	return extractCmdAfterPrompt(s)
}

// WaitPromptCmd 等待终端回显出命令文本。
//
// 回显要经过 pty 回传与刷新节拍，判定时往往还读不到；这里等待输出变更事件，
// 由 AppendOutData 写入时立即唤醒（不再 10ms 轮询），超时返回 false（调用方按 fail-closed 处理）
func (p *Parser) WaitPromptCmd(timeout time.Duration) (string, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		p.mu.Lock()
		if p.outputChanged == nil {
			p.outputChanged = make(chan struct{}, 1)
		}
		changed := p.outputChanged
		s := strings.TrimSpace(p.getOutputLocked())
		cmd, hit := "", false
		if s != "" {
			cmd, hit = extractCmdAfterPrompt(s)
		}
		p.mu.Unlock()
		if hit && cmd != "" {
			return cmd, true
		}
		select {
		case <-changed:
		case <-timer.C:
			return "", false
		}
	}
}

// WaitPromptCmdAfter 等待终端在 minVersion 之后产生新回显并提取出非空命令。
// 行编辑过的命令必须用它而不是直接读当前屏幕：旧屏幕上的命令行可能是本次编辑前的内容，
// 直接采信会让「方向键取历史后立即回车」以旧命令通过判定。
func (p *Parser) WaitPromptCmdAfter(minVersion uint64, timeout time.Duration) (string, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		p.mu.Lock()
		if p.outputChanged == nil {
			p.outputChanged = make(chan struct{}, 1)
		}
		changed := p.outputChanged
		ready := p.outputVersion > minVersion
		cmd, hit := "", false
		if ready {
			s := strings.TrimSpace(p.getOutputLocked())
			if s != "" {
				cmd, hit = extractCmdAfterPrompt(s)
			}
		}
		p.mu.Unlock()
		if ready && hit && cmd != "" {
			return cmd, true
		}
		select {
		case <-changed:
		case <-timer.C:
			return "", false
		}
	}
}

// SetSize 调整终端模拟器尺寸。
//
// 尺寸必须与 pty 一致：pty 会在真实宽度处折行，模拟器宽度不符时，
// 长命令会被拆成多行，屏幕上的最后一行只剩命令尾部（判定与记录都只剩片段）
func (p *Parser) SetSize(rows, cols int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rows > 0 && cols > 0 {
		p.Output.Listener.Resize(rows, cols)
	}
}

// TrimFedOutput 丢弃已经渲染进屏幕的输出字节。
//
// 终端模拟器的屏幕是固定大小的，但原始输出字节会随会话时长不断增长，
// 长会话下必须定期丢弃，否则内存无限增长。
// 只丢已经喂给模拟器的部分：尚未渲染的尾部必须留着（回显可能还没到）
func (p *Parser) TrimFedOutput() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fedLen == 0 {
		return
	}
	rest := make([]byte, len(p.OutputData)-p.fedLen)
	copy(rest, p.OutputData[p.fedLen:])
	p.OutputData = rest
	p.fedLen = 0
}

func (p *Parser) GetOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.getOutputLocked()
}

// getOutputLocked 获取 ANSI 终端渲染后的最后一行非空内容（调用方须持有 p.mu）
func (p *Parser) getOutputLocked() string {
	// 只喂尚未喂过的输出：重复喂会让同一段内容在屏幕上出现两份
	if p.fedLen < len(p.OutputData) {
		p.Output.Feed(p.OutputData[p.fedLen:])
		p.fedLen = len(p.OutputData)
	}

	res := parseOutput(p.Output.Listener.Display())
	if len(res) == 0 {
		return ""
	}
	return res[len(res)-1]
}

func parseOutput(data []string) (output []string) {
	for _, line := range data {
		if strings.TrimSpace(line) != "" {
			output = append(output, line)
		}
	}
	return output
}

func (p *Parser) State(b []byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	editorMode, _ := p.stateLocked(b)
	return editorMode
}

// stateLocked 检测全屏程序（vim/less/top…）的进入/退出状态（调用方须持有 p.mu）。
// 第二个返回值表示本次调用是否执行了退出重置（OutputData 已按退出标记后的字节重建）：
// 调用方此时不得再把整包输出追加回来。
func (p *Parser) stateLocked(b []byte) (editorMode bool, reset bool) {
	pos := 0
	lastResetEnd := -1
	for pos < len(b) {
		if !p.editorMode {
			idx, end := firstMark(b, pos, altScreenEnterMarks)
			if idx < 0 {
				break
			}
			p.editorMode = true
			pos = end
			continue
		}
		idx, end := firstMark(b, pos, altScreenExitMarks)
		if idx < 0 {
			break
		}
		// 退出全屏程序：重置终端输入输出
		p.Output.Listener.Reset()
		p.OutputData = nil
		// 已喂给模拟器的字节数必须一并归零：否则后续输出因 fedLen 偏大而不再渲染
		p.fedLen = 0
		p.editorMode = false
		reset = true
		lastResetEnd = end
		pos = end
	}
	// 退出标记之后可能紧跟着 shell 提示符（同一数据包里 vim 退出 + 提示符回显）。
	// 保留最后一次退出后的字节；若包内又进入全屏程序，则保持清空（AppendOutData 不追加）
	if reset && !p.editorMode && lastResetEnd >= 0 && lastResetEnd < len(b) {
		p.OutputData = append([]byte(nil), b[lastResetEnd:]...)
	}
	return p.editorMode, reset
}

// firstMark 在 b[start:] 中查找最早出现的任一标记，返回起始下标与结束下标（无匹配返回 -1,-1）
func firstMark(b []byte, start int, marks [][]byte) (int, int) {
	bestIdx, bestEnd := -1, -1
	for _, m := range marks {
		if idx := bytes.Index(b[start:], m); idx >= 0 {
			idx += start
			if bestIdx < 0 || idx < bestIdx {
				bestIdx = idx
				bestEnd = idx + len(m)
			}
		}
	}
	return bestIdx, bestEnd
}

// EditorMode 远端是否正在运行全屏程序（vim/less/top…）。
//
// 全屏程序运行时，键盘输入属于该程序而不是 shell：
// 这些输入不是 shell 命令，既不应按命令黑名单判定，也不应进命令执行记录
// （否则用户编辑一个含危险命令的脚本时会被莫名拦下，记录里也全是编辑器按键）
func (p *Parser) EditorMode() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.editorMode
}

func matchMark(p []byte, marks [][]byte) bool {
	for _, item := range marks {
		if bytes.Contains(p, item) {
			return true
		}
	}
	return false
}

// extractCmdAfterPrompt 从包含 shell 提示符的文本中提取实际命令。
//
// 从最后一行向前找：PromptCmd 传入的是屏幕最后一行，直接调用可能带多行输出，
// 只有当前命令行才代表正在输入的命令。第二个返回值表示是否命中提示符；
// 未命中时返回空串而不是整行原文：整行原文可能是上一条命令的输出或远端 banner，
// 拿它当命令判定会误伤，也会让执行命令记录里出现根本不是命令的内容
func extractCmdAfterPrompt(s string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimRight(lines[i], "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if cmd, ok := cmdAfterPromptLine(line); ok {
			return strings.TrimSpace(cmd), true
		}
	}
	return "", false
}

// cmdAfterPromptLine 在单行里找 shell 提示符结尾标记并返回其后的命令文本。
//
// ANSI 终端模拟器已处理转义序列，Display() 输出为纯文本。支持的提示符结尾：
// $ # >（bash/sh/root/PS2）与 %（zsh）、❯ ➜ λ »（starship/fish 等）。
// 防误判：
//   - % 前一位是数字（50% complete）或后一位不是空白/行尾，不算提示符；
//   - # / $ 后紧跟数字（#1 issue、$100）不算提示符；
//   - 其他标记沿用既有行为（标记后内容原样作为命令候选）
func cmdAfterPromptLine(line string) (string, bool) {
	for idx, r := range line {
		_, size := utf8.DecodeRuneInString(line[idx:])
		next := idx + size
		switch r {
		case '%':
			if idx > 0 {
				prev, _ := utf8.DecodeLastRuneInString(line[:idx])
				if unicode.IsDigit(prev) {
					continue
				}
			}
			if !promptFollowedBySpace(line, next) {
				continue
			}
			return line[next:], true
		case '#', '$':
			if next < len(line) && line[next] >= '0' && line[next] <= '9' {
				continue
			}
			return line[next:], true
		case '>':
			return line[next:], true
		case '❯', '➜', 'λ', '»':
			if !promptFollowedBySpace(line, next) {
				continue
			}
			return line[next:], true
		}
	}
	return "", false
}

func promptFollowedBySpace(line string, next int) bool {
	return next >= len(line) || line[next] == ' ' || line[next] == '\t'
}

// GetErrorContent 包装返回终端错误消息
func GetErrorContent(msg string) string {
	return fmt.Sprintf("\033[1;31m%s\033[0m", msg)
}

// GetErrorContentRn 包装返回终端错误消息, 并自动回车换行
func GetErrorContentRn(msg string) string {
	return fmt.Sprintf("\r\n%s", GetErrorContent(msg))
}

// GetWarnContentRn 包装不阻断执行的提示：用黄色区别于红色的拒绝信息，避免操作者误以为命令被拦下
func GetWarnContentRn(msg string) string {
	return fmt.Sprintf("\r\n\033[1;33m%s\033[0m\r\n", msg)
}
