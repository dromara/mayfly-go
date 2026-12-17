package mcm

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// ==================== extractCmdAfterPrompt 测试 ====================

func TestExtractCmdAfterPrompt(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantHit bool
	}{
		// 基本提示符
		{"root prompt", "root@host:~# ls -la", "ls -la", true},
		{"dollar prompt", "user@host:~$ ls -la", "ls -la", true},
		{"simple hash", "host# ls", "ls", true},
		{"simple dollar", "$ ls", "ls", true},
		{"simple gt", "> ls", "ls", true},

		// 动态 PS1（含时间戳）—— 核心修复场景
		{
			"timestamp in PS1",
			"root@iZ2zeg7yvz4arzq052ys6qZ:~# 2026-09-10 10:13:49 ls",
			"2026-09-10 10:13:49 ls",
			true,
		},
		{
			"PS1 with embedded time",
			"[10:13:49] root@host:~# whoami",
			"whoami",
			true,
		},

		// 空命令
		{"empty cmd hash", "root@host:~# ", "", true},
		{"empty cmd dollar", "user@host:~$ ", "", true},
		{"empty cmd only", "root@host:~#", "", true},

		// 复杂路径
		{"deep path", "root@host:/usr/local/bin# ls", "ls", true},
		{"home tilde", "user@host:~/projects/go# make build", "make build", true},

		// 多行内容
		{
			"multiline with prev output",
			"file1.txt\nroot@host:~# cat file.txt",
			"cat file.txt",
			true,
		},

		// 无提示符：不再降级为整行原文。
		// 整行原文可能是上一条命令的输出或远端 banner，拿它当命令判定会误伤
		{"no prompt", "just some text", "", false},
		{"command output line", "total 48", "", false},

		// zsh 与常见 Unicode 提示符结尾
		{"zsh default prompt", "% ls -la", "ls -la", true},
		{"user zsh prompt", "user@host% ls -la", "ls -la", true},
		{"starship prompt", "❯ ls -la", "ls -la", true},
		{"fish-like prompt", "➜ ls -la", "ls -la", true},
		{"lambda prompt", "λ ls -la", "ls -la", true},
		{"guillemet prompt", "» ls -la", "ls -la", true},
		{"spaced unicode prompt", "user@host ❯ git status", "git status", true},

		// 提示符防误判：百分比输出 / 编号文本不得当成提示符
		{"percent output", "50% complete", "", false},
		{"download percent", "download 100%", "", false},
		{"hash issue number", "#1 issue", "", false},
		{"dollar amount output", "$100 saved", "", false},

		// 命令含特殊字符
		{"pipe", "root@host:~# cat /etc/passwd | grep root", "cat /etc/passwd | grep root", true},
		{"redirect", "root@host:~# echo hello > file.txt", "echo hello > file.txt", true},
		{"semicolon", "root@host:~# cd /tmp && ls -la", "cd /tmp && ls -la", true},
		{"dollar in cmd", "root@host:~# echo $HOME", "echo $HOME", true},
		{"hash in cmd arg", "root@host:~# echo 'hello # world'", "echo 'hello # world'", true},

		// 前后空白
		{"leading spaces", "  root@host:~# ls  ", "ls", true},
		{"trailing newline", "root@host:~# ls\n", "ls", true},

		// 不同用户名
		{"admin user", "admin@server:~# systemctl status nginx", "systemctl status nginx", true},
		{"ubuntu user", "ubuntu@ip-172-31-0-1:~$ docker ps", "docker ps", true},

		// 长主机名（用户实际场景）
		{
			"long hostname",
			"root@iZ2zeg7yvz4arzq052ys6qZ:~# ls -la",
			"ls -la",
			true,
		},
		{
			"long hostname with path",
			"root@iZ2zeg7yvz4arzq052ys6qZ:/var/log# tail -f syslog",
			"tail -f syslog",
			true,
		},

		// PS2 风格提示符
		{
			"continuation prompt",
			"> echo hello",
			"echo hello",
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, hit := extractCmdAfterPrompt(tt.input)
			if got != tt.want {
				t.Errorf("extractCmdAfterPrompt() = %q, want %q", got, tt.want)
			}
			if hit != tt.wantHit {
				t.Errorf("extractCmdAfterPrompt() hit = %v, want %v", hit, tt.wantHit)
			}
		})
	}
}

// ==================== Parser.PromptCmd() 测试（含 ANSI 终端模拟） ====================

