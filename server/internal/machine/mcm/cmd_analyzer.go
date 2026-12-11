package mcm

import (
	"strings"
)

// ============================================================================
// 统一命令分析器
//
// 提供 shell 命令的词法分析、安全模式检测和白名单匹配能力。
// 所有命令执行入口（AI Agent、Web 终端、API RunCmd、脚本执行）共享此分析器，
// 确保命令解析逻辑一致，避免各入口各自实现导致安全策略不一致。
//
// 安全原则：
//   - 链式命令中的每一个命令段都必须独立通过白名单检测
//   - 命令替换（$()、反引号）和参数展开（${}）因无法静态分析内部命令，一律视为不安全
//   - 重定向（>、<、>>）意味着文件写入或非常规输入，视为不安全
//   - 有 shell 逃逸能力的命令（awk、find -exec、sed e 等）不应加入白名单
// ============================================================================

// WhitelistRule 白名单命令规则
type WhitelistRule struct {
	Command     string   // 命令名（如 "ls"、"cat"）
	AllowedArgs []string // 允许的参数模式（空/nil 表示所有参数都允许）
}

// Tokenize 将命令字符串分割成 tokens（导出版，供所有入口共享）
//
// 分割规则：
//   - 空白字符（空格、制表符）分隔参数
//   - 操作符字符（|、&、;、>、<、\n、\r）作为独立 token 切出
//   - 引号（单引号、双引号）内的内容保持完整
//   - 反斜杠转义下一个字符（单引号内不处理转义）
func Tokenize(cmd string) []string {
	var tokens []string
	var current strings.Builder
	inSingleQuote := false
	inDoubleQuote := false
	escaped := false

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]

		if escaped {
			current.WriteByte(ch)
			escaped = false
			continue
		}

		if ch == '\\' && !inSingleQuote {
			current.WriteByte(ch)
			escaped = true
			continue
		}

		if ch == '\'' && !inDoubleQuote {
			inSingleQuote = !inSingleQuote
			current.WriteByte(ch)
			continue
		}

		if ch == '"' && !inSingleQuote {
			inDoubleQuote = !inDoubleQuote
			current.WriteByte(ch)
			continue
		}

		if inSingleQuote || inDoubleQuote {
			current.WriteByte(ch)
			continue
		}

		if isOperatorChar(ch) {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}

			// 复合操作符必须整体切出：拆成单字符会让重定向目标变成孤儿 token，
			// 被命令名提取误当成一条命令（ls 2>&1 提出 "1"、ls &> out 提出 "out"）
			operator := matchOperator(cmd, i)
			tokens = append(tokens, operator)
			i += len(operator) - 1
			continue
		}

		if ch == ' ' || ch == '\t' {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			continue
		}

		current.WriteByte(ch)
	}

	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	return tokens
}

// NormalizeLogicalCommand 把命令文本归一化为 shell 实际执行的那一条逻辑命令。
//
// shell 的反斜杠续行会把多条物理行拼成同一条命令（bash 去掉续行反斜杠与换行后拼接），
// 判定若按原始行做，就能靠拆行绕过按整串匹配的黑名单 —— 判定单元必须等于执行单元。
//
// 同时把 CRLF 归一为 LF：远端执行前会做同样的替换，判定文本与执行文本必须一致。
// 单引号内的反斜杠+换行是字面量（shell 原样保留），不得拼接；注释里的续行符同样无效。
func NormalizeLogicalCommand(cmd string) string {
	if cmd == "" {
		return cmd
	}
	cmd = strings.ReplaceAll(cmd, "\r\n", "\n")

	// 收集续行删除区间：非字面区域里「奇数个反斜杠+换行」的最后一个反斜杠与换行。
	// 单引号内 \换行 是字面量、注释里的续行符无效，都不得拼接
	type removal struct{ start, end int }
	var removals []removal
	scanShellSyntax(cmd, func(i int, st shellScanState) bool {
		if st.inSingle || st.inComment || cmd[i] != '\\' {
			return true
		}
		if i > 0 && cmd[i-1] == '\\' {
			return true // 只从反斜杠串的起点算一次
		}
		j := i
		for j < len(cmd) && cmd[j] == '\\' {
			j++
		}
		if j < len(cmd) && cmd[j] == '\n' && (j-i)%2 == 1 {
			removals = append(removals, removal{j - 1, j + 1})
		}
		return true
	})
	if len(removals) == 0 {
		return cmd
	}

	var sb strings.Builder
	sb.Grow(len(cmd))
	ri := 0
	for i := 0; i < len(cmd); i++ {
		if ri < len(removals) && i == removals[ri].start {
			i = removals[ri].end - 1
			ri++
			continue
		}
		sb.WriteByte(cmd[i])
	}
	return sb.String()
}

