package tokenizer

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tokenizer 将 SQL 字符串拆分为 Token 序列
type Tokenizer struct {
	sql     string
	pos     int
	length  int
	config  DialectConfig
	Tokens  []Token
	current int
}

// New 创建一个新的 Tokenizer
func New(sql string, config DialectConfig) *Tokenizer {
	t := &Tokenizer{
		sql:    sql,
		pos:    0,
		length: len(sql),
		config: config,
		Tokens: make([]Token, 0),
	}
	t.tokenize()
	// 追加 EOF token
	t.Tokens = append(t.Tokens, Token{Type: TokenEOF, Value: "", Pos: t.length, End: t.length})
	return t
}

// tokenize 执行词法分析
func (t *Tokenizer) tokenize() {
	for t.pos < t.length {
		ch := t.sql[t.pos]

		// 跳过空白字符（含 Unicode 空白）
		if ch < utf8.RuneSelf {
			if isWhitespace(ch) {
				t.pos++
				continue
			}
		} else {
			r, size := utf8.DecodeRuneInString(t.sql[t.pos:])
			if unicode.IsSpace(r) {
				t.pos += size
				continue
			}
		}

		// 行注释（-- 与 #）：双横线是否要求后随空白由方言能力表决定（mysql 中 1--2 是减法而非注释）
		if t.config.IsLineCommentStart(t.sql, t.pos) {
			t.skipLineComment()
			continue
		}

		// 块注释 /* */：PG 系支持嵌套
		if t.config.IsBlockCommentStart(t.sql, t.pos) {
			t.skipBlockComment()
			continue
		}

		// 带前缀的字符串字面量：PG E'...'、各方言 N'...'、X'...' / B'...'
		if t.readPrefixedQuoted() {
			continue
		}

		// 字符串字面量与引用标识符（'..' ".." `..` [..] q'[..]'）
		if t.readQuotedRegion(ch) {
			continue
		}

		// 数字（含 .5 形态）
		if isDigit(ch) || (ch == '.' && t.pos+1 < t.length && isDigit(t.sql[t.pos+1])) {
			t.readNumber()
			continue
		}

		// $：dollar-quote 或位置参数 $1
		if ch == '$' {
			if t.readDollarQuote() {
				continue
			}
			if t.pos+1 < t.length && isDigit(t.sql[t.pos+1]) {
				t.readDollarParameter()
				continue
			}
			// 孤立的 $ 不作未识别丢弃：归入标识符片段之外的运算符/参数，保持后续 token 边界正确
			t.pos++
			continue
		}

		// 标识符或关键字（Unicode 字母、_、@，非哈希注释方言的 # 临时表前缀）
		if t.isIdentStartAt(t.pos) {
			t.readIdentifierOrKeyword()
			continue
		}

		// 运算符和标点符号
		if t.isOperatorStartAt(t.pos) {
			t.readOperator()
			continue
		}

		if isPunctuation(ch) {
			t.Tokens = append(t.Tokens, Token{
				Type:  TokenPunctuation,
				Value: string(ch),
				Pos:   t.pos,
				End:   t.pos + 1,
			})
			t.pos++
			continue
		}

		// 未知字符按 rune 跳过，避免切断多字节字符
		if ch >= utf8.RuneSelf {
			_, size := utf8.DecodeRuneInString(t.sql[t.pos:])
			t.pos += size
		} else {
			t.pos++
		}
	}
}

// skipLineComment 跳过一个行注释（到行尾或 EOF）
func (t *Tokenizer) skipLineComment() {
	t.pos = t.config.SkipLineComment(t.sql, t.pos)
}

// skipBlockComment 跳过一个块注释（未闭合时消费至结尾，保持词法不中断）
func (t *Tokenizer) skipBlockComment() {
	end, _ := t.config.SkipBlockComment(t.sql, t.pos)
	t.pos = end
}

// readPrefixedQuoted 读取带前缀的字符串字面量：E'...'（PG 转义串）、N'...'、X'...'、B'...'。
// 前缀必须是独立词（前一个字节不是词字符），否则列名尾字母 n/e 会误吞后续字符串。
func (t *Tokenizer) readPrefixedQuoted() bool {
	pos := t.pos
	if pos+1 >= t.length || IsWordByte(pos-1, t.sql) {
		return false
	}
	ch := t.sql[pos]
	if t.sql[pos+1] != '\'' {
		return false
	}
	switch ch {
	case 'e', 'E':
		if !t.config.EscapeStringPrefix {
			return false
		}
	case 'n', 'N', 'x', 'X', 'b', 'B':
		// 国家字符集 / 十六进制 / 位串字面量
	default:
		return false
	}
	end, _, closed := t.config.SkipQuoted(t.sql, pos+1)
	if closed {
		t.emit(TokenString, end)
		return true
	}
	// 未闭合：消费到输入末尾（宽容解析不中断，由切割器负责报告未闭合）
	t.emit(TokenString, len(t.sql))
	return true
}

