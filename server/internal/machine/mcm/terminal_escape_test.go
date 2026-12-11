package mcm

import (
	"strings"
	"testing"
)

// parseShellEscape 的识别口径
func TestParseShellEscape(t *testing.T) {
	cases := []struct {
		text string
		want string
		ok   bool
	}{
		// less/more 的 shell 转义
		{"!rm -rf /tmp/x", "rm -rf /tmp/x", true},
		{"  !ls -la  ", "ls -la", true},
		// vim 的 shell 转义
		{":!rm -rf /tmp/x", "rm -rf /tmp/x", true},
		{":! ls -la", "ls -la", true},
		{":w !cat /etc/passwd", "cat /etc/passwd", true},
		{":r !cat /etc/passwd", "cat /etc/passwd", true},
		// vim 普通模式下的过滤器命令
		{"!!sort", "!sort", true},
		// 普通编辑内容：不是 shell 转义，不能当成命令判定
		{"rm -rf /tmp/x", "", false},
		{"echo hello", "", false},
		{"", "", false},
		{":w file.txt", "", false},
		{":set nu", "", false},
	}
	for _, c := range cases {
		got, ok := parseShellEscape(c.text)
		if ok != c.ok || got != c.want {
			t.Errorf("parseShellEscape(%q) = (%q, %v), want (%q, %v)", c.text, got, ok, c.want, c.ok)
		}
	}
}

// 全屏程序里的 shell 转义必须照常判定：
// 黑名单管住了命令行，却管不住编辑器里的 shell 转义，就等于留了绕行口子
func TestTerminalHandler_ShellEscapeInEditorIsJudged(t *testing.T) {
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
	// 进入全屏程序（vim/less 实测均会切备用屏幕）
	h.HandleRead([]byte("\x1b[?1049h\x1b[2J\x1b[1;1H"))

	// vim 的 ":!rm -rf /tmp/x"：要判定、要拦
	_, err := h.PreWriteHandle([]byte(":!rm -rf /tmp/x\r"))
	if err == nil {
		t.Fatal("编辑器里的 shell 转义必须被拦截")
	}
	if !strings.Contains(err.Error(), "rm -rf /tmp/x") {
		t.Errorf("拦截提示必须带命令原文: %v", err)
	}
	if len(judged) != 1 || judged[0] != "rm -rf /tmp/x" {
		t.Errorf("判定文本=%v, want [rm -rf /tmp/x]", judged)
	}
	// 被拦的命令要留痕
	if len(h.ExecutedCmds) != 1 || !h.ExecutedCmds[0].Blocked {
		t.Errorf("被拦截的转义命令应留痕: %+v", h.ExecutedCmds)
	}

	// 编辑器里的普通文本：不能被当成命令判定，也不能留痕
	judged = nil
	if _, err := h.PreWriteHandle([]byte("rm -rf /tmp/y\r")); err != nil {
		t.Fatalf("编辑器里的普通文本不该被拦: %v", err)
	}
	if len(judged) != 0 {
		t.Errorf("编辑器里的普通文本不该进入判定: %v", judged)
	}
	if len(h.ExecutedCmds) != 1 {
		t.Errorf("编辑器里的普通文本不该留痕: %+v", h.ExecutedCmds)
	}
}

// 命令记录变更必须逐条回调，且每次都是全量快照
func TestTerminalHandler_OnCmdRecordedSnapshot(t *testing.T) {
	var snapshots [][]*ExecutedCmd
	h := &TerminalHandler{
		Parser:  NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) { return "", nil }},
	}
	h.OnCmdRecorded = func(cmds []*ExecutedCmd) {
		snapshots = append(snapshots, cmds)
	}

	_, _ = h.PreWriteHandle([]byte("ls -la\r"))
	_, _ = h.PreWriteHandle([]byte("pwd\r"))

	if len(snapshots) != 2 {
		t.Fatalf("回调次数=%d, want 2", len(snapshots))
	}
	if len(snapshots[0]) != 1 || snapshots[0][0].Cmd != "ls -la" {
		t.Errorf("首个快照=%+v", snapshots[0])
	}
	if len(snapshots[1]) != 2 || snapshots[1][1].Cmd != "pwd" {
		t.Errorf("第二个快照=%+v", snapshots[1])
	}
}
