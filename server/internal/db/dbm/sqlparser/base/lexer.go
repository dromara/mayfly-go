package base

import (
	"strings"
	"unicode"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// Lexer 提供词法分析辅助方法，不包含方言相关逻辑
type Lexer struct {
	SQL    string
	Tokens []tokenizer.Token
	Pos    int
	Length int
	// config 该方言的词法能力表：语法骨架用它判定「本方言有没有这项能力」
	// （如层次查询），从而把方言差异留在配置里而不是散在分支中
	config tokenizer.DialectConfig
	// SelectParser 子查询解析回调：表达式解析遇到 (SELECT ...) 时建 SelectStmt 树，
	// 为 nil 或解析不出主体时降级为文本节点。由 NewLexer 自接线到本层的 SELECT 骨架，
	// 方言无需再各注一份闭包（骨架已只有一份实现）
	SelectParser SelectParser
	// arrayJoinTexts 本次解析中消费的 ClickHouse ARRAY JOIN 子句原文（按出现顺序），
	// 供 SELECT 骨架回填 ArrayJoin/ArrayJoinText（含 JOIN/WHERE 后两种位置）
	arrayJoinTexts []string
}

// NewLexer 创建基础词法分析器
func NewLexer(sql string, cfg tokenizer.DialectConfig) *Lexer {
	tok := tokenizer.New(sql, cfg)
	l := &Lexer{
		SQL:    sql,
		Tokens: tok.Tokens,
		Pos:    0,
		Length: len(tok.Tokens),
		config: cfg,
	}
	// 子查询解析自接线：解析不出 SELECT 主体（如 (WITH ...)）时返回 false，由表达式层降级为原文
	l.SelectParser = func() (*sqlstmt.SelectStmt, bool) {
		if !l.Current().IsKeyword("SELECT") {
			return nil, false
		}
		return l.parseSelectStatement()
	}
	return l
}

// Current 返回当前 token
func (l *Lexer) Current() tokenizer.Token {
	if l.Pos >= l.Length {
		return l.Tokens[l.Length-1] // EOF
	}
	return l.Tokens[l.Pos]
}

// Peek 预览指定偏移位置的 token
func (l *Lexer) Peek(offset int) tokenizer.Token {
	idx := l.Pos + offset
	if idx >= l.Length {
		return l.Tokens[l.Length-1]
	}
	return l.Tokens[idx]
}

// Consume 消费当前 token 并前进
func (l *Lexer) Consume() tokenizer.Token {
	if l.Pos >= l.Length {
		return l.Tokens[l.Length-1]
	}
	tok := l.Tokens[l.Pos]
	l.Pos++
	return tok
}

// ExpectValue 如果当前 token 值匹配（大小写不敏感：SQL 关键字可小写书写）则消费，否则返回当前 token
func (l *Lexer) ExpectValue(val string) tokenizer.Token {
	if strings.EqualFold(l.Current().Value, val) {
		return l.Consume()
	}
	return l.Current()
}

// SkipSemicolons 跳过分号
func (l *Lexer) SkipSemicolons() {
	for l.Current().Value == ";" {
		l.Consume()
	}
}

// SkipToNextStatement 跳过到下一个语句
func (l *Lexer) SkipToNextStatement() {
	for !l.Current().IsEOF() && l.Current().Value != ";" {
		l.Consume()
	}
	if l.Current().Value == ";" {
		l.Consume()
	}
}

// SkipParentheses 跳过一对括号及其内容
func (l *Lexer) SkipParentheses() {
	l.skipBalanced("(", ")")
}

// skipBalanced 当前位置为 open 时跳过成对的 open..close 区域（含嵌套），否则不消费。
// 支持括号/方括号/花括号，用于数组/集合字面量等表达式内部的分隔符不被打断。
func (l *Lexer) skipBalanced(open, closeVal string) {
	if l.Current().Value != open {
		return
	}
	depth := 0
	for !l.Current().IsEOF() {
		v := l.Current().Value
		if v == open {
			depth++
		}
		l.Consume()
		if v == closeVal {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

// trySkipBracketGroup 当前位置为 ( / [ / { 时整体跳过对应嵌套区域
func (l *Lexer) trySkipBracketGroup() bool {
	switch l.Current().Value {
	case "(":
		l.skipBalanced("(", ")")
		return true
	case "[":
		l.skipBalanced("[", "]")
		return true
	case "{":
		l.skipBalanced("{", "}")
		return true
	}
	return false
}

// SkipExpr 跳过整个表达式（用于 WHERE, HAVING 等）
func (l *Lexer) SkipExpr() {
	for !l.Current().IsEOF() {
		tok := l.Current()
		if l.trySkipBracketGroup() {
			continue
		}
		if l.trySkipWithinGroup() {
			continue
		}
		if tok.Value == "," || l.IsExprEnd() {
			break
		}
		l.Consume()
	}
}

// SkipCondExpr 按条件边界完整跳过表达式：on=true 时使用 ON 场景边界（含 JOIN 前缀）、
// on=false 时使用普通表达式边界。用于表达式建树失败的降级路径，保证残余 token 全部消费。
func (l *Lexer) SkipCondExpr(on bool) {
	for !l.Current().IsEOF() {
		tok := l.Current()
		if l.trySkipBracketGroup() {
			continue
		}
		if l.trySkipWithinGroup() {
			continue
		}
		if tok.Value == "," {
			break
		}
		if on {
			if l.IsCondEnd() {
				break
			}
		} else if l.IsExprEnd() {
			break
		}
		l.Consume()
	}
}

// SkipSelectItem 跳过SELECT项表达式：以顶层逗号或SELECT子句边界结束。
// 与SkipExpr的区别：JOIN前缀关键字（LEFT/RIGHT/INNER/OUTER/CROSS/NATURAL/FULL）
// 不作为边界——它们不是SQL保留字，可出现在项尾别名位置（如 AS full），
// 误判会截断项文本并使别名错乱
func (l *Lexer) SkipSelectItem() {
	for !l.Current().IsEOF() {
		tok := l.Current()
		if l.trySkipBracketGroup() {
			continue
		}
		// WITHIN GROUP (...) 属于聚合表达式本身（LISTAGG(...) WITHIN GROUP (...) AS x）：
		// 必须在列项扫描内整体跳过，否则 GROUP 会被当子句边界、别名及其后的 FROM 整段丢失
		if l.trySkipWithinGroup() {
			continue
		}
		if tok.Value == "," || l.IsSelectClauseEnd() {
			break
		}
		l.Consume()
	}
}

// SkipGroupByExpr 跳过 GROUP BY 表达式（允许逗号分隔）
func (l *Lexer) SkipGroupByExpr() {
	for !l.Current().IsEOF() {
		tok := l.Current()
		if l.trySkipBracketGroup() {
			continue
		}
		if l.trySkipWithinGroup() {
			continue
		}
		if l.IsExprEnd() || tok.Value == ";" {
			break
		}
		l.Consume()
	}
}

// CaptureSkip 执行skip函数并返回其跳过的token区间（调用前Current位置 → 调用后Current位置）
// 对应的原始SQL文本（去除首尾空白）。用于GROUP BY/HAVING等“仅跳过不建模”的表达式段落
// 回填原始文本，标记其存在性；未消费任何token或无有效区间时返回空串
func (l *Lexer) CaptureSkip(skip func()) string {
	start := 0
	if !l.Current().IsEOF() {
		start = l.Current().Pos
	}
	before := l.Pos
	skip()
	if l.Pos == before && l.Current().IsEOF() {
		return ""
	}
	end := len(l.SQL)
	if !l.Current().IsEOF() {
		end = l.Current().Pos
	}
	if end <= start {
		return ""
	}
	return strings.TrimSpace(l.SQL[start:end])
}

// SkipOrderByExpr 跳过 ORDER BY 表达式
func (l *Lexer) SkipOrderByExpr() {
	for !l.Current().IsEOF() {
		if l.Current().Value == "," {
			l.Consume()
			continue
		}
		if l.Current().IsKeyword("ASC", "DESC") {
			l.Consume()
			continue
		}
		if l.trySkipWithinGroup() {
			continue
		}
		if l.IsExprEnd() || l.Current().Value == ";" {
			break
		}
		if l.trySkipBracketGroup() {
			continue
		}
		l.Consume()
	}
}

// IsExprEnd 判断表达式是否结束（WHERE/HAVING/GROUP BY/ORDER BY等普通表达式场景）。
// 注意：不含JOIN前缀关键字（LEFT/RIGHT/FULL等）——它们不是SQL保留字，
// 在非保留字方言（oracle/dm）可作裸列名，误判会截断表达式
// （如 WHERE left = 1 AND right = 2 在left处被截断）；
// ON条件等其后可能紧跟JOIN子句的场景用 IsCondEnd
func (l *Lexer) IsExprEnd() bool {
	tok := l.Current()
	// 注意：需包含 FETCH（oracle/达梦的 FETCH FIRST n ROWS ONLY 分页子句不能被当作表达式的一部分吞掉）
	if tok.IsKeyword(exprEndKeywords...) {
		return true
	}
	// 层次子句头部同样是边界：`WHERE x = 1 START WITH ... CONNECT BY ...` 里 start 不是保留字，
	// 不当边界就会被吞进条件表达式，使层次子句从解析中消失。
	// PREWHERE/SETTINGS 是 ClickHouse 的过滤/设置子句边界：仅按方言关键字识别，
	// 其他方言里同名的普通列名（如 WHERE settings = 1）不会被误截断
	// ARRAY JOIN 也是 ClickHouse 子句边界（ARRAY 仅在 ClickHouse 登记为关键字，不会误伤其他方言）
	// WINDOW w AS (...)：WINDOW 非保留字，需按子句头词形（WINDOW <name> AS (）判定，
	// 避免把 WHERE window = 1 的同名列误当边界
	return tok.Value == ";" || tok.Value == ")" || l.isHierarchicHead() ||
		tok.IsKeyword("PREWHERE", "SETTINGS") || l.isArrayJoin() || l.isModelClauseHead() ||
		l.isWindowClauseHead() || l.isLockInShareModeHead()
}

// isModelClauseHead 判断是否为 Oracle MODEL 子句起始（MODEL + 典型子句词），
// 仅在声明 ModelClause 能力的方言生效，避免把列名 model 误当子句边界
func (l *Lexer) isModelClauseHead() bool {
	if !l.config.Supports(tokenizer.FeatureModelClause) || !l.IsWord("MODEL") {
		return false
	}
	return l.PeekIsWord(1, "DIMENSION", "PARTITION", "MEASURES", "IGNORE", "KEEP", "UNIQUE", "REFERENCE", "MAIN", "RETURN", "RULES")
}

// IsCondEnd 判断条件表达式是否结束：在 IsExprEnd 基础上额外将 JOIN 前缀关键字
// 作为边界——专用于 JOIN 的 ON 条件（ON a.id = b.id 后可能紧跟 LEFT JOIN）
func (l *Lexer) IsCondEnd() bool {
	if l.IsExprEnd() {
		return true
	}
	return l.IsJoinStart() || l.Current().IsKeyword("JOIN")
}

// IsFromClauseEnd 判断 FROM 子句是否结束
// 注意：
//   - 需包含 FETCH（oracle/达梦的 FETCH FIRST n ROWS ONLY 分页子句紧跟表引用之后，属于 FROM 子句的结束边界）
//   - 需包含 USING/FROM（多表 DML 里目标表列表与来源表列表的分界：
//     `DELETE a, b FROM t1 a JOIN t2 b ON ...`、`DELETE FROM t1 USING t2`、`UPDATE t SET ... FROM s`）
//     两者都不可能出现为裸表名或别名，加入边界集合不影响任何合法 SELECT
func (l *Lexer) IsFromClauseEnd() bool {
	tok := l.Current()
	if tok.IsKeyword(fromClauseEndKeywords...) {
		return true
	}
	// 层次子句头部也作边界：否则 `FROM t START WITH ...` 里的 start 会被当作 FROM 的第二张表。
	// PREWHERE/SETTINGS 按方言关键字判定（仅 ClickHouse 生效），避免其他方言同名表/列被误当边界；
	// MODEL 按子句头词形判定（Oracle 系），否则 `FROM t MODEL DIMENSION BY ...` 的 MODEL 会被当成第二张表。
	return tok.Value == ";" || tok.Value == ")" || l.isHierarchicHead() ||
		tok.IsKeyword("PREWHERE", "SETTINGS") || l.isWindowClauseHead() || l.isLockInShareModeHead() ||
		l.isModelClauseHead()
}

// IsSelectClauseEnd 判断是否到达 SELECT 子句末尾
func (l *Lexer) IsSelectClauseEnd() bool {
	tok := l.Current()
	// PREWHERE/SETTINGS 是 ClickHouse 的过滤/设置子句（仅注册在本方言关键字表），
	// 作为投影边界避免被当成投影表达式的一部分；
	// 集合操作词（含 Oracle 系 MINUS）与 FETCH 同样是投影边界：
	// 无 FROM 的 SELECT 1 MINUS SELECT 2 / SELECT 1 FETCH FIRST 1 ROWS ONLY 不能把边界词吞进投影
	if tok.IsKeyword("FROM", "WHERE", "GROUP", "HAVING", "ORDER", "LIMIT", "OFFSET", "INTO", "FOR",
		"PREWHERE", "SETTINGS", "FETCH") {
		return true
	}
	if l.isWindowClauseHead() || l.isLockInShareModeHead() {
		return true
	}
	for _, kw := range setOpKeywords {
		if tok.IsKeyword(kw) {
			return true
		}
	}
	return tok.Value == ";" || tok.Value == ")"
}

// IsJoinStart 判断是否为 JOIN 起始
func (l *Lexer) IsJoinStart() bool {
	return l.isJoinStartAt(0)
}

// isJoinStartAt 判断相对当前位置偏移 offset 的 token 是否为 JOIN 前缀
func (l *Lexer) isJoinStartAt(offset int) bool {
	if l.Peek(offset).IsKeyword(joinPrefixKeywords...) {
		return true
	}
	// ARRAY 不进全局关键字表：它在多数方言里可作表名/列名，只有 ClickHouse 能力表登记了 ARRAY，
	// 再按「ARRAY 关键字 + 后随 JOIN 关键字」的结构判据识别 ARRAY JOIN（避免 `FROM array JOIN t` 误判）
	return l.Peek(offset).IsKeyword("ARRAY") && l.Peek(offset+1).IsKeyword("JOIN")
}

// joinPrefixKeywords JOIN 前缀词（STRAIGHT_JOIN 只在 mysql 能力表登记，其他方言这里是标识符）
var joinPrefixKeywords = []string{"LEFT", "RIGHT", "INNER", "OUTER", "NATURAL", "CROSS", "FULL", "STRAIGHT_JOIN"}

// TextFrom 返回从 start 到当前位置的原始 SQL 文本
// 注意：start为0（语句起始）时会包含首个 token 之前的前导注释与空白，保证语句原文完整
func (l *Lexer) TextFrom(start int) string {
	if start >= l.Length {
		return ""
	}
	end := l.Pos
	if end >= l.Length {
		end = l.Length - 1
	}
	if end < start {
		end = start
	}
	startTok := l.Tokens[start]
	endTok := l.Tokens[end]
	if endTok.Type == tokenizer.TokenEOF && end > 0 {
		endTok = l.Tokens[end-1]
	}
	startPos := startTok.Pos
	if start == 0 {
		startPos = 0
	}
	if endTok.End <= startPos {
		return ""
	}
	return l.SQL[startPos:endTok.End]
}

// TextFromConsumed 返回从 start 到「最后一个已消费 token」结束的原始 SQL 文本。
// 与 TextFrom/TextFromExclusive 的区别：右边界严格取 l.Pos-1 的 End，不含尚未消费的
// 当前 token（如子查询右括号、UNION、分号），start==0 时仍保留语句前导空白/注释。
func (l *Lexer) TextFromConsumed(start int) string {
	if start < 0 {
		start = 0
	}
	if start >= l.Length {
		return ""
	}
	endIdx := l.Pos - 1
	if endIdx < start {
		return ""
	}
	if endIdx >= l.Length {
		endIdx = l.Length - 1
	}
	endTok := l.Tokens[endIdx]
	if endTok.Type == tokenizer.TokenEOF && endIdx > 0 {
		endTok = l.Tokens[endIdx-1]
	}
	startPos := l.Tokens[start].Pos
	if start == 0 {
		startPos = 0
	}
	if endTok.End <= startPos {
		return ""
	}
	return l.SQL[startPos:endTok.End]
}

// TextFromExclusive 返回从 start 到当前位置之前（不包含当前 token）的原始 SQL 文本
func (l *Lexer) TextFromExclusive(start int) string {
	if start >= l.Length {
		return ""
	}
	end := l.Pos - 1
	if end < start {
		end = start
	}
	startTok := l.Tokens[start]
	endTok := l.Tokens[end]
	if endTok.Type == tokenizer.TokenEOF && end > 0 {
		endTok = l.Tokens[end-1]
	}
	if endTok.End <= startTok.Pos {
		return ""
	}
	return l.SQL[startTok.Pos:endTok.End]
}

// ParseInt 解析整数，忽略错误
func (l *Lexer) ParseInt(s string) int {
	n := 0
	for _, ch := range s {
		if ch >= '0' && ch <= '9' {
			n = n*10 + int(ch-'0')
		}
	}
	return n
}

// Unquote 去除标识符引用符并还原双写转义。
// 识别哪些引用符、内部如何还原由方言词法能力表统一维护（tokenizer.DialectConfig.UnquoteIdent），
// 解析层不再自备一份硬编码引用符规则
func (l *Lexer) Unquote(s string) string {
	return l.config.UnquoteIdent(s)
}

// joinColumnPath 将点分标识符的 token 序列还原为去引用符后的列路径（段间用 "." 连接）。
// 必须逐段 Unquote：整体去引用会把 `u`.`phone` 的首尾引用符当成一对，误剥成 u`.`phone
func (l *Lexer) joinColumnPath(tokens []string) string {
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if tok == "." {
			continue
		}
		if seg := l.Unquote(tok); seg != "" {
			parts = append(parts, seg)
		}
	}
	return strings.Join(parts, ".")
}

// SplitDotParts 按点分割标识符，考虑引号
func (l *Lexer) SplitDotParts(text string) []string {
	var parts []string
	var current strings.Builder
	inQuote := false
	var quoteChar byte = 0
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inQuote {
			current.WriteByte(ch)
			if quoteChar == '[' {
				if ch == ']' {
					// ]] 是 ] 的双写转义（T-SQL），仍在引用内，整体保留由 Unquote 还原
					if i+1 < len(text) && text[i+1] == ']' {
						i++
						current.WriteByte(']')
						continue
					}
					inQuote = false
					quoteChar = 0
				}
				continue
			}
			if ch == quoteChar {
				if i+1 < len(text) && text[i+1] == quoteChar {
					i++
				} else {
					inQuote = false
					quoteChar = 0
				}
			}
		} else if ch == '.' {
			parts = append(parts, strings.TrimSpace(current.String()))
			current.Reset()
		} else if r := rune(ch); r != '\'' && l.config.IsQuoteStart(r) {
			// IsQuoteStart 同时覆盖字符串起始符（单引号）；标识符路径切分不把单引号视为引用符
			inQuote = true
			quoteChar = ch
			current.WriteByte(ch)
		} else {
			current.WriteByte(ch)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, strings.TrimSpace(current.String()))
	}
	return parts
}

// SplitIdentifiers 按顶层空白分割标识符/项文本；引用符（'字符串'、"标识符"、`标识符`、[标识符]）
// 与括号内部的空白不分割，避免带空格的引用标识符被误当成隐式别名
func (l *Lexer) SplitIdentifiers(text string) []string {
	var parts []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			parts = append(parts, current.String())
			current.Reset()
		}
	}
	var quote byte // 当前引用符：'"' / '\'' 字符串 / '`' / '[' 标识符
	depth := 0
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if quote != 0 {
			current.WriteByte(ch)
			closeCh := quote
			if quote == '[' {
				closeCh = ']'
			}
			// 字符串反斜杠转义
			if quote == '\'' && ch == '\\' && i+1 < len(text) {
				i++
				current.WriteByte(text[i])
				continue
			}
			if ch == closeCh {
				// 双写闭合符（'' / "" / `` / ]]）仍在引用内
				if i+1 < len(text) && text[i+1] == closeCh {
					i++
					current.WriteByte(text[i])
					continue
				}
				quote = 0
			}
			continue
		}
		switch ch {
		case ' ', '\t', '\n', '\r':
			// 括号内与引用内的空白不分割（如 u.[user name]、"user name"、fun('a b')）
			if depth > 0 {
				current.WriteByte(ch)
			} else {
				flush()
			}
		case '(':
			depth++
			current.WriteByte(ch)
		case ')':
			if depth > 0 {
				depth--
			}
			current.WriteByte(ch)
		case '\'', '"', '`', '[':
			quote = ch
			current.WriteByte(ch)
		default:
			current.WriteByte(ch)
		}
	}
	flush()
	return parts
}

