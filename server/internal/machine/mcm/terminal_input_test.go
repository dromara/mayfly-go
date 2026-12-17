package mcm

import (
	"strings"
	"testing"
)

// ==================== 粘贴/初始命令绕过拦截的回归 ====================

// 回归：粘贴多行命令曾经整包绕过拦截与留痕。
// 旧实现只在「内容恰好是单个回车」的数据包上做判定，其余整包放行，
// 粘贴多行与前端一次性下发的初始命令因此完全不经过命令治理。
func TestPreWriteHandle_PastedMultiLineCommandsAreJudged(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	if _, err := handler.PreWriteHandle([]byte("ls -la\rpwd\rwhoami\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 3 {
		t.Fatalf("粘贴的三行都必须进入判定, got %d: %v", len(judged), judged)
	}
	want := []string{"ls -la", "pwd", "whoami"}
	for i, cmd := range want {
		if judged[i] != cmd {
			t.Errorf("judged[%d] = %q, want %q", i, judged[i], cmd)
		}
	}
	if len(handler.ExecutedCmds) != 3 {
		t.Fatalf("粘贴的三行都必须留痕, got %d", len(handler.ExecutedCmds))
	}
}

// 回归：前端打开终端时一次性下发的初始命令（cmd + 空格 + 回车）曾经整包绕过拦截
func TestPreWriteHandle_InitialCommandIsJudged(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	if _, err := handler.PreWriteHandle([]byte("cd /opt/app \r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 1 || judged[0] != "cd /opt/app" {
		t.Fatalf("初始命令必须进入判定, got %v", judged)
	}
	if len(handler.ExecutedCmds) != 1 || handler.ExecutedCmds[0].Cmd != "cd /opt/app" {
		t.Fatalf("初始命令必须留痕, got %v", handler.ExecutedCmds)
	}
}

// 回归：终端回显尚未到达时曾经直接放行（既不拦也不记）。
// 判定文本取自原始输入，不依赖回显，回显缺失也必须拦住。
func TestPreWriteHandle_JudgedWithoutTerminalEcho(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			if strings.Contains(cmd, "rm -rf") {
				return "", &filterError{msg: "dangerous command blocked"}
			}
			return "", nil
		}},
	}
	// 屏幕什么都没有：回显尚未到达
	if _, err := handler.PreWriteHandle([]byte("rm -rf /\r")); err == nil {
		t.Fatal("回显缺失时危险命令仍必须被拦截")
	}
	if len(judged) != 1 || judged[0] != "rm -rf /" {
		t.Fatalf("判定文本必须来自原始输入, got %v", judged)
	}
}

// ==================== 判定单元必须等于执行单元 ====================