// readQuotedRegion 尝试读取一个字符串字面量或引用标识符区域。
// 开闭符、双写转义、反斜杠转义、E'...' 前缀、$tag$、Oracle q'[..]'/nq/uq 等语义全部取自 DialectConfig，
// 与语句切割器共用同一套规则，避免两处实现漂移（如旧版无条件把 \ 当转义符，PG 的 'a\' 会吞掉后续 token）
func (t *Tokenizer) readQuotedRegion(ch byte) bool {
	// Oracle 系替代引用字面量：前缀词 q / nq / uq 后接 '...'；
	// 必须是词首，SkipAltQuote 内部已校验整词与词边界
	if t.config.AltQuoteLiteral && isAltQuoteLead(ch) {
		if end, _, _, ok := t.config.SkipAltQuote(t.sql, t.pos); ok {
			t.emit(TokenString, end)
			return true
		}
	}
	switch ch {
	case '\'', '"':
		// 双引号是字符串还是标识符（mysql 系 / 标准 SQL 系）由 SkipQuoted 返回的区域类型区分
	case '`':
		if !t.config.BacktickAsIdentifier {
			return false
		}
	case '[':
		if !t.config.BracketQuote {
			return false
		}
	default:
		return false
	}
	end, kind, _ := t.config.SkipQuoted(t.sql, t.pos)
	tokType := TokenString
	if kind == RegionIdentifier {
		tokType = TokenIdentifier
	}
	t.emit(tokType, end)
	return true
}

// emit 追加 [t.pos, end) 对应的 token 并推进位置
func (t *Tokenizer) emit(tokType TokenType, end int) {
	if end > t.length {
		end = t.length
	}
	t.Tokens = append(t.Tokens, Token{
		Type:  tokType,
		Value: t.sql[t.pos:end],
		Pos:   t.pos,
		End:   end,
	})
	t.pos = end
}

// readDollarQuote 读取 PostgreSQL $tag$ ... $tag$ 风格的引号内容；未命中或无结束标记时回退为普通字符
func (t *Tokenizer) readDollarQuote() bool {
	if !t.config.DollarQuote {
		return false
	}
	tag, _ := ReadDollarTag(t.sql, t.pos)
	if tag == "" {
		return false
	}
	idx := strings.Index(t.sql[t.pos+len(tag):], tag)
	if idx < 0 {
		// 开标签合法但未闭合：按字符串消费到末尾，避免把后续内容拆成散 token
		t.emit(TokenString, len(t.sql))
		return true
	}
	t.emit(TokenString, t.pos+len(tag)+idx+len(tag))
	return true
}

// readDollarParameter 读取 PostgreSQL 位置参数 $1 / $2
func (t *Tokenizer) readDollarParameter() {
	start := t.pos
	t.pos++
	for t.pos < t.length && isDigit(t.sql[t.pos]) {
		t.pos++
	}
	t.Tokens = append(t.Tokens, Token{
		Type:  TokenParameter,
		Value: t.sql[start:t.pos],
		Pos:   start,
		End:   t.pos,
	})
}