// ExtractColumnName 从文本中提取列名（不带表前缀）
func (l *Lexer) ExtractColumnName(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	parts := l.SplitDotParts(text)
	if len(parts) >= 2 {
		return l.Unquote(parts[len(parts)-1])
	}
	return l.Unquote(text)
}

// findTopLevelAS 查找括号深度为0且不在单引号字符串字面量内的最后一个AS关键字位置（返回-1表示无）。
// 直接LastIndex" AS "会把 CAST(x AS CHAR) 等函数内部AS误判为列别名
func findTopLevelAS(text string) int {
	depth := 0
	var quote byte // 当前引用区域：' 字符串 / " ` [ 标识符
	last := -1
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if quote != 0 {
			closeCh := quote
			if quote == '[' {
				closeCh = ']'
			}
			if quote == '\'' && ch == '\\' && i+1 < len(text) {
				i++
				continue
			}
			if ch == closeCh {
				if i+1 < len(text) && text[i+1] == closeCh {
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '[':
			quote = '['
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && isASKeywordAt(text, i) {
				last = i
			}
		}
	}
	return last
}

// isASKeywordAt 判断text[i:]是否为独立的AS关键字（前非标识符字符，后跟空白）
func isASKeywordAt(text string, i int) bool {
	if i+2 > len(text) || !strings.EqualFold(text[i:i+2], "AS") {
		return false
	}
	if i > 0 && isIdentByte(text[i-1]) {
		return false
	}
	if i+2 >= len(text) {
		return false
	}
	next := text[i+2]
	return next == ' ' || next == '\t' || next == '\n' || next == '\r'
}

// isIdentByte 是否为标识符字符字节（字母/数字/下划线，含多字节UTF8高位字节）
func isIdentByte(b byte) bool {
	return b == '_' || b >= 0x80 || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// ClassifySelectItem 依据列项文本与别名判定 SelectItem 的 Kind 与 TableAlias。
// 各方言解析器统一调用，保证跨方言的 Kind 语义一致（调用方可直接依赖 IsStar()/Kind，无需再做文本启发式判定）：
//   - "*" / "t.*" → Star（t.* 记录去引用后的表别名）
//   - 主体不是「点分标识符路径」的表达式（括号、运算符、类型转换、JSON/算术/一元运算等）→ Expr
//   - 纯标识符路径 → Column；限定列（u.phone / db.t.col / "u"."PHONE"）记录 TableAlias（倒数第二段，去引用）
//
// 表达式必须归入 Expr：若把 phone::text / amount+1 / data->>'phone' 误判为 Column 并把整串
// 当列名，列级 ACL 按 ColumnName 查授权时会匹配不到真实列而放行，形成绕过。
func (l *Lexer) ClassifySelectItem(text, alias string) (sqlstmt.SelectItemKind, string) {
	body := extractColumnBody(text, alias)
	if body == "*" {
		return sqlstmt.SelectItemStar, ""
	}
	if strings.HasSuffix(body, ".*") {
		prefix := strings.TrimSpace(strings.TrimSuffix(body, ".*"))
		parts := l.SplitDotParts(prefix)
		if len(parts) == 0 {
			return sqlstmt.SelectItemStar, ""
		}
		last := strings.TrimSpace(parts[len(parts)-1])
		if l.isQuotedIdentPart(last) || isSimpleUnquotedIdent(last) {
			return sqlstmt.SelectItemStar, l.Unquote(last)
		}
		return sqlstmt.SelectItemStar, l.Unquote(prefix)
	}
	parts := l.SplitDotParts(body)
	if len(parts) == 0 {
		return sqlstmt.SelectItemExpr, ""
	}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || (!l.isQuotedIdentPart(part) && !isSimpleUnquotedIdent(part)) {
			return sqlstmt.SelectItemExpr, ""
		}
	}
	if len(parts) < 2 {
		return sqlstmt.SelectItemColumn, ""
	}
	return sqlstmt.SelectItemColumn, l.Unquote(strings.TrimSpace(parts[len(parts)-2]))
}

// isQuotedIdentPart 判断一个分段是否为当前方言允许的完整引用标识符（含双写转义在内的成对引用符）
func (l *Lexer) isQuotedIdentPart(s string) bool {
	if len(s) < 2 {
		return false
	}
	open, closeCh := s[0], s[len(s)-1]
	switch {
	case open == '"' && closeCh == '"' && (l.config.DoubleQuoteAsIdentifier || l.config.BacktickAsIdentifier):
		return true
	case open == '`' && closeCh == '`' && l.config.BacktickAsIdentifier:
		return true
	case open == '[' && closeCh == ']' && l.config.BracketQuote:
		return true
	}
	return false
}

// isSimpleUnquotedIdent 判断是否为裸标识符（Unicode 字母/下划线起始，后接字母/数字/下划线/$/组合记号）
func isSimpleUnquotedIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if r != '_' && !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			return false
		}
	}
	return true
}