// HasUnsafePattern 检测命令文本中是否包含无法静态分析或可能修改系统的不安全 shell 模式：
//   - $(...) 命令替换、`...` 反引号命令替换、${...} 参数展开（可嵌套命令替换）
//   - $'...' ANSI-C 引用（\xNN/\NNN 会被解码，字面文本与运行期实参不一致，参数级静态判定不可信）
//   - <(...) / >(...) 进程替换
//   - >、<、>> 重定向（白名单命令均为只读类，重定向意味着写文件或读非常规输入，需审批）
//
// 检测必须区分引号语境：单引号内一切皆字面量、双引号内重定向符也是字面量，
// 把 'a > b' 这类纯文本误判成重定向，会把正常复杂命令拦死；
// 而双引号内的 $()/反引号/${} 仍会真实执行，必须照常检出
func HasUnsafePattern(cmd string) bool {
	unsafe := false
	scanShellSyntax(cmd, func(i int, st shellScanState) bool {
		ch := cmd[i]
		if st.inSingle {
			return true // 单引号内一切字面量
		}
		if ch == '`' {
			unsafe = true
			return false
		}
		if ch == '$' && i+1 < len(cmd) {
			// $'...' 只在双引号外才是 ANSI-C 引用；双引号内它是字面文本，不误拦
			if cmd[i+1] == '(' || cmd[i+1] == '{' || (cmd[i+1] == '\'' && !st.inDouble) {
				unsafe = true
				return false
			}
		}
		if !st.inDouble && (ch == '>' || ch == '<') {
			unsafe = true
			return false
		}
		return true
	})
	return unsafe
}

// ShellCommandComplete 判断命令文本是否已构成 shell 会立即执行的完整命令。
// false 表示 shell 仍在等待后续输入（PS2）：未闭合引号、反斜杠续行、
// 悬挂的管道/逻辑/重定向操作符。此时判定必须等拼完整再做 ——
// 按半截命令判定，既拦不准也记不对（判定单元必须等于执行单元）。
// 注释会终结当前行的语法：# 之后即便有未闭合引号也不影响命令完整性。
func ShellCommandComplete(cmd string) bool {
	// 只去掉尾随换行（行 terminator），保留空格/制表符：
	// 行尾「反斜杠+空格」里反斜杠转义的是空格，命令立即执行，不是续行；
	// 只有反斜杠紧贴换行才是续行。而「操作符+换行」（如 "ls |\n"）shell 仍在等右侧命令
	noNL := strings.TrimRight(cmd, "\n\r")
	if strings.TrimSpace(noNL) == "" {
		return true
	}
	var lastQuoteByte byte
	var endInComment bool
	scanShellSyntax(noNL, func(i int, st shellScanState) bool {
		lastQuoteByte = 0
		if st.inSingle || st.inDouble {
			lastQuoteByte = noNL[i]
		}
		endInComment = st.inComment
		return true
	})
	if lastQuoteByte != 0 {
		return false // 引号未闭合（跨行引号 shell 继续等待）
	}
	// 注释里的反斜杠是字面量，不构成续行
	if !endInComment && trailingBackslashes(noNL)%2 == 1 {
		return false
	}
	// 悬挂操作符判定要去掉尾随空白：操作符后跟空格 shell 仍在等待
	run := trailingOpRun(strings.TrimRight(noNL, " \t"))
	switch run {
	case "", "&", ";", ";;", ";&", ";;&":
		// 词结尾、单个 & 后台执行、分号类：命令完整
		return true
	}
	if strings.ContainsAny(run, "<>") {
		return false // 重定向缺目标（>、>>、<<、&>、>|、>& …）
	}
	// 悬挂的 |、||、|&、&&：右侧命令还没来
	return false
}