func TestParserPromptCmd(t *testing.T) {
	tests := []struct {
		name       string
		outputData string // 模拟终端输出
		want       string
		wantHit    bool
	}{
		{
			name:       "simple prompt with command",
			outputData: "root@host:~# ls -la",
			want:       "ls -la",
			wantHit:    true,
		},
		{
			name:       "dollar prompt",
			outputData: "user@host:~$ whoami",
			want:       "whoami",
			wantHit:    true,
		},
		{
			name:       "prompt with colored ANSI",
			outputData: "\033[01;32mroot@host\033[0m:\033[01;34m~\033[0m# ls",
			want:       "ls",
			wantHit:    true,
		},
		{
			name:       "multiline output last line has command",
			outputData: "total 48\r\n-rw-r--r-- 1 root root 1234 Jan 1 00:00 file.txt\r\nroot@host:~# cat file.txt",
			want:       "cat file.txt",
			wantHit:    true,
		},
		{
			name:       "empty command after prompt",
			outputData: "root@host:~# ",
			want:       "",
			wantHit:    true,
		},
		{
			name:       "long hostname with command",
			outputData: "root@iZ2zeg7yvz4arzq052ys6qZ:~# docker ps -a",
			want:       "docker ps -a",
			wantHit:    true,
		},
		{
			name:       "deep path prompt",
			outputData: "root@server:/var/log/nginx# tail -f error.log",
			want:       "tail -f error.log",
			wantHit:    true,
		},
		{
			name:       "output with CRLF line endings",
			outputData: "line1\r\nline2\r\nroot@host:~# pwd",
			want:       "pwd",
			wantHit:    true,
		},
		{
			name:       "command output line is not a command",
			outputData: "total 48\r\nfile1.txt",
			want:       "",
			wantHit:    false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewParser(120, 40)
			p.OutputData = []byte(tt.outputData)
			got, hit := p.PromptCmd()
			if got != tt.want {
				t.Errorf("PromptCmd() = %q, want %q", got, tt.want)
			}
			if hit != tt.wantHit {
				t.Errorf("PromptCmd() hit = %v, want %v", hit, tt.wantHit)
			}
		})
	}
}

// ==================== 并发安全测试 ====================

func TestParserConcurrentAccess(t *testing.T) {
	p := NewParser(120, 40)
	p.OutputData = []byte("root@host:~# ")

	var wg sync.WaitGroup
	done := make(chan struct{})

	// 并发写入输出数据（模拟 readFromTerminal → HandleRead）
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			p.AppendOutData([]byte("some terminal output\r\n"))
		}
	}()

	// 并发读取命令（模拟 receiveWsMsg → PreWriteHandle）
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			_, _ = p.PromptCmd()
		}
		close(done)
	}()

	// 并发获取输出
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			_ = p.GetOutput()
		}
	}()

	<-done
	wg.Wait()
}

// ==================== TerminalHandler.PreWriteHandle 端到端测试 ====================

func TestPreWriteHandle_BasicCommand(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
	}
	// 模拟终端输出：提示符
	handler.Parser.OutputData = []byte("root@host:~# ")

	// 输入 'l'
	_, err := handler.PreWriteHandle([]byte{'l'})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 0 {
		t.Fatalf("expected 0 commands, got %d", len(handler.ExecutedCmds))
	}

	// 输入 's'
	_, err = handler.PreWriteHandle([]byte{'s'})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 0 {
		t.Fatalf("expected 0 commands, got %d", len(handler.ExecutedCmds))
	}

	// 输入回车 CR：此时命令已经完整，应当被判定并记录
	_, err = handler.PreWriteHandle([]byte{CR})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 1 {
		t.Fatalf("expected 1 command, got %d", len(handler.ExecutedCmds))
	}
	if handler.ExecutedCmds[0].Cmd != "ls" {
		t.Errorf("expected command 'ls', got %q", handler.ExecutedCmds[0].Cmd)
	}
	if handler.ExecutedCmds[0].Time == 0 {
		t.Error("expected non-zero timestamp")
	}
	if handler.ExecutedCmds[0].Blocked {
		t.Error("a normal command must not be recorded as blocked")
	}
}

func TestPreWriteHandle_EmptyCommand(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
	}
	// 终端只有提示符，用户直接按回车
	handler.Parser.OutputData = []byte("root@host:~# ")

	_, err := handler.PreWriteHandle([]byte{CR})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 0 {
		t.Fatalf("empty command should not be recorded, got %d commands", len(handler.ExecutedCmds))
	}
}