// extractColumnBody 剔除列项文本尾部的别名（AS或隐式别名），返回列主体
func extractColumnBody(text, alias string) string {
	body := strings.TrimSpace(text)
	if alias == "" || !strings.HasSuffix(body, alias) {
		return body
	}
	body = strings.TrimSpace(body[:len(body)-len(alias)])
	// 仅当 AS 是独立词（前有空白或整段就是 AS）时才剥离，避免把列名尾部字母误当 AS
	if len(body) >= 2 && strings.EqualFold(body[len(body)-2:], "AS") &&
		(len(body) == 2 || body[len(body)-3] == ' ' || body[len(body)-3] == '\t' || body[len(body)-3] == '\n' || body[len(body)-3] == '\r') {
		body = strings.TrimSpace(body[:len(body)-2])
	}
	return body
}

// ExtractColumnAndAlias 从列文本中提取列名和别名
func (l *Lexer) ExtractColumnAndAlias(text string) (string, string) {
	if idx := findTopLevelAS(text); idx >= 0 {
		colPart := strings.TrimSpace(text[:idx])
		aliasPart := strings.TrimSpace(text[idx+2:])
		return l.ExtractColumnName(colPart), aliasPart
	}
	parts := l.SplitIdentifiers(text)
	if len(parts) >= 2 {
		lastPart := parts[len(parts)-1]
		beforeLast := strings.TrimSpace(text[:len(text)-len(lastPart)])
		// 隐式别名必须同时满足：末段是合法别名标识符，且前缀确实以可结束表达式的内容收尾。
		// 否则会把 `a + b` 的 b、`CASE ... END` 的 END、`INTERVAL '1' DAY` 的 DAY 误当别名。
		if l.validImplicitAlias(lastPart) && canEndExprForAlias(beforeLast) {
			return l.ExtractColumnName(beforeLast), strings.TrimSpace(lastPart)
		}
	}
	return l.ExtractColumnName(text), ""
}