// trailingBackslashes 统计文本末尾连续反斜杠个数
func trailingBackslashes(s string) int {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n
}

// trailingOpRun 取文本末尾连续的操作符字符（|&;<>）。
// 调用前须先去掉尾随空白：悬挂操作符后跟空格时 shell 仍在等待
func trailingOpRun(s string) string {
	i := len(s)
	for i > 0 && isOperatorChar(s[i-1]) {
		i--
	}
	return s[i:]
}

// IsWhitelistCommand 判断命令是否完全在给定白名单规则中，可以自动执行。
// 链式命令（;、&&、||、|、换行分隔）中的每一个命令段都必须独立通过白名单检测。
func IsWhitelistCommand(cmd string, rules []WhitelistRule) bool {
	if cmd == "" {
		return false
	}

	tokens := Tokenize(cmd)
	if len(tokens) == 0 {
		return false
	}

	segments := splitByTopLevelSeparators(tokens)
	for _, segment := range segments {
		if !validateWhitelistSegment(segment, rules) {
			return false
		}
	}
	return true
}

// ExtractCommandNames 提取命令字符串中所有命令段的命令名（去除路径前缀）。
// 用于审计日志、命令分类等场景。
func ExtractCommandNames(cmd string) []string {
	tokens := Tokenize(cmd)
	segments := splitByTopLevelSeparators(tokens)

	var names []string
	for _, segment := range segments {
		if name := extractCommandName(segment); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// ============================================================================
// 内部辅助函数
// ============================================================================

// splitByTopLevelSeparators 将 token 列表按顶层命令分隔符拆分为独立命令段。
// 仅按 ;、&&、||、|、换行 拆分（这些是真正的命令分隔符）；
// 重定向符 >、< 不作为分隔符（属于命令内部语法，由 HasUnsafePattern 检测并拦截）。
func splitByTopLevelSeparators(tokens []string) [][]string {
	var segments [][]string
	var current []string

	for _, token := range tokens {
		if isCommandSeparator(token) {
			if len(current) > 0 {
				segments = append(segments, current)
				current = nil
			}
			continue
		}
		current = append(current, token)
	}
	if len(current) > 0 {
		segments = append(segments, current)
	}
	return segments
}

// validateWhitelistSegment 验证单个命令段是否在白名单中。
// 检查顺序：1. 不安全模式检测 → 2. 命令名白名单匹配 → 3. 参数合规性校验
func validateWhitelistSegment(tokens []string, rules []WhitelistRule) bool {
	if len(tokens) == 0 {
		return true // 空段（如连续分隔符产生）视为无害
	}

	// 重组为文本做不安全模式检测（命令替换、反引号、重定向等无法静态分析内部命令）
	segmentText := strings.Join(tokens, " ")
	if HasUnsafePattern(segmentText) {
		return false
	}

	// 找命令名：跳过重定向操作符及其目标（> out ls 执行的是 ls）
	cmdIdx := -1
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if isRedirectOp(token) {
			i++ // 重定向目标是文件名，不是命令
			continue
		}
		if isEnvAssignment(token) {
			// 环境赋值前缀可劫持命令查找与执行（PATH=/evil ls、LD_PRELOAD=…），
			// 白名单命令名本身不再代表实际执行的代码，一律需审批
			return false
		}
		cmdIdx = i
		break
	}
	if cmdIdx < 0 {
		return false // 只有重定向/赋值，无命令可判
	}

	// 引号不改变命令身份："rm"、l"s" 执行的同样是 rm/ls，必须还原后匹配
	cmdName := ExtractCmdName(unquoteWord(tokens[cmdIdx]))
	if cmdName == "" {
		return false // 空词作命令名（如 '' ls），shell 会执行失败，不放行
	}

	// 在规则列表中查找匹配的命令
	for _, rule := range rules {
		if cmdName != rule.Command {
			continue
		}

		// 命令匹配成功：如果没有参数限制（AllowedArgs 为空），该命令直接通过
		if len(rule.AllowedArgs) == 0 {
			return true
		}

		// 有参数限制：仅校验第一个非选项参数（子命令），
		// 后续位置参数（包名、文件名等）不做限制。
		// 例如：yum list installed → 仅检查 "list" 是否在 allowedArgs 中
		if !validateFirstNonFlagArg(tokens[cmdIdx+1:], rule.AllowedArgs) {
			return false
		}
		return true
	}

	// 命令不在白名单中
	return false
}

// extractCommandName 从单个命令段的 tokens 中提取命令名（去除路径前缀、还原引号）。
// 跳过环境赋值前缀与重定向目标：FOO=1 rm 执行的是 rm，> out ls 执行的是 ls，
// 提取失真会让按 cmdNames 配置的策略整条漏判
func extractCommandName(tokens []string) string {
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if isRedirectOp(token) {
			i++ // 重定向目标是文件名，不是命令
			continue
		}
		if isEnvAssignment(token) || isOperator(token) {
			continue
		}
		return ExtractCmdName(unquoteWord(token))
	}
	return ""
}