func TestPreWriteHandle_CmdFilter(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{
			func(cmd string) (string, error) {
				if strings.Contains(cmd, "rm -rf") {
					return "", &filterError{msg: "dangerous command blocked"}
				}
				return "", nil
			},
		},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	_, err := handler.PreWriteHandle([]byte("rm -rf /\r"))
	if err == nil {
		t.Fatal("expected error for dangerous command")
	}
	if !strings.Contains(err.Error(), "blocked") {
		t.Errorf("expected 'blocked' in error, got: %v", err)
	}
	// 被拦截的命令必须留痕：事后审计要看得到「谁试图执行了什么、被哪条规则拦下」
	if len(handler.ExecutedCmds) != 1 {
		t.Fatalf("blocked command should be recorded, got %d", len(handler.ExecutedCmds))
	}
	if handler.ExecutedCmds[0].Cmd != "rm -rf /" {
		t.Errorf("recorded command = %q, want %q", handler.ExecutedCmds[0].Cmd, "rm -rf /")
	}
	if !handler.ExecutedCmds[0].Blocked {
		t.Error("recorded command should be marked as blocked")
	}
	if handler.ExecutedCmds[0].Reason == "" {
		t.Error("blocked command should carry the reason")
	}
}

// TestPreWriteHandle_BlockedMessageOnNewLine 逐字符输入时拦截提示必须以回车换行开头，
// 直接另起一行展示红色提示，不能与上行命令拼在同一行。
func TestPreWriteHandle_BlockedMessageOnNewLine(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{
			func(cmd string) (string, error) {
				if strings.Contains(cmd, "ll") {
					return "", &filterError{msg: "命令已被禁用"}
				}
				return "", nil
			},
		},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	if _, err := handler.PreWriteHandle([]byte("l")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := handler.HandleRead([]byte("l")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := handler.PreWriteHandle([]byte("l")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := handler.HandleRead([]byte("l")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err := handler.PreWriteHandle([]byte("\r"))
	if err == nil {
		t.Fatal("expected blocked error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "\r\n\x1b[1;31m") {
		t.Fatalf("拦截提示必须以回车换行开头, got %q", msg)
	}
	if strings.Count(msg, "\r\n") != 1 {
		t.Fatalf("拦截提示只应有一次换行, got %q", msg)
	}
	if strings.Contains(msg, "root@host:~#") {
		t.Fatalf("拦截提示不得重复拼提示符与已回显命令, got %q", msg)
	}
}

// TestPreWriteHandle_FilterNoticeReachesTerminal 「仅提醒」的提示必须原样交回会话去写终端。
//
// 提示只在过滤器里返回、上层不接走，等于机器侧的提醒级别仍然只有服务端日志一处出口；
// 拦与不拦分别看 err 与 ExecutedCmds，两处都要断言，否则判反了测试也绿
func TestPreWriteHandle_FilterNoticeReachesTerminal(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{
			func(cmd string) (string, error) {
				if strings.Contains(cmd, "rm") {
					return "策略提醒：命中 rm 相关规则，未阻断执行", nil
				}
				return "", nil
			},
		},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	notice, err := handler.PreWriteHandle([]byte("rm -i /tmp/a\r"))
	if err != nil {
		t.Fatalf("提示不该阻断命令执行: %v", err)
	}
	if !strings.Contains(notice, "未阻断执行") {
		t.Errorf("命中文案必须交回会话写进终端, got: %q", notice)
	}
	if len(handler.ExecutedCmds) != 1 {
		t.Errorf("被提醒的命令仍要执行并记录, got %d", len(handler.ExecutedCmds))
	}

	// 没有命中提醒时不能凭空多出一行提示
	quiet := &TerminalHandler{Parser: NewParser(120, 40), Filters: []CmdFilterFunc{func(string) (string, error) { return "", nil }}}
	quiet.Parser.OutputData = []byte("root@host:~# ")
	notice, err = quiet.PreWriteHandle([]byte("ls\r"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if notice != "" {
		t.Errorf("没命中规则就不该有回显, got: %q", notice)
	}
}

func TestPreWriteHandle_CmdFilterAllowsSafeCommand(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{
			func(cmd string) (string, error) {
				if strings.Contains(cmd, "rm -rf") {
					return "", &filterError{msg: "dangerous command blocked"}
				}
				return "", nil
			},
		},
	}
	handler.Parser.OutputData = []byte("root@host:~# ")

	_, err := handler.PreWriteHandle([]byte("ls -la\r"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 1 {
		t.Fatalf("expected 1 command, got %d", len(handler.ExecutedCmds))
	}
	if handler.ExecutedCmds[0].Cmd != "ls -la" {
		t.Errorf("expected 'ls -la', got %q", handler.ExecutedCmds[0].Cmd)
	}
}

func TestPreWriteHandle_MultipleCommands(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
	}

	// 第一个命令
	handler.Parser.OutputData = []byte("root@host:~# ")
	_, _ = handler.PreWriteHandle([]byte("ls\r"))

	// 第二个命令
	handler.Parser.OutputData = []byte("root@host:~# ")
	_, _ = handler.PreWriteHandle([]byte("pwd\r"))

	// 第三个命令
	handler.Parser.OutputData = []byte("root@host:~# ")
	_, _ = handler.PreWriteHandle([]byte("whoami\r"))

	if len(handler.ExecutedCmds) != 3 {
		t.Fatalf("expected 3 commands, got %d", len(handler.ExecutedCmds))
	}
	expected := []string{"ls", "pwd", "whoami"}
	for i, cmd := range handler.ExecutedCmds {
		if cmd.Cmd != expected[i] {
			t.Errorf("command[%d] = %q, want %q", i, cmd.Cmd, expected[i])
		}
	}
}

func TestPreWriteHandle_DynamicPS1WithTimestamp(t *testing.T) {
	// 核心修复场景：PS1 包含动态时间戳，旧代码 TrimPrefix 会失败
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
	}

	// 初始提示符（时间戳 T1）
	handler.Parser.OutputData = []byte("root@host:~# ")
	_, _ = handler.PreWriteHandle([]byte{'l'})
	_, _ = handler.PreWriteHandle([]byte{'s'})

	// 终端输出更新，时间戳变为 T2（不同于 T1）
	handler.Parser.OutputData = []byte("2026-09-10 10:13:49\r\nroot@host:~# ls")

	_, err := handler.PreWriteHandle([]byte{CR})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 1 {
		t.Fatalf("expected 1 command, got %d", len(handler.ExecutedCmds))
	}
	cmd := handler.ExecutedCmds[0].Cmd
	if cmd != "ls" {
		t.Errorf("expected 'ls', got %q (should not contain timestamp or prompt)", cmd)
	}
	if strings.Contains(cmd, "2026") {
		t.Errorf("command should not contain timestamp: %q", cmd)
	}
	if strings.Contains(cmd, "root@") {
		t.Errorf("command should not contain prompt: %q", cmd)
	}
}

func TestPreWriteHandle_LongHostnameNoPromptLeak(t *testing.T) {
	handler := &TerminalHandler{
		Parser: NewParser(120, 40),
	}
	handler.Parser.OutputData = []byte("root@iZ2zeg7yvz4arzq052ys6qZ:~# ")

	_, err := handler.PreWriteHandle([]byte("docker ps\r"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(handler.ExecutedCmds) != 1 {
		t.Fatalf("expected 1 command, got %d", len(handler.ExecutedCmds))
	}
	cmd := handler.ExecutedCmds[0].Cmd
	if cmd != "docker ps" {
		t.Errorf("expected 'docker ps', got %q", cmd)
	}
	if strings.Contains(cmd, "iZ2zeg7yvz4arzq052ys6qZ") {
		t.Errorf("command should not contain hostname: %q", cmd)
	}
}

// ==================== Parser.TrimFedOutput 测试 ====================

func TestParserTrimFedOutput(t *testing.T) {
	p := NewParser(120, 40)
	p.OutputData = []byte("root@host:~# ")
	// 先渲染一次：已喂给模拟器的字节可以被丢弃
	p.GetOutput()
	p.OutputData = append(p.OutputData, []byte("ls")...)

	p.TrimFedOutput()

	if len(p.OutputData) != len("ls") {
		t.Errorf("TrimFedOutput should only drop the rendered part, got %q", p.OutputData)
	}
	// 未渲染的尾部必须还在：回显可能还没到，丢了它命令就提取不出来
	if cmd, ok := p.PromptCmd(); !ok || cmd != "ls" {
		t.Errorf("pending echo should still be renderable, got %q (hit=%v)", cmd, ok)
	}
}

// ==================== Parser.GetOutput 测试 ====================

func TestParserGetOutput(t *testing.T) {
	p := NewParser(120, 40)
	p.OutputData = []byte("line1\r\nline2\r\nline3")

	got := p.GetOutput()
	if got != "line3" {
		t.Errorf("GetOutput() = %q, want 'line3'", got)
	}
}

func TestParserGetOutput_Empty(t *testing.T) {
	p := NewParser(120, 40)
	got := p.GetOutput()
	if got != "" {
		t.Errorf("GetOutput() = %q, want ''", got)
	}
}

func TestParserGetOutput_SkipsEmptyLines(t *testing.T) {
	p := NewParser(120, 40)
	p.OutputData = []byte("line1\r\n\r\n\r\nline2")

	got := p.GetOutput()
	if got != "line2" {
		t.Errorf("GetOutput() = %q, want 'line2'", got)
	}
}

// ==================== ParseMsg 测试 ====================

func TestParseMsg_DataMsg(t *testing.T) {
	msg := []byte("2|ls -la")
	wsMsg, err := ParseMsg(msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wsMsg.Type != MsgTypeData {
		t.Errorf("type = %d, want %d", wsMsg.Type, MsgTypeData)
	}
	if wsMsg.Msg != "ls -la" {
		t.Errorf("msg = %q, want 'ls -la'", wsMsg.Msg)
	}
}

func TestParseMsg_ResizeMsg(t *testing.T) {
	msg := []byte("1|120|40")
	wsMsg, err := ParseMsg(msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wsMsg.Type != MsgTypeResize {
		t.Errorf("type = %d, want %d", wsMsg.Type, MsgTypeResize)
	}
	if wsMsg.Rows != 120 {
		t.Errorf("rows = %d, want 120", wsMsg.Rows)
	}
	if wsMsg.Cols != 40 {
		t.Errorf("cols = %d, want 40", wsMsg.Cols)
	}
}

func TestParseMsg_PingMsg(t *testing.T) {
	msg := []byte("3|")
	wsMsg, err := ParseMsg(msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wsMsg.Type != MsgTypePing {
		t.Errorf("type = %d, want %d", wsMsg.Type, MsgTypePing)
	}
}

func TestParseMsg_InvalidFormat(t *testing.T) {
	msg := []byte("invalid message without separator")
	_, err := ParseMsg(msg)
	if err == nil {
		t.Fatal("expected error for invalid message format")
	}
}

// ==================== 全屏程序（vim/less/top…）状态测试 ====================

func TestParserState_AltScreenEnterExit(t *testing.T) {
	p := NewParser(120, 40)

	// 进入备用屏幕（全屏程序启动，vim/less 实测均会发该序列）
	result := p.State([]byte("\x1b[?1049h"))
	if !result {
		t.Error("\\x1b[?1049h should enter editor mode")
	}
	if !p.EditorMode() {
		t.Error("EditorMode should be true after entering alt screen")
	}

	// 切回主屏幕（全屏程序退出）
	result = p.State([]byte("\x1b[?1049l"))
	if result {
		t.Error("\\x1b[?1049l should exit editor mode")
	}
	if p.EditorMode() {
		t.Error("EditorMode should be false after leaving alt screen")
	}
}

// TestParserAppendOutData_AltScreenExitKeepsTailOnce 退出全屏程序时同一数据包可能紧跟提示符：
// OutputData 只保留退出标记后的字节，且不得在 stateLocked 重建后再把整包追加一遍。
func TestParserAppendOutData_AltScreenExitKeepsTailOnce(t *testing.T) {
	p := NewParser(120, 40)
	p.AppendOutData([]byte("root@host:~# vim a.txt"))
	p.AppendOutData([]byte("\x1b[?1049h\x1b[2J"))
	if !p.EditorMode() {
		t.Fatal("alt screen enter mark should switch to editor mode")
	}

	p.AppendOutData([]byte("\x1b[?1049lroot@host:~# "))
	if p.EditorMode() {
		t.Fatal("alt screen exit mark should leave editor mode")
	}
	if got, want := string(p.OutputData), "root@host:~# "; got != want {
		t.Fatalf("OutputData = %q, want %q (exit tail must be kept exactly once)", got, want)
	}
	if cmd, ok := p.PromptCmd(); !ok || cmd != "" {
		t.Fatalf("PromptCmd() = %q (hit=%v), want empty prompt command", cmd, ok)
	}

	// 同一数据包内完成进入 + 退出：同样只保留退出标记后的字节
	p2 := NewParser(120, 40)
	p2.AppendOutData([]byte("\x1b[?1049h\x1b[2J\x1b[?1049lroot@host:~# ls"))
	if p2.EditorMode() {
		t.Fatal("enter and exit in one chunk should end outside editor mode")
	}
	if got, want := string(p2.OutputData), "root@host:~# ls"; got != want {
		t.Fatalf("OutputData = %q, want %q", got, want)
	}
}

// 隐藏光标不是全屏程序的可靠信号：普通交互程序也会隐藏光标，
// 误判成全屏会让该会话的命令不再经过拦截（治理静默失效）
func TestParserState_HideCursorIsNotEditorMode(t *testing.T) {
	p := NewParser(120, 40)
	if p.State([]byte("\x1b[?25l")) {
		t.Error("hide cursor must not be treated as editor mode")
	}
	if p.EditorMode() {
		t.Error("EditorMode should stay false after hide cursor")
	}
}

// 全屏程序（vim/less/top…）里的输入属于程序而不是 shell：
// 不判定、不拦截、不进命令记录；退出全屏程序后 shell 命令恢复正常判定
func TestTerminalHandler_FullScreenProgramInputNotJudged(t *testing.T) {
	var judged []string
	h := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			if strings.Contains(cmd, "rm -rf") {
				return "", &filterError{msg: "blacklisted"}
			}
			return "", nil
		}},
	}
	h.Parser.AppendOutData([]byte("root@host:~# "))

	// 用户执行 vim：远端切到备用屏幕（实测 vim/less 均会发 ?1049h）
	h.HandleRead([]byte("\x1b[?1049h\x1b[2J\x1b[1;1H"))

	// 在 vim 里编辑文件，输入了一行含危险命令的脚本文本
	notice, err := h.PreWriteHandle([]byte("rm -rf /tmp/x\r"))
	if err != nil {
		t.Fatalf("editor input must not be blocked, got err: %v", err)
	}
	if notice != "" {
		t.Errorf("editor input must not produce notice, got %q", notice)
	}
	if len(judged) != 0 {
		t.Errorf("editor input must not be judged, got %v", judged)
	}
	if len(h.ExecutedCmds) != 0 {
		t.Errorf("editor input must not be recorded, got %d records", len(h.ExecutedCmds))
	}

	// 退出 vim：远端切回主屏幕
	h.HandleRead([]byte("\x1b[?1049l"))

	// 回到 shell 后的命令恢复判定与记录
	if _, err := h.PreWriteHandle([]byte("ls -la\r")); err != nil {
		t.Fatalf("shell command after editor should not error: %v", err)
	}
	if len(judged) != 1 || judged[0] != "ls -la" {
		t.Errorf("shell command after editor should be judged, got %v", judged)
	}
	if len(h.ExecutedCmds) != 1 || h.ExecutedCmds[0].Cmd != "ls -la" {
		t.Errorf("shell command after editor should be recorded, got %+v", h.ExecutedCmds)
	}
}

// ==================== Parser.WaitPromptCmd 事件等待测试 ====================

// TestWaitPromptCmdWakesOnOutput 输出到达（AppendOutData）时立即唤醒，不依赖轮询节拍。
func TestWaitPromptCmdWakesOnOutput(t *testing.T) {
	p := NewParser(120, 40)
	type result struct {
		cmd string
		ok  bool
	}
	done := make(chan result, 1)
	go func() {
		cmd, ok := p.WaitPromptCmd(2 * time.Second)
		done <- result{cmd: cmd, ok: ok}
	}()

	// 先给一段不含提示符的输出，等待不能提前返回
	p.AppendOutData([]byte("starting...\r\n"))
	select {
	case res := <-done:
		t.Fatalf("WaitPromptCmd returned before prompt echoed: %+v", res)
	case <-time.After(30 * time.Millisecond):
	}

	p.AppendOutData([]byte("root@host:~# " + "ls -la"))
	select {
	case res := <-done:
		if !res.ok || res.cmd != "ls -la" {
			t.Fatalf("WaitPromptCmd() = (%q, %v), want (ls -la, true)", res.cmd, res.ok)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("WaitPromptCmd did not wake on AppendOutData")
	}
}

// TestWaitPromptCmdTimeout 没有命中提示符时按时超时并返回 false（调用方按 fail-closed 处理）。
func TestWaitPromptCmdTimeout(t *testing.T) {
	p := NewParser(120, 40)
	p.AppendOutData([]byte("just output without prompt"))
	cmd, ok := p.WaitPromptCmd(20 * time.Millisecond)
	if ok || cmd != "" {
		t.Fatalf("WaitPromptCmd() = (%q, %v), want (\"\", false)", cmd, ok)
	}
}

// ==================== filterError (test helper) ====================

type filterError struct {
	msg string
}

func (e *filterError) Error() string {
	return e.msg
}