// implicitAliasStopWords 不可作为隐式别名的结构/单位词（多数未登记为全局关键字）
var implicitAliasStopWords = map[string]bool{
	"DAY": true, "DAYS": true, "YEAR": true, "YEARS": true,
	"MONTH": true, "MONTHS": true, "HOUR": true, "HOURS": true,
	"MINUTE": true, "MINUTES": true, "SECOND": true, "SECONDS": true,
	"WEEK": true, "WEEKS": true, "QUARTER": true, "QUARTERS": true,
	"MICROSECOND": true, "MILLISECOND": true, "NANOSECOND": true,
	"TIME": true, "ZONE": true, "AT": true, "OVER": true, "PARTITION": true,
	"RANGE": true, "GROUPS": true, "UNBOUNDED": true, "PRECEDING": true,
	"FOLLOWING": true, "CURRENT": true, "LAST": true, "NULLS": true,
	"ONLY": true, "WITHOUT": true, "VARYING": true, "PRECISION": true,
	"EXCLUDE": true, "OTHERS": true,
}

// implicitAliasDanglingWords 不能作为表达式结尾的悬挂词（出现在隐式别名前缀末尾时说明仍在表达式中）
var implicitAliasDanglingWords = map[string]bool{
	"CASE": true, "WHEN": true, "THEN": true, "ELSE": true,
	"AND": true, "OR": true, "NOT": true, "IN": true, "BETWEEN": true,
	"LIKE": true, "IS": true, "ESCAPE": true, "INTERVAL": true, "AT": true,
	"TIME": true, "ZONE": true, "OVER": true, "PARTITION": true,
	"ROWS": true, "RANGE": true, "GROUPS": true, "PRECEDING": true,
	"FOLLOWING": true, "CURRENT": true, "UNBOUNDED": true, "BY": true,
	"DISTINCT": true, "ALL": true, "COLLATE": true, "FILTER": true,
	"WITHIN": true, "AS": true, "FROM": true, "SELECT": true,
}

