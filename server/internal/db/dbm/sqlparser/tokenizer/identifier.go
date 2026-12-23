package tokenizer

import "strings"

// IdentQuoting 方言的标识符引用规则，是词法识别、去引用与 SQL 引用生成的单一真源。
//
// 词法/解析侧通过 DialectConfig 嵌入使用，SQL 生成与元数据引用通过 dbi.Quoter 嵌入使用。
// 新增或调整某方言的引用符只需修改该方言 sqlparser/<dialect>/config.go 中的 IdentQuoting 声明，
// 识别、去引用、引用生成自动共用同一份能力位，不在各层分别维护引用符清单。
type IdentQuoting struct {
	// Prefix/Suffix 生成 SQL 时首选的一对标识符引用符
	// （如 MySQL 反引号、SQL Server 方括号、标准 SQL 双引号）
	Prefix byte
	Suffix byte

	// BacktickAsIdentifier 反引号是否为标识符引用符（`...`，内部反引号双写转义）
	BacktickAsIdentifier bool

	// DoubleQuoteAsIdentifier 双引号在词法中归类为标识符（true）还是字符串字面量（false）。
	// MySQL 系词法默认把 "..." 当字符串，但 ANSI_QUOTES 会话模式下它是标识符，
	// 因此 UnquoteIdent 对支持反引号的方言也按候选接受 "..."（见 UnquoteIdent）
	DoubleQuoteAsIdentifier bool

	// BracketQuote 方括号是否为标识符引用符（[...]，内部 ] 用 ]] 转义）
	BracketQuote bool
}

// UnquoteIdent 解码单个标识符：仅当文本被本方言允许的标识符引用符完整包裹时去壳，
// 并按 SQL 双写规则还原内部转义的引用符（双引号双写、反引号双写、方括号 ]]）。
// 不是完整引用形态（裸名、首尾不成对）、空串、未配置任何引用符或单引号字符串字面量时原样返回。
// 双引号在标准 SQL 方言中由 DoubleQuoteAsIdentifier 开启，在支持反引号的方言中按
// ANSI_QUOTES 候选接受；单引号是字符串起始符不是标识符引用符，始终不剥离。
func (q IdentQuoting) UnquoteIdent(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return s
	}
	open, closeCh := s[0], s[len(s)-1]
	switch {
	case open == '"' && closeCh == '"' && (q.DoubleQuoteAsIdentifier || q.BacktickAsIdentifier):
		return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
	case open == '`' && closeCh == '`' && q.BacktickAsIdentifier:
		return strings.ReplaceAll(s[1:len(s)-1], "``", "`")
	case open == '[' && closeCh == ']' && q.BracketQuote:
		return strings.ReplaceAll(s[1:len(s)-1], "]]", "]")
	}
	return s
}

// NextNameToken 从 start 起取名称 token（跳过 IF/NOT/EXISTS 修饰），
// 对 schema.name 限定形态返回点号后的末段名称 token 及其后位置。
func NextNameToken(tokens []Token, start int) (Token, int, bool) {
	i := start
	for i < len(tokens) && tokens[i].IsKeyword("IF", "NOT", "EXISTS") {
		i++
	}
	if i >= len(tokens) || !tokens[i].IsNameToken() {
		return Token{}, i, false
	}
	for i+2 < len(tokens) && tokens[i+1].Value == "." && tokens[i+2].IsNameToken() {
		i += 2
	}
	return tokens[i], i + 1, true
}

// SpliceToken 用 replacement 替换 sqlText 中 tok 对应的原文区间；区间非法时原样返回。
func SpliceToken(sqlText string, tok Token, replacement string) string {
	if tok.Pos < 0 || tok.Pos > tok.End || tok.End > len(sqlText) {
		return sqlText
	}
	return sqlText[:tok.Pos] + replacement + sqlText[tok.End:]
}
