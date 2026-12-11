package mcm

import (
	"regexp"
	"strings"
)

// 终端输入行解析：还原「用户这一行实际输入了什么」。
//
// 为什么必须自己解析输入字节，而不能只看终端回显：
// 回显是 pty 回传、再经刷新节拍才落到屏幕上，用户按下回车的瞬间屏幕上往往还没有这一行
// （粘贴多行命令更是必然如此）。以回显为准去判定，拿到的是空串或半截命令 ——
// 既拦不住危险命令，也留不下准确的执行记录。
//
// 而原始输入是服务端自己转发给 pty 的字节，是「实际执行了什么」的第一手事实：
// 没有行编辑介入时，它就等于 shell 收到的命令。

// 终端控制字符
const (
	ctrlC      = 0x03 // 放弃当前行
	ctrlU      = 0x15 // 清空当前行
	ctrlW      = 0x17 // 删除上一个词
	ctrlBacksp = 0x08 // 退格
	ctrlDel    = 0x7f // 退格
	ctrlEsc    = 0x1b // 转义序列起始
)

// inputLine 一个已结束（回车）的物理输入行的解析结果
type inputLine struct {
	// text 该行在终端里可见的文本（已剔除控制字符）
	text string
	// edited 该行是否被 readline 编辑过（补全、历史、光标移动等）。
	// 为 true 时可见文本只是实际命令的前缀甚至与实际命令无关，判定必须改用终端回显
	edited bool
}

// inputEvent 输入流里的一个事件：要么是一条已结束的行，要么是一次「放弃当前行」
type inputEvent struct {
	// line 已结束的行（非 nil 时有效）
	line *inputLine
	// aborted 是否发生了 Ctrl+C：shell 丢弃了当前未完成的命令，
	// 未拼完的逻辑命令（反斜杠续行）随之作废
	aborted bool
}

// lineEditor 解析终端输入流，维护当前输入行的可见文本
type lineEditor struct {
	text   []byte
	edited bool
	// lastCR 上一个字节是否为 CR：CRLF 是同一条行结束（pty 的 ICRNL 把 CR 转成 NL，
	// 随后的 LF 是空行），不能拆成两条命令；跨数据包的 CRLF 也要认得出来
	lastCR bool
}

// feed 处理一段输入字节，返回其中已结束（以回车收尾）的物理行与放弃事件
func (e *lineEditor) feed(p []byte) []inputEvent {
	var events []inputEvent
	for i := 0; i < len(p); i++ {
		ch := p[i]
		switch {
		case ch == CR:
			line := inputLine{text: string(e.text), edited: e.edited}
			events = append(events, inputEvent{line: &line})
			e.text = e.text[:0]
			e.edited = false
			e.lastCR = true
			continue
		case ch == '\n':
			// LF 同样是行结束符：pty 行规程里 LF 直接定界一行（实测 bash 逐行执行）。
			// 忽略它会让 LF 结尾的粘贴多行完全不产生判定事件 —— 远端照执行，拦截与留痕全部绕过
			if e.lastCR {
				e.lastCR = false
				continue // CRLF：同一条行结束，不重复产生事件
			}
			line := inputLine{text: string(e.text), edited: e.edited}
			events = append(events, inputEvent{line: &line})
			e.text = e.text[:0]
			e.edited = false
			continue
		case ch == ctrlC:
			// Ctrl+C：当前行被 shell 丢弃，行内文本不再有意义
			e.text = e.text[:0]
			e.edited = false
			events = append(events, inputEvent{aborted: true})
		case ch == ctrlU:
			// Ctrl+U：清空当前行
			e.text = e.text[:0]
		case ch == ctrlW:
			// Ctrl+W：删除上一个词
			e.text = trimTrailingWord(e.text)
		case ch == ctrlDel || ch == ctrlBacksp:
			// 退格：删除最后一个字符
			if len(e.text) > 0 {
				e.text = e.text[:len(e.text)-1]
			}
		case ch == ctrlEsc:
			// ESC 序列：可能是行编辑（方向键/历史/补全），也可能只是粘贴标记
			params, final, end := parseEscapeSeq(p, i)
			if escapeSeqEditsLine(params, final) {
				e.edited = true
			}
			i = end
		case ch < 0x20:
			// 其余控制字符（Tab、Ctrl+A/E/K 等）都会改写行内容
			e.edited = true
		default:
			e.text = append(e.text, ch)
		}
		e.lastCR = false
	}
	return events
}