// readNumber 读取一个数字（整数、浮点数、科学计数法、十六进制/二进制前缀）
//
// 规则与真实数据库词法对齐：
//   - 小数点数最多一个，且 `1..2` 的范围运算符不被吞成单个数字；
//   - 支持 `.5` 形态；
//   - 指数标记仅在后随合法数字时才并入数字（`1e` 不会把 e 吞进数字）。
func (t *Tokenizer) readNumber() {
	start := t.pos
	// 0x / 0b 前缀
	if t.sql[t.pos] == '0' && t.pos+1 < t.length && (t.sql[t.pos+1] == 'x' || t.sql[t.pos+1] == 'X') {
		if t.pos+2 < t.length && isHexDigit(t.sql[t.pos+2]) {
			t.pos += 2
			for t.pos < t.length && isHexDigit(t.sql[t.pos]) {
				t.pos++
			}
			t.emitNumber(start)
			return
		}
	}
	if t.sql[t.pos] == '0' && t.pos+1 < t.length && (t.sql[t.pos+1] == 'b' || t.sql[t.pos+1] == 'B') {
		if t.pos+2 < t.length && (t.sql[t.pos+2] == '0' || t.sql[t.pos+2] == '1') {
			t.pos += 2
			for t.pos < t.length && (t.sql[t.pos] == '0' || t.sql[t.pos] == '1') {
				t.pos++
			}
			t.emitNumber(start)
			return
		}
	}

	if t.sql[t.pos] == '.' {
		t.pos++
		for t.pos < t.length && isDigit(t.sql[t.pos]) {
			t.pos++
		}
	} else {
		for t.pos < t.length && isDigit(t.sql[t.pos]) {
			t.pos++
		}
		// 仅当不是范围运算符 `..` 时消费小数点
		if t.pos < t.length && t.sql[t.pos] == '.' && !(t.pos+1 < t.length && t.sql[t.pos+1] == '.') {
			t.pos++
			for t.pos < t.length && isDigit(t.sql[t.pos]) {
				t.pos++
			}
		}
	}

	// 科学计数法：仅在后随至少一位数字时生效
	if t.pos < t.length && (t.sql[t.pos] == 'e' || t.sql[t.pos] == 'E') {
		next := t.pos + 1
		if next < t.length && (t.sql[next] == '+' || t.sql[next] == '-') {
			next++
		}
		if next < t.length && isDigit(t.sql[next]) {
			t.pos = next
			for t.pos < t.length && isDigit(t.sql[t.pos]) {
				t.pos++
			}
		}
	}
	t.emitNumber(start)
}

func (t *Tokenizer) emitNumber(start int) {
	t.Tokens = append(t.Tokens, Token{
		Type:  TokenNumber,
		Value: t.sql[start:t.pos],
		Pos:   start,
		End:   t.pos,
	})
}

// isIdentStartAt 下标处是否为标识符起始（Unicode 字母、_、@、非哈希注释方言的 #）
func (t *Tokenizer) isIdentStartAt(pos int) bool {
	if pos < 0 || pos >= t.length {
		return false
	}
	ch := t.sql[pos]
	if ch == '_' {
		return true
	}
	if ch == '@' {
		// @> / @? / @@ 是 PG 运算符；@@ROWCOUNT 之类的系统变量名仍归标识符
		if pos+1 >= t.length {
			return true
		}
		switch t.sql[pos+1] {
		case '>', '?':
			return false
		case '@':
			return pos+2 < t.length && t.isIdentWordRuneAt(pos+2)
		}
		return true
	}
	if ch == '#' {
		if t.config.HashLineComment {
			return false
		}
		// #> / #>> 是 PG 运算符；非哈希注释方言里 #tmp 是 MSSQL 临时表名
		if pos+1 >= t.length {
			return true
		}
		return t.isIdentWordRuneAt(pos + 1)
	}
	if ch < utf8.RuneSelf {
		return isLetter(ch)
	}
	r, _ := utf8.DecodeRuneInString(t.sql[pos:])
	return unicode.IsLetter(r)
}