// validImplicitAlias 判断末段文本是否可作为隐式别名（引用标识符或非关键字/非单位词裸标识符）
func (l *Lexer) validImplicitAlias(part string) bool {
	part = strings.TrimSpace(part)
	if part == "" {
		return false
	}
	if l.isQuotedIdentPart(part) {
		return true
	}
	if !isSimpleUnquotedIdent(part) {
		return false
	}
	upper := strings.ToUpper(part)
	return !l.config.IsKeyword(upper) && !implicitAliasStopWords[upper]
}

// canEndExprForAlias 判断隐式别名前缀是否以可结束表达式的内容收尾
// （标识符/字面量结尾/右括号/引号等，而非运算符或悬挂关键词）
func canEndExprForAlias(prefix string) bool {
	p := strings.TrimSpace(prefix)
	if p == "" {
		return false
	}
	last := p[len(p)-1]
	if last == ')' || last == ']' || last == '\'' || last == '"' || last == '`' || last == '?' {
		return true
	}
	if !isIdentByte(last) && last != '$' {
		return false
	}
	end := len(p)
	start := end
	for start > 0 && (isIdentByte(p[start-1]) || p[start-1] == '$') {
		start--
	}
	word := strings.ToUpper(p[start:end])
	if word == "" {
		return false
	}
	return !implicitAliasDanglingWords[word]
}