// trimTrailingWord 删除行尾的一个词（Ctrl+W 语义）：先去掉尾部空白，再退到上一个空白，
// 连同词前的空白一起删掉（readline 的 Ctrl+W 就是这个行为）
func trimTrailingWord(b []byte) []byte {
	end := len(b)
	for end > 0 && (b[end-1] == ' ' || b[end-1] == '\t') {
		end--
	}
	wordEnd := end
	for wordEnd > 0 && b[wordEnd-1] != ' ' && b[wordEnd-1] != '\t' {
		wordEnd--
	}
	for wordEnd > 0 && (b[wordEnd-1] == ' ' || b[wordEnd-1] == '\t') {
		wordEnd--
	}
	return b[:wordEnd]
}

// parseEscapeSeq 解析 p[i] 处的 ESC 序列，返回序列参数、结束字节与序列结束下标
func parseEscapeSeq(p []byte, i int) (params string, final byte, end int) {
	if i+1 >= len(p) {
		return "", 0, i
	}
	switch p[i+1] {
	case '[':
		// CSI：参数字节 0x30-0x3F，中间字节 0x20-0x2F，结束字节 0x40-0x7E
		j := i + 2
		for j < len(p) && p[j] >= 0x30 && p[j] <= 0x3f {
			j++
		}
		paramEnd := j
		for j < len(p) && p[j] >= 0x20 && p[j] <= 0x2f {
			j++
		}
		if j >= len(p) {
			return string(p[i+2 : paramEnd]), 0, len(p) - 1
		}
		return string(p[i+2 : paramEnd]), p[j], j
	case ']':
		// OSC：直到 BEL 或 ST 结束
		j := i + 2
		for j < len(p) {
			if p[j] == 0x07 {
				return "", 0x07, j
			}
			if p[j] == ctrlEsc && j+1 < len(p) && p[j+1] == '\\' {
				return "", 0, j + 1
			}
			j++
		}
		return "", 0, len(p) - 1
	case 'O', 'N':
		// SS3：后面跟一个字节
		if i+2 < len(p) {
			return "", p[i+2], i + 2
		}
		return "", 0, i + 1
	default:
		return "", p[i+1], i + 1
	}
}

// escapeSeqEditsLine 判断一个 ESC 序列是否会改写当前行的内容。
//
// 只有「不改写行内容」的序列才允许继续用可见文本判定：
// bracketed paste 起止标记只是包裹粘贴内容，行内容依旧是用户粘贴的那些字符；
// 其余（方向键、历史、补全、删除…）都会换掉行内容，可见文本不再等于实际命令
func escapeSeqEditsLine(params string, final byte) bool {
	switch final {
	case '~':
		switch params {
		case "200", "201":
			// bracketed paste 起止标记
			return false
		}
		return true
	case 'A', 'B', 'C', 'D', 'H', 'F':
		// 上下左右、Home、End
		return true
	default:
		// 未知序列：保守认为会改写行内容
		return true
	}
}

