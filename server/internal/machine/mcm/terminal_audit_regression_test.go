package mcm

import (
	"strings"
	"testing"
)

// 本文件是命令提取/拦截全面审查的回归固化：每个用例对应一个曾证真的缺陷，
// 断言必须能杀掉退回旧实现的变异（fail-open / 判定失真 / 留痕失真）。

// captureHandler 构造带捕获过滤器的 handler：blockSubstr 非空时命中即拦
func captureHandler(blockSubstr string) (*TerminalHandler, *[]string) {
	var judged []string
	tf := &TerminalHandler{
		Parser: NewParser(120, 40),
		Filters: []CmdFilterFunc{func(cmd string) (string, error) {
			judged = append(judged, cmd)
			if blockSubstr != "" && strings.Contains(cmd, blockSubstr) {
				return "", &filterError{msg: "blocked by policy"}
			}
			return "", nil
		}},
	}
	tf.Parser.OutputData = []byte("root@host:~# ")
	return tf, &judged
}

// P1：LF 结尾的多行粘贴（无 CR）必须逐行判定，不能整包绕过。
// pty 行规程里 LF 直接定界一行（实测 bash 逐行执行），忽略 LF 会让拦截与留痕全部失效
func TestRegression_LFOnlyPasteIsJudged(t *testing.T) {
	tf, judged := captureHandler("")
	if _, err := tf.PreWriteHandle([]byte("ls\npwd\nwhoami\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"ls", "pwd", "whoami"}
	if len(*judged) != len(want) {
		t.Fatalf("LF 粘贴三行都必须判定, got %v", *judged)
	}
	for i, w := range want {
		if (*judged)[i] != w {
			t.Errorf("judged[%d] = %q, want %q", i, (*judged)[i], w)
		}
	}
	if len(tf.ExecutedCmds) != 3 {
		t.Fatalf("LF 粘贴三行都必须留痕, got %d", len(tf.ExecutedCmds))
	}
}

// P1 安全方向：LF 粘贴里的危险命令必须被拦
func TestRegression_LFOnlyPasteDangerousBlocked(t *testing.T) {
	tf, _ := captureHandler("rm -rf")
	if _, err := tf.PreWriteHandle([]byte("ls\nrm -rf /\n")); err == nil {
		t.Fatal("LF 粘贴里的危险命令必须被拦截")
	}
}

// P1：CRLF 是同一条行结束，不能拆成两条命令（CR 定界 + LF 空行）
func TestRegression_CRLFIsOneLine(t *testing.T) {
	tf, judged := captureHandler("")
	if _, err := tf.PreWriteHandle([]byte("ls\r\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*judged) != 1 || (*judged)[0] != "ls" {
		t.Fatalf("CRLF 必须只产生一条命令, got %v", *judged)
	}
}

// P2：行尾「反斜杠+空格」里反斜杠转义的是空格，命令立即执行，
// 不得误判为续行而把下一条命令吞进来
func TestRegression_BackslashSpaceNotContinuation(t *testing.T) {
	tf, judged := captureHandler("")
	if _, err := tf.PreWriteHandle([]byte("echo a\\ \r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := tf.PreWriteHandle([]byte("reboot\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*judged) != 2 {
		t.Fatalf("反斜杠+空格必须立即判定，下一条独立, got %v", *judged)
	}
	if (*judged)[1] != "reboot" {
		t.Errorf("第二条命令必须独立判定, got %q", (*judged)[1])
	}
}

// P3：resize 消息缺第二段不得 panic（曾直接断掉整个会话）
func TestRegression_ParseMsgResizeMissingSegment(t *testing.T) {
	msg, err := ParseMsg([]byte("1|80"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msg.Rows != 80 || msg.Cols != 80 {
		t.Errorf("缺段时行列都应兜底 80, got rows=%d cols=%d", msg.Rows, msg.Cols)
	}
}

// P4：命令名提取必须还原引号、跳过 env 前缀与重定向目标，
// 否则按 cmdNames 配置的策略整条漏判
func TestRegression_ExtractCommandNamesAccuracy(t *testing.T) {
	cases := []struct {
		cmd  string
		want []string
	}{
		{`"rm" -rf /`, []string{"rm"}},
		{`'rm' -rf /`, []string{"rm"}},
		{`l"s" -la`, []string{"ls"}},
		{`FOO=1 rm -rf /`, []string{"rm"}},
		{`ls &> out`, []string{"ls"}},
		{`ls >| out`, []string{"ls"}},
		{`ls 2>&1`, []string{"ls"}},
		{`/usr/bin/rm -rf /`, []string{"rm"}},
		{`rm -rf /; reboot`, []string{"rm", "reboot"}},
		{`echo hi | grep h`, []string{"echo", "grep"}},
		{`ls -la & rm -rf /`, []string{"ls", "rm"}}, // 单个 & 后台也是分隔符
	}
	for _, c := range cases {
		got := ExtractCommandNames(c.cmd)
		if len(got) != len(c.want) {
			t.Errorf("ExtractCommandNames(%q) = %v, want %v", c.cmd, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("ExtractCommandNames(%q)[%d] = %q, want %q", c.cmd, i, got[i], c.want[i])
			}
		}
	}
}

// P5：AllowedArgs 规则下引号子命令必须还原后校验，
// 跳过引号参数会让 yum "install" list 的真实子命令 install 隐身（fail-open）
func TestRegression_QuotedSubcommandWhitelist(t *testing.T) {
	rules := []WhitelistRule{{Command: "yum", AllowedArgs: []string{"list", "info"}}}
	cases := map[string]bool{
		`yum "install" list`: false,
		`yum 'install' info`: false,
		`yum list installed`: true,
		`yum install foo`:    false,
		`yum "list"`:         true,
	}
	for cmd, want := range cases {
		if got := IsWhitelistCommand(cmd, rules); got != want {
			t.Errorf("IsWhitelistCommand(%q) = %v, want %v", cmd, got, want)
		}
	}
}

// P5 安全方向：env 赋值前缀可劫持命令查找（PATH=/evil ls），白名单一律拒绝
func TestRegression_EnvPrefixRejectedByWhitelist(t *testing.T) {
	rules := []WhitelistRule{{Command: "ls"}}
	for _, cmd := range []string{`PATH=/evil ls`, `LD_PRELOAD=/x.so ls`, `FOO=1 ls`} {
		if IsWhitelistCommand(cmd, rules) {
			t.Errorf("env 前缀必须拒绝白名单自动执行: %q", cmd)
		}
	}
}

// P6：vim 范围过滤器与 silent 修饰符的 shell 转义必须识别（命令真实执行）
func TestRegression_ShellEscapeForms(t *testing.T) {
	cases := map[string]string{
		":%!sort":     "sort",
		":5!sort":     "sort",
		":1,5!sort":   "sort",
		":.!sort":     "sort",
		":$!sort":     "sort",
		":'<,'>!sort": "sort",
		":silent !rm": "rm",
		":sil !rm":    "rm",
		":r!sort":     "sort",
		":r !sort":    "sort",
		":w !sh":      "sh",
		":!rm -rf /":  "rm -rf /",
		"!rm -rf /":   "rm -rf /",
	}
	for text, want := range cases {
		cmd, ok := parseShellEscape(text)
		if !ok || cmd != want {
			t.Errorf("parseShellEscape(%q) = (%q, %v), want (%q, true)", text, cmd, ok, want)
		}
	}
	// 非转义写法不得误认（:w!cmd 是强制写文件，:sh 由 EditorMode 状态机接管）
	for _, text := range []string{":w!file", ":sh", ":shell", ":term", ":e file", ":%!", ":"} {
		if _, ok := parseShellEscape(text); ok {
			t.Errorf("parseShellEscape(%q) 不应识别为 shell 转义", text)
		}
	}
}

// P7：单引号内一切字面量，不得把 '$(rm)' / 'a > b' 误判不安全（过度拦截）；
// 双引号内 $()/反引号仍真实执行，必须照常检出
func TestRegression_QuotedUnsafePattern(t *testing.T) {
	safe := []string{`echo 'a > b'`, `echo '$(rm -rf /)'`, `grep 'a<b' file`, `echo "a > b"`, `echo 'a` + "`" + `b'`}
	for _, cmd := range safe {
		if HasUnsafePattern(cmd) {
			t.Errorf("单引号字面量/双引号重定向符不应判不安全: %q", cmd)
		}
	}
	unsafe := []string{`echo "a$(x)b"`, "echo \"`whoami`\"", `echo $(x)`, `echo ${X}`, `echo a > b`}
	for _, cmd := range unsafe {
		if !HasUnsafePattern(cmd) {
			t.Errorf("真实命令替换/重定向必须判不安全: %q", cmd)
		}
	}
}

// P9：heredoc 正文行是命令的输入数据，不判定也不留痕；定界符结束后恢复判定
func TestRegression_HeredocBodyNotJudged(t *testing.T) {
	tf, judged := captureHandler("rm -rf")
	if _, err := tf.PreWriteHandle([]byte("cat <<EOF\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 正文里的危险文本不是命令，不得拦截
	if _, err := tf.PreWriteHandle([]byte("rm -rf /\r")); err != nil {
		t.Fatalf("heredoc 正文不得被拦截: %v", err)
	}
	if _, err := tf.PreWriteHandle([]byte("EOF\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 定界符之后的真实命令恢复判定
	if _, err := tf.PreWriteHandle([]byte("reboot\r")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"cat <<EOF", "reboot"}
	if len(*judged) != len(want) {
		t.Fatalf("heredoc 正文与定界符都不判定, got %v", *judged)
	}
	for i, w := range want {
		if (*judged)[i] != w {
			t.Errorf("judged[%d] = %q, want %q", i, (*judged)[i], w)
		}
	}
	if len(tf.ExecutedCmds) != 2 {
		t.Fatalf("只留痕真实命令, got %d", len(tf.ExecutedCmds))
	}
}

// P9：<<- 形式正文可带前导制表符，定界符匹配须忽略前导制表符
func TestRegression_HeredocDashTabs(t *testing.T) {
	tf, judged := captureHandler("")
	_, _ = tf.PreWriteHandle([]byte("cat <<-END\r"))
	_, _ = tf.PreWriteHandle([]byte("\tsome text\r"))
	_, _ = tf.PreWriteHandle([]byte("\tEND\r"))
	_, _ = tf.PreWriteHandle([]byte("pwd\r"))
	want := []string{"cat <<-END", "pwd"}
	if len(*judged) != len(want) {
		t.Fatalf("<<- 正文与定界符都不判定, got %v", *judged)
	}
	for i, w := range want {
		if (*judged)[i] != w {
			t.Errorf("judged[%d] = %q, want %q", i, (*judged)[i], w)
		}
	}
}

// P10：跨行未闭合引号是一条命令（shell PS2 续行），必须拼完整再判，
// 不得按物理行分别判定（否则引号内的 rm 文本会被误拦，或整条命令被拆散漏判）
func TestRegression_OpenQuoteAccumulated(t *testing.T) {
	tf, judged := captureHandler("")
	_, _ = tf.PreWriteHandle([]byte("echo \"hello\r"))
	_, _ = tf.PreWriteHandle([]byte("world\"\r"))
	if len(*judged) != 1 {
		t.Fatalf("未闭合引号必须拼成一条命令再判, got %v", *judged)
	}
	if (*judged)[0] != "echo \"hello\nworld\"" {
		t.Errorf("拼接后的命令须保留内部换行, got %q", (*judged)[0])
	}
}

// P10 安全方向：跨行引号拼完整后，整条命令里的危险结构必须能被黑名单匹配
func TestRegression_OpenQuoteBlacklistMatchable(t *testing.T) {
	tf, _ := captureHandler("rm -rf /")
	_, _ = tf.PreWriteHandle([]byte("echo \"hello\r"))
	_, err := tf.PreWriteHandle([]byte("rm -rf /\"\r"))
	if err == nil {
		t.Fatal("跨行引号拼完整后命中黑名单必须拦截")
	}
}

// 两阶段记录：整包粘贴里任一条被拦，整包都不执行，
// 其余命令（无论前后）必须记为「随批丢弃」而非已执行
func TestRegression_BatchDropRecordsAllAsBlocked(t *testing.T) {
	tf, _ := captureHandler("rm -rf")
	_, err := tf.PreWriteHandle([]byte("ls\nrm -rf /\nreboot\n"))
	if err == nil {
		t.Fatal("整包里有危险命令必须拦截")
	}
	if len(tf.ExecutedCmds) != 3 {
		t.Fatalf("三条命令都要留痕, got %d", len(tf.ExecutedCmds))
	}
	for i, rec := range tf.ExecutedCmds {
		if !rec.Blocked {
			t.Errorf("整包被拦时第 %d 条不得记为已执行: %+v", i, rec)
		}
	}
	// 首条被拦命令（rm）携带实际原因，其余为随批丢弃
	if tf.ExecutedCmds[1].Reason != "blocked by policy" {
		t.Errorf("被拦命令须记实际原因, got %q", tf.ExecutedCmds[1].Reason)
	}
	if tf.ExecutedCmds[0].Reason == "blocked by policy" || tf.ExecutedCmds[2].Reason == "blocked by policy" {
		t.Errorf("非首条被拦命令应记随批丢弃原因, got %q / %q", tf.ExecutedCmds[0].Reason, tf.ExecutedCmds[2].Reason)
	}
}

// 行编辑过且跨多行：回显只有最后一行，判不出完整命令，必须 fail-closed
func TestRegression_EditedMultilineFailClosed(t *testing.T) {
	tf, _ := captureHandler("")
	// 先累积一个未闭合引号（多行），期间发生行编辑
	_, _ = tf.PreWriteHandle([]byte("echo \"hello\r"))
	_, _ = tf.PreWriteHandle([]byte("\x1b[A")) // 方向键：行编辑
	_, err := tf.PreWriteHandle([]byte("world\"\r"))
	if err == nil {
		t.Fatal("行编辑过的多行命令判不出完整内容，必须拒绝")
	}
}

// 注释里的续行符/引号是字面量，不得让命令误判为未完成而吞掉下一条
func TestRegression_CommentDoesNotContinue(t *testing.T) {
	tf, judged := captureHandler("")
	_, _ = tf.PreWriteHandle([]byte("echo hi # \" \\\r"))
	_, _ = tf.PreWriteHandle([]byte("pwd\r"))
	if len(*judged) != 2 {
		t.Fatalf("注释终结语法，下一条必须独立判定, got %v", *judged)
	}
	if (*judged)[1] != "pwd" {
		t.Errorf("第二条命令必须独立, got %q", (*judged)[1])
	}
}