// ExtractCmdName 从命令 token 中提取命令名（去除路径前缀）。
// 例如："/usr/bin/ls" → "ls"，"cat" → "cat"
func ExtractCmdName(cmdToken string) string {
	if idx := strings.LastIndex(cmdToken, "/"); idx >= 0 {
		return cmdToken[idx+1:]
	}
	return cmdToken
}

// validateFirstNonFlagArg 校验 tokens 中第一个非选项参数（子命令）是否在允许列表中。
// 选项标志（- 开头的）跳过；找到第一个非选项参数后检查是否在 allowedArgs 中。
// 后续位置参数（包名、文件名等）不做限制。
// 引号参数必须还原后参与校验而不是跳过：跳过会让 yum "install" list 的
// 真实子命令 install 隐身，拿后面的 list 冒名顶替通过校验（fail-open）
func validateFirstNonFlagArg(tokens []string, allowedArgs []string) bool {
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if isRedirectOp(token) {
			i++ // 重定向目标是文件名，不是子命令
			continue
		}
		if isOperator(token) {
			continue
		}
		word := unquoteWord(token)
		// 跳过选项标志（- 开头的）
		if strings.HasPrefix(word, "-") {
			continue
		}
		// 找到第一个非选项参数，检查是否在允许列表中
		for _, allowed := range allowedArgs {
			if word == allowed {
				return true
			}
		}
		return false // 第一个非选项参数不在允许列表中
	}
	return true // 没有非选项参数，视为通过
}

// isCommandSeparator 判断 token 是否为命令分隔符（;、&&、||、|、&、换行及 case 终结符）。
// 注意：>、< 是重定向符，不是命令分隔符。
func isCommandSeparator(token string) bool {
	if len(token) == 0 {
		return false
	}
	switch token {
	case ";", "&&", "||", "|", "&", "\n", "\r", "|&", ";;", ";&", ";;&":
		// 单个 & 也是命令分隔符（后台执行）：漏了它会让 `ls -la & rm -rf /` 落进同一段、
		// 只按首词 ls 判白名单，从而免审批后台执行 rm。isOperatorChar 早已含 &，二者必须一致。
		// |& 是 bash 的 stdout+stderr 管道；;;/;&/;;& 是 case 分支终结符，其后都是新命令
		return true
	}
	return false
}

// isOperatorChar 判断字符是否为操作符字符。
// 包含 shell 命令分隔符（;、换行）、管道/逻辑运算符（|、&）、重定向符（>、<）
func isOperatorChar(ch byte) bool {
	return ch == '|' || ch == '&' || ch == ';' || ch == '>' || ch == '<' ||
		ch == '\n' || ch == '\r'
}

// isOperator 判断 token 是否为操作符
func isOperator(token string) bool {
	if len(token) == 0 {
		return false
	}
	return isOperatorChar(token[0])
}