// 回归：反斜杠续行在 shell 侧是一条命令，判定必须按拼接后的整条命令做，
// 否则 "rm -rf \" + "/tmp" 能绕过按整串匹配的黑名单
func TestPreWriteHandle_LineContinuationJoinedIntoOneCommand(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	// 第一行以反斜杠结尾：逻辑命令未完成，不判定
	if _, err := handler.PreWriteHandle([]byte("rm -rf \\\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 0 {
		t.Fatalf("续行未拼完整前不得判定, got %v", judged)
	}
	// 第二行接上：此时才是一条完整命令
	if _, err := handler.PreWriteHandle([]byte("/tmp/x\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 1 || judged[0] != "rm -rf /tmp/x" {
		t.Fatalf("续行必须拼成一条命令再判定, got %v", judged)
	}
	if len(handler.ExecutedCmds) != 1 || handler.ExecutedCmds[0].Cmd != "rm -rf /tmp/x" {
		t.Fatalf("记录里必须是拼接后的完整命令, got %v", handler.ExecutedCmds)
	}
}

// 回归：终端回显被重复渲染时，命令提取曾把提示符当成命令的一部分
// （记录里出现 "root@host:~# ls"），判定文本也会带上提示符
func TestPreWriteHandle_RecordHasNoPromptPrefix(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	// 模拟生产时序：shell 输出提示符 → 用户逐字符输入 → pty 回显 → 回车
	handler.Parser.AppendOutData([]byte("root@host:~# "))
	_, _ = handler.PreWriteHandle([]byte{'l'})
	_, _ = handler.PreWriteHandle([]byte{'s'})
	handler.HandleRead([]byte("ls"))
	if _, err := handler.PreWriteHandle([]byte{CR}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 1 || judged[0] != "ls" {
		t.Fatalf("判定文本不得包含提示符, got %v", judged)
	}
	if len(handler.ExecutedCmds) != 1 || handler.ExecutedCmds[0].Cmd != "ls" {
		t.Fatalf("记录里不得包含提示符, got %v", handler.ExecutedCmds)
	}
}

// 回归：readline 编辑过的行（方向键取历史、Tab 补全）可见文本不等于实际命令，
// 必须以终端回显为准
func TestPreWriteHandle_EditedLineUsesTerminalEcho(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")
	// 方向键上（ESC [ A）取历史命令：可见文本为空
	_, _ = handler.PreWriteHandle([]byte("\x1b[A"))
	// 终端回显出历史里的命令
	handler.HandleRead([]byte("rm -rf /tmp"))

	if _, err := handler.PreWriteHandle([]byte{CR}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 1 || judged[0] != "rm -rf /tmp" {
		t.Fatalf("行编辑过的命令必须以终端回显为准, got %v", judged)
	}
}

// 回归：判不出命令内容时必须 fail-closed —— 放行等于没有拦截
func TestPreWriteHandle_EditedLineWithoutEchoIsBlocked(t *testing.T) {
	handler := &TerminalHandler{
		Parser:  NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) { return "", nil }},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")
	_, _ = handler.PreWriteHandle([]byte("\x1b[A"))
	if _, err := handler.PreWriteHandle([]byte{CR}); err == nil {
		t.Fatal("判不出命令内容时必须拒绝执行")
	}
}

// 回归：屏幕上的旧命令行不能当作「编辑后」的实际命令。
// 先输入无害的 ls（旧屏已显示），再按方向键取历史并立即回车、而编辑后的回显尚未到达，
// 旧实现会直接读到旧屏的 ls 并放行；现在必须等待新回显，等不到则 fail-closed。
func TestPreWriteHandle_EditedLineIgnoresStaleScreen(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	handler.Parser.AppendOutData([]byte("root@host:~# ls"))
	_, _ = handler.PreWriteHandle([]byte("\x1b[A"))
	if _, err := handler.PreWriteHandle([]byte{CR}); err == nil {
		t.Fatal("编辑后的回显未到达时不得采信旧屏幕命令")
	}
	if len(judged) != 0 {
		t.Fatalf("旧屏幕命令不得进入过滤器, got %v", judged)
	}
}

// ==================== 输入行解析器 ====================

func TestLineEditor_Feed(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantText  string
		wantEdit  bool
		wantLines int
	}{
		{name: "普通输入", input: "ls -la\r", wantText: "ls -la", wantLines: 1},
		{name: "带引号", input: "echo 'a b'\r", wantText: "echo 'a b'", wantLines: 1},
		{name: "退格", input: "lsx\x7f\r", wantText: "ls", wantLines: 1},
		{name: "退格删除完整 UTF-8 字符", input: "echo 你好\x7f\r", wantText: "echo 你", wantLines: 1},
		{name: "ctrl+u 清行", input: "rm -rf /\x15ls\r", wantText: "ls", wantLines: 1},
		{name: "ctrl+w 删词", input: "rm -rf\x17 /tmp\r", wantText: "rm /tmp", wantLines: 1},
		{name: "ctrl+c 放弃行", input: "rm -rf /\x03ls\r", wantText: "ls", wantLines: 1},
		{name: "方向键视为行编辑", input: "\x1b[A", wantText: "", wantEdit: true, wantLines: 0},
		{name: "左右方向键只是移动光标", input: "ls\x1b[D\x1b[C", wantText: "ls", wantEdit: false, wantLines: 0},
		{name: "光标移动后再输入视为行编辑", input: "ls\x1b[Dx\r", wantText: "lsx", wantEdit: true, wantLines: 1},
		{name: "Tab 补全视为行编辑", input: "cat /etc/sh\t", wantText: "cat /etc/sh", wantEdit: true, wantLines: 0},
		{name: "bracketed paste 不算行编辑", input: "\x1b[200~ls\x1b[201~", wantText: "ls", wantLines: 0},
		{name: "多行一次到达", input: "a\rb\r", wantText: "a", wantLines: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var e lineEditor
			events := e.feed([]byte(tt.input), 0)
			lines := make([]inputLine, 0, len(events))
			for _, ev := range events {
				if ev.line != nil {
					lines = append(lines, *ev.line)
				}
			}
			if len(lines) != tt.wantLines {
				t.Fatalf("lines = %d, want %d (%v)", len(lines), tt.wantLines, lines)
			}
			if tt.wantLines == 0 {
				if e.edited != tt.wantEdit {
					t.Errorf("edited = %v, want %v", e.edited, tt.wantEdit)
				}
				return
			}
			if lines[0].text != tt.wantText {
				t.Errorf("text = %q, want %q", lines[0].text, tt.wantText)
			}
			if lines[0].edited != tt.wantEdit {
				t.Errorf("edited = %v, want %v", lines[0].edited, tt.wantEdit)
			}
			if len(lines) > 1 && lines[1].text != "b" {
				t.Errorf("second line text = %q, want %q", lines[1].text, "b")
			}
		})
	}
}

// 回归：Ctrl+C 放弃未完成的续行后，残留的前缀不得拼到下一条命令上
func TestPreWriteHandle_CtrlCAbandonsPendingContinuation(t *testing.T) {
	var judged []string
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			return "", nil
		}},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	// 续行第一行
	if _, err := handler.PreWriteHandle([]byte("rm -rf \\\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Ctrl+C：shell 丢弃了这条未完成的命令
	if _, err := handler.PreWriteHandle([]byte{ctrlC}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 下一条命令不得带上残留前缀
	if _, err := handler.PreWriteHandle([]byte("ls\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(judged) != 1 || judged[0] != "ls" {
		t.Fatalf("Ctrl+C 后不得有残留前缀, got %v", judged)
	}
}

// ShellCommandComplete 是续行/未闭合引号/悬挂操作符的单一判定真源。
// false 表示 shell 仍在等待后续输入（PS2），判定必须等拼完整再做
func TestShellCommandComplete(t *testing.T) {
	cases := map[string]bool{
		"rm -rf /":     true,
		"rm -rf \\":    false, // 反斜杠紧贴行尾是续行
		"echo a\\\\":   true,  // 偶数反斜杠互相转义，不是续行
		"echo a\\\\\\": false, // 奇数反斜杠：最后一个是续行符
		"":             true,
		"echo hello":   true,
		// 行尾「反斜杠+空格」：反斜杠转义的是空格，命令立即执行（P2）
		"rm -rf / \\ ": true,
		// 未闭合引号：shell 跨行等待（P10）
		`echo "hello`:  false,
		`echo 'hello`:  false,
		`echo "hello"`: true,
		// 悬挂操作符：右侧命令还没来
		"ls |":  false,
		"ls ||": false,
		"ls &&": false,
		"ls |&": false,
		"ls >":  false,
		"ls >>": false,
		// 单个 & 后台、分号类：命令完整
		"ls &":  true,
		"ls;":   true,
		"ls ;;": true,
		// 注释终结语法：# 后的引号/反斜杠都是字面量
		`echo hi # "`:  true,
		"echo hi # \\": true,
		// 操作符+换行：shell 仍等待右侧
		"ls |\n": false,
		"ls\n":   true,
	}
	for cmd, want := range cases {
		if got := ShellCommandComplete(cmd); got != want {
			t.Errorf("ShellCommandComplete(%q) = %v, want %v", cmd, got, want)
		}
	}
}