// TrimTrailingComma 去除尾部逗号
func TrimTrailingComma(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ",") {
		return strings.TrimSpace(s[:len(s)-1])
	}
	return s
}

// wordIs 按**词值**（大小写不敏感）判断当前 token 是否为指定词。
//
// 与 IsKeyword 的分工：IsKeyword 只认已登记到方言关键字表的保留字；而 APPLY / ARRAY /
// USE / INDEX 这类位置性词在多数方言里不是保留字（`USE` 还能是库名），登记进关键字表会
// 污染名称位。这类词只在特定结构位置判定，用词值比较 + 结构上下文，不登记关键字。
func (l *Lexer) wordIs(words ...string) bool {
	return l.wordIsAt(0, words...)
}

// wordIsAt 判断相对当前位置偏移 offset 的 token 词值；仅对标识符/关键字生效。
func (l *Lexer) wordIsAt(offset int, words ...string) bool {
	tok := l.Peek(offset)
	if tok.Type != tokenizer.TokenKeyword && tok.Type != tokenizer.TokenIdentifier {
		return false
	}
	for _, w := range words {
		if strings.EqualFold(tok.Value, w) {
			return true
		}
	}
	return false
}

// isArrayJoin ClickHouse 的 ARRAY JOIN 子句起始（右侧是数组列表达式，不是表）。
func (l *Lexer) isArrayJoin() bool {
	return l.Current().IsKeyword("ARRAY") && l.Peek(1).IsKeyword("JOIN")
}