// matchOperator 从 cmd[i] 处匹配最长的复合操作符（调用时 cmd[i] 必为操作符字符）。
// 与 isCommandSeparator 的重定向/分隔语义配套：复合操作符整体切出，
// 避免重定向目标被拆成孤儿 token 混进命令名提取
func matchOperator(cmd string, i int) string {
	rest := cmd[i:]
	for _, op := range []string{";;&", "<<<", "<<-", "&&", "||", "|&", ">>", "<<", "&>", ">|", ">&", ";;", ";&"} {
		if strings.HasPrefix(rest, op) {
			return op
		}
	}
	return rest[:1]
}

// isRedirectOp 判断 token 是否为重定向类操作符（其后跟的是文件名/描述符，不是命令）
func isRedirectOp(token string) bool {
	switch token {
	case ">", "<", ">>", "<<", "<<<", "<<-", "&>", ">|", ">&":
		return true
	}
	return false
}

// isEnvAssignment 判断 token 是否为 shell 环境变量赋值前缀（NAME=value）
func isEnvAssignment(token string) bool {
	eq := strings.IndexByte(token, '=')
	if eq <= 0 {
		return false
	}
	name := token[:eq]
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

// unquoteWord 还原 shell 词的字面值：去掉引号、解析转义。
// "rm"、l"s"、r'm' 在 shell 里执行的同样是 rm/ls ——
// 提取命令名若不做还原，按 cmdNames 配置的策略会整条漏判
func unquoteWord(token string) string {
	var sb strings.Builder
	inSingle, inDouble := false, false
	for i := 0; i < len(token); i++ {
		ch := token[i]
		switch {
		case inSingle:
			if ch == '\'' {
				inSingle = false
			} else {
				sb.WriteByte(ch)
			}
		case ch == '\\' && !inDouble:
			if i+1 < len(token) {
				i++
				sb.WriteByte(token[i])
			}
		case ch == '\\' && inDouble:
			// 双引号内反斜杠仅对 $ ` " \ 换行 保留转义语义，其余原样保留
			if i+1 < len(token) && strings.ContainsRune("$`\"\\\n", rune(token[i+1])) {
				i++
				sb.WriteByte(token[i])
			} else {
				sb.WriteByte(ch)
			}
		case ch == '\'' && !inDouble:
			inSingle = true
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		default:
			sb.WriteByte(ch)
		}
	}
	return sb.String()
}

// shellScanState shell 词法扫描的语境状态
type shellScanState struct {
	inSingle  bool // 单引号内（一切字面量）
	inDouble  bool // 双引号内（$()/反引号/${} 仍活跃，重定向符是字面量）
	inComment bool // 注释内（到行尾为止）
}

// scanShellSyntax 按 shell 词法规则逐字节扫描命令文本，回调返回 false 时提前终止。
// 引号/转义/注释的语境判定只此一份：HasUnsafePattern、NormalizeLogicalCommand、
// ShellCommandComplete 共用，避免各自实现一套后语义漂移
func scanShellSyntax(cmd string, visit func(i int, st shellScanState) bool) {
	var st shellScanState
	wordStart := true
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if st.inComment {
			if ch == '\n' {
				st.inComment = false
				wordStart = true
			}
			if !visit(i, st) {
				return
			}
			continue
		}
		if st.inSingle {
			if ch == '\'' {
				st.inSingle = false
			}
			if !visit(i, st) {
				return
			}
			continue
		}
		if ch == '\\' && i+1 < len(cmd) {
			// 转义：反斜杠与下一字符都是字面量（双引号内仅对特殊字符生效，
			// 但无论哪种，下一字符都不再参与语法判定）
			if !visit(i, st) {
				return
			}
			i++
			wordStart = false
			if !visit(i, st) {
				return
			}
			continue
		}
		if st.inDouble {
			if ch == '"' {
				st.inDouble = false
			}
			if !visit(i, st) {
				return
			}
			continue
		}
		switch ch {
		case '\'':
			st.inSingle = true
			wordStart = false
		case '"':
			st.inDouble = true
			wordStart = false
		case '#':
			if wordStart {
				st.inComment = true
			}
		case ' ', '\t', '\n', '\r':
			wordStart = true
		default:
			if isOperatorChar(ch) {
				wordStart = true
			} else {
				wordStart = false
			}
		}
		if !visit(i, st) {
			return
		}
	}
}