// isIdentWordRuneAt 判断下标处是否为可开启标识符的字符（字母/数字/_/#/@/Unicode 字母数字）
func (t *Tokenizer) isIdentWordRuneAt(pos int) bool {
	if pos < 0 || pos >= t.length {
		return false
	}
	ch := t.sql[pos]
	if ch < utf8.RuneSelf {
		return isLetter(ch) || isDigit(ch) || ch == '_' || ch == '#' || ch == '@'
	}
	r, _ := utf8.DecodeRuneInString(t.sql[pos:])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// isIdentPartAt 下标处是否为标识符后续字符
func (t *Tokenizer) isIdentPartAt(pos int) bool {
	if pos < 0 || pos >= t.length {
		return false
	}
	ch := t.sql[pos]
	if ch == '_' || ch == '$' {
		return true
	}
	if ch == '@' {
		// 标识符内的 @ 可继续（如 user@host）；但紧邻 >/? 时让位给运算符
		if pos+1 < t.length && (t.sql[pos+1] == '>' || t.sql[pos+1] == '?') {
			return false
		}
		return true
	}
	if ch == '#' {
		if t.config.HashLineComment {
			return false
		}
		if pos+1 < t.length && t.sql[pos+1] == '>' {
			return false
		}
		return true
	}
	if ch < utf8.RuneSelf {
		return isLetter(ch) || isDigit(ch)
	}
	r, _ := utf8.DecodeRuneInString(t.sql[pos:])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// readIdentifierOrKeyword 读取标识符或关键字（支持 Unicode / 中文标识符）
func (t *Tokenizer) readIdentifierOrKeyword() {
	start := t.pos
	for t.pos < t.length {
		if !t.isIdentPartAt(t.pos) {
			break
		}
		_, size := utf8.DecodeRuneInString(t.sql[t.pos:])
		t.pos += size
	}
	// 单独一个 @ 或 # 不构成名称时仍按 token 保留（进度至少推进 1 字节）
	if t.pos == start {
		t.pos++
	}
	value := t.sql[start:t.pos]
	upper := strings.ToUpper(value)

	tokType := TokenIdentifier
	if t.config.IsKeyword(upper) {
		tokType = TokenKeyword
	} else if t.config.ExtraKeywords[upper] {
		tokType = TokenKeyword
	}

	t.Tokens = append(t.Tokens, Token{
		Type:  tokType,
		Value: value,
		Pos:   start,
		End:   t.pos,
	})
}

// multiCharOperators 多字符运算符按长度降序排列（最长匹配优先）
var multiCharOperators = []string{
	"!~*", "->>", "#>>", "<=>",
	"<=", ">=", "<>", "!=", "||", "::", "->", "=>", "..", ":=", "~*", "!~",
	"@>", "<@", "#>", "?|", "?&", "&&", "<<", ">>", "!<", "!>",
	"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "@?", "@@",
}

// isOperatorStartAt 下标处是否为运算符起始
func (t *Tokenizer) isOperatorStartAt(pos int) bool {
	if pos < 0 || pos >= t.length {
		return false
	}
	ch := t.sql[pos]
	switch ch {
	case '+', '-', '*', '/', '=', '<', '>', '!', '|', ':', '~', '%', '&', '^', '?', '#':
		return true
	case '.':
		// 仅 `..` 范围运算符（PL/SQL FOR i IN 1..n）按运算符处理，单点仍是标点
		return pos+1 < t.length && t.sql[pos+1] == '.'
	case '@':
		// @var 是标识符；@>、@?、@@ 等是 PG 运算符
		return pos+1 < t.length && (t.sql[pos+1] == '>' || t.sql[pos+1] == '?' || t.sql[pos+1] == '@')
	}
	return false
}

// readOperator 读取运算符（最长匹配）
func (t *Tokenizer) readOperator() {
	start := t.pos
	rest := t.sql[start:]
	for _, op := range multiCharOperators {
		if strings.HasPrefix(rest, op) {
			t.pos += len(op)
			t.Tokens = append(t.Tokens, Token{
				Type:  TokenOperator,
				Value: t.sql[start:t.pos],
				Pos:   start,
				End:   t.pos,
			})
			return
		}
	}
	t.pos++
	t.Tokens = append(t.Tokens, Token{
		Type:  TokenOperator,
		Value: t.sql[start:t.pos],
		Pos:   start,
		End:   t.pos,
	})
}

// Peek 预览当前 token（不移动位置）
func (t *Tokenizer) Peek() Token {
	if t.current >= len(t.Tokens) {
		return t.Tokens[len(t.Tokens)-1] // EOF
	}
	return t.Tokens[t.current]
}

// Next 返回当前 token 并移动到下一个
func (t *Tokenizer) Next() Token {
	if t.current >= len(t.Tokens) {
		return t.Tokens[len(t.Tokens)-1] // EOF
	}
	tok := t.Tokens[t.current]
	t.current++
	return tok
}

// Consume 消耗当前位置的 token（等同于 Next，为了可读性）
func (t *Tokenizer) Consume() Token {
	return t.Next()
}

// Pos 返回当前 token 索引
func (t *Tokenizer) Pos() int {
	return t.current
}

// SetPos 设置当前 token 索引
func (t *Tokenizer) SetPos(p int) {
	t.current = p
}

// Length 返回 token 总数
func (t *Tokenizer) Length() int {
	return len(t.Tokens)
}

// TokenAt 获取指定索引的 token
func (t *Tokenizer) TokenAt(idx int) Token {
	if idx < 0 || idx >= len(t.Tokens) {
		return t.Tokens[len(t.Tokens)-1]
	}
	return t.Tokens[idx]
}

// helper functions
func isWhitespace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

func isDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func isHexDigit(ch byte) bool {
	return isDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}

func isLetter(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isPunctuation(ch byte) bool {
	switch ch {
	case '(', ')', ',', ';', '.', '[', ']', '{', '}':
		return true
	}
	return false
}