// parseShellEscape 识别全屏程序里「借程序执行 shell 命令」的写法，返回真正要执行的命令。
//
// 常见形态：
//   - less/more 的 "!cmd"：在分页器里直接执行 shell 命令
//   - vim 的 ":!cmd" 与 ":[range]!cmd"（:%!sort、:5!sort、:1,5!cmd…）：
//     把（指定范围的） buffer 内容交给 shell 命令过滤，命令真实执行
//   - vim 的 ":w !cmd" / ":r !cmd" / ":r!cmd"：写文件/读文件时用 shell 命令
//   - vim 的 ":silent !cmd"：silent 修饰符不改变执行事实
//
// 只认这些显式转义前缀，不把编辑器里的普通文本当命令：
// 用户编辑一个含危险命令的脚本时，那行文本必须能照常输入，
// 否则黑名单会把「编辑文件」变成「无法编辑文件」。
// 注：vim 的 :sh/:shell 派生交互 shell 时会先发 ?1049l 退出备用屏幕、
// 返回时重发 ?1049h（实测），由 EditorMode 状态机自然接管，无需在此识别
func parseShellEscape(text string) (string, bool) {
	s := strings.TrimSpace(text)
	if s == "" {
		return "", false
	}

	// less/more 的 "!cmd"，以及 vim 普通模式下的过滤器命令 "!cmd"
	if strings.HasPrefix(s, "!") {
		return nonEmptyCmd(s[1:])
	}

	// 以下都是 vim 的命令行写法
	if !strings.HasPrefix(s, ":") {
		return "", false
	}
	rest := s[1:]

	// vim 的 ":!cmd"
	if strings.HasPrefix(rest, "!") {
		return nonEmptyCmd(rest[1:])
	}

	// vim 的 ":silent !cmd" / ":sil !cmd"：修饰符后的转义照常执行
	if m := silentModifierRe.FindStringSubmatch(rest); m != nil {
		return parseShellEscape(":" + m[1])
	}

	// vim 的 ":[range]!cmd"：范围过滤器，把 buffer 行交给 shell 命令。
	// 范围语法：行号/%/./$/标记'/搜索模式，以 , 或 ; 分隔，可带 +/- 偏移
	if m := rangeFilterRe.FindStringSubmatch(rest); m != nil {
		return nonEmptyCmd(m[1])
	}

	// vim 的 ":w !cmd"（写文件给 shell）/ ":r !cmd"、":r!cmd"（读 shell 输出）。
	// 注意 :w!cmd 是强制写名为 cmd 的文件，不执行 shell，w 后必须有空格；
	// r 后无空格也是读命令（:r!sort）
	if len(rest) >= 2 && rest[0] == 'w' && (rest[1] == ' ' || rest[1] == '\t') {
		if idx := strings.Index(rest, "!"); idx >= 0 {
			return nonEmptyCmd(rest[idx+1:])
		}
	}
	if len(rest) >= 2 && rest[0] == 'r' && (rest[1] == '!' || rest[1] == ' ' || rest[1] == '\t') {
		if idx := strings.Index(rest, "!"); idx >= 0 {
			return nonEmptyCmd(rest[idx+1:])
		}
	}

	return "", false
}

// nonEmptyCmd 返回去空白后的命令；空命令不构成转义（如单独一个 :%!）
func nonEmptyCmd(s string) (string, bool) {
	cmd := strings.TrimSpace(s)
	if cmd == "" {
		return "", false
	}
	return cmd, true
}

var (
	// silentModifierRe 匹配 vim 的 silent 修饰符（:silent !cmd / :sil !cmd）
	silentModifierRe = regexp.MustCompile(`^sil(?:ent)?\s+(!.*)$`)

	// rangeFilterRe 匹配 vim 范围过滤器命令 :[range]!cmd。
	// 行地址：数字、%（全文）、.（当前行）、$（末行）、'x（标记）、/pat/ 与 ?pat?（搜索），
	// 两个地址以 , 或 ; 分隔，可带 +N/-N 偏移；地址后紧跟 ! 才是过滤器
	rangeFilterRe = regexp.MustCompile(`^(?:[0-9]+|[.%$]|'[a-zA-Z<>]|/[^/]*/|\?[^?]*\?)(?:[,;]\s*(?:[0-9]+|[.%$]|'[a-zA-Z<>]|/[^/]*/|\?[^?]*\?))*\s*[+-]?[0-9]*!(.*)$`)
)