// isWindowClauseHead 判断当前位置是否为 WINDOW 定义子句头（WINDOW w AS (...), ...）。
// WINDOW 在各方言均不是必须登记的关键字（也可作列名），故按结构词形判定：
// WINDOW 后接名称 token、AS、左括号，避免 `WHERE window = 1` 被误当子句边界。
func (l *Lexer) isWindowClauseHead() bool {
	return l.isWindowClauseHeadAt(0)
}

// isWindowClauseHeadAt 判断相对当前位置偏移 offset 是否为 WINDOW 定义子句头
func (l *Lexer) isWindowClauseHeadAt(offset int) bool {
	if !l.peekIsWordAt(offset, "WINDOW") {
		return false
	}
	name := l.Peek(offset + 1)
	if name.Type != tokenizer.TokenIdentifier && name.Type != tokenizer.TokenKeyword && name.Type != tokenizer.TokenString {
		return false
	}
	return l.peekIsWordAt(offset+2, "AS") && l.Peek(offset+3).Value == "("
}

// isLockInShareModeHead 判断当前位置是否为 LOCK IN SHARE MODE 行锁子句头。
// 必须四词完整匹配，避免 `WHERE lock IN (1, 2)` 的同名列被误当子句边界。
func (l *Lexer) isLockInShareModeHead() bool {
	return l.isLockInShareModeHeadAt(0)
}

// isLockInShareModeHeadAt 判断相对当前位置偏移 offset 是否为 LOCK IN SHARE MODE 起始
func (l *Lexer) isLockInShareModeHeadAt(offset int) bool {
	return l.peekIsWordAt(offset, "LOCK") && l.peekIsWordAt(offset+1, "IN") &&
		l.peekIsWordAt(offset+2, "SHARE") && l.peekIsWordAt(offset+3, "MODE")
}

// trySkipWithinGroup 消费有序集合聚合的 WITHIN GROUP (...) 投影修饰。
// 仅在「WITHIN GROUP (」结构同时成立时生效：普通列名/别名 within 后不接 GROUP(
// 时不受影响，因此无需把 WITHIN 登记为所有方言的关键字。
func (l *Lexer) trySkipWithinGroup() bool {
	if !l.wordIs("WITHIN") || !l.wordIsAt(1, "GROUP") || l.Peek(2).Value != "(" {
		return false
	}
	l.Consume() // WITHIN
	l.Consume() // GROUP
	l.SkipParentheses()
	return true
}
