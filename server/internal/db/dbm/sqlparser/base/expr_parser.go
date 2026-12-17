package base

// 表达式解析器：Pratt（优先级爬升）解析，将 WHERE/HAVING/ON 等条件表达式
// 解析为 sqlstmt.ExprNode AST。
//
// 设计要点：
//   - 运算符优先级集中在 infixPrecedence 表，新运算符通过 RegisterInfixOp 注册
//     （开闭原则：无需修改解析循环）
//   - 解析失败一律返回 ok=false 并由调用方恢复Pos降级为文本跳过（完整消费到子句边界，
//     不得只跳过已解析片段留下残余 token），保证「宽容解析」语义：任何SQL不会因表达式建树
//     失败而截断后续 JOIN/ORDER/LIMIT 子句
//   - 子句边界（FROM/WHERE/GROUP...）直接终止解析，边界语义复用 IsExprEnd/IsCondEnd

import (
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// 优先级命名常量：infixPrecedence 表的语义档位，供解析逻辑引用避免魔法数字
const (
	precLogicalOr  = 1
	precLogicalAnd = 2
	precComparison = 3
	precConcat     = 4
	precBitwise    = 5
	precAdditive   = 6
	precMultiplic  = 7
	precCast       = 8
	precUnarySign  = 9 // 一元+/-绑定最紧
)

// infixPrecedence 二元运算符优先级表（值越大绑定越紧，同值左结合）
var infixPrecedence = map[string]int{
	"OR":  precLogicalOr,
	"AND": precLogicalAnd,
	// 比较、匹配与谓词类
	"=": precComparison, "!=": precComparison, "<>": precComparison, "<": precComparison, "<=": precComparison, ">": precComparison, ">=": precComparison,
	"<=>":  precComparison,
	"LIKE": precComparison, "ILIKE": precComparison, "RLIKE": precComparison, "REGEXP": precComparison, "SIMILAR": precComparison,
	"~": precComparison, "~*": precComparison, "!~": precComparison, "!~*": precComparison,
	"IN": precComparison, "BETWEEN": precComparison, "IS": precComparison,
	// JSON / 包含 / 存在
	"->": 5, "->>": 5, "#>": 5, "#>>": 5, "@>": precComparison, "<@": precComparison,
	"?": precComparison, "?|": precComparison, "?&": precComparison, "&&": precBitwise,
	// 拼接
	"||": precConcat,
	// 位运算
	"&": precBitwise, "|": precBitwise, "^": precBitwise, "#": precBitwise, "<<": precBitwise, ">>": precBitwise,
	// 算术
	"+": precAdditive, "-": precAdditive, "*": precMultiplic, "/": precMultiplic, "%": precMultiplic,
	// pg 类型转换（后缀二元，最高）
	"::": precCast,
}

// RegisterInfixOp 注册新的二元运算符优先级（扩展点：新方言/新运算符无需改动解析循环）
func RegisterInfixOp(op string, precedence int) {
	infixPrecedence[strings.ToUpper(op)] = precedence
}

// SelectParser 子查询解析回调类型：由方言 Parser 注入到 Lexer 实例
// （parseSelect 的包装），使子查询可建 SelectStmt 树；为 nil 时子查询降级为文本节点
type SelectParser func() (*sqlstmt.SelectStmt, bool)

// ParseCondExpr 解析条件表达式（WHERE/HAVING/ON）为 Expr：尽力建树（Root），
// 失败时恢复 Pos 并完整跳过到子句边界，降级为纯文本。
// on=true 时使用 ON 场景边界（其后可能紧跟 JOIN 子句）。
func (l *Lexer) ParseCondExpr(on bool) *sqlstmt.Expr {
	start := l.Pos
	root, ok := l.parseExprPrec(0, on)
	// 必须完整消费到子句边界才算解析成功：部分建树后在未建模 token 处停下会留下残余，
	// 导致后续 JOIN/ORDER/LIMIT 丢失、Text 截断、列引用只收前半段
	if ok && l.Pos > start && l.atCondBoundary(on) {
		return &sqlstmt.Expr{Text: l.TextFromExclusive(start), Root: root}
	}
	l.Pos = start
	l.SkipCondExpr(on)
	return &sqlstmt.Expr{Text: l.TextFromExclusive(start)}
}

// atCondBoundary 表达式是否到达子句边界（on场景额外含JOIN前缀）
func (l *Lexer) atCondBoundary(on bool) bool {
	if l.Current().IsEOF() {
		return true
	}
	if on {
		return l.IsCondEnd()
	}
	return l.IsExprEnd()
}

// parseExprPrec Pratt主循环：解析优先级 >= minPrec 的中缀链
func (l *Lexer) parseExprPrec(minPrec int, on bool) (sqlstmt.ExprNode, bool) {
	exprStart := l.Pos
	if l.atCondBoundary(on) {
		return nil, false
	}
	left, ok := l.parsePrimary(on)
	if !ok {
		return nil, false
	}
	for !l.atCondBoundary(on) {
		op, prec, not, ok := l.peekInfixOp()
		if !ok || prec < minPrec {
			break
		}
		node, ok := l.parseInfix(left, op, prec, not, on, exprStart)
		if !ok {
			return nil, false
		}
		left = node
	}
	return left, true
}

// peekInfixOp 识别当前位置的中缀运算符：符号类与关键字类
// （AND/OR/LIKE/IN/BETWEEN/IS，含 NOT IN / NOT LIKE / NOT BETWEEN 组合）
func (l *Lexer) peekInfixOp() (op string, prec int, not bool, ok bool) {
	tok := l.Current()
	if tok.Type == tokenizer.TokenOperator {
		op = strings.ToUpper(tok.Value)
		prec, exists := infixPrecedence[op]
		if !exists {
			return "", 0, false, false
		}
		return op, prec, false, true
	}
	if tok.Type != tokenizer.TokenKeyword && tok.Type != tokenizer.TokenIdentifier {
		return "", 0, false, false
	}
	if tok.IsKeyword("NOT") {
		next := l.Peek(1)
		if next.Type != tokenizer.TokenKeyword && next.Type != tokenizer.TokenIdentifier {
			return "", 0, false, false
		}
		nextUpper := strings.ToUpper(next.Value)
		switch nextUpper {
		case "IN", "LIKE", "BETWEEN", "ILIKE", "RLIKE", "REGEXP":
			// 前词必须是保留字 NOT；后词 IN/LIKE/BETWEEN 需为关键字，ILIKE 等按词值
			return nextUpper, precComparison, true, true
		case "SIMILAR":
			if l.peekIsWordAt(2, "TO") {
				return "SIMILAR", precComparison, true, true
			}
		}
		return "", 0, false, false
	}
	upper := strings.ToUpper(tok.Value)
	switch upper {
	case "AND", "OR", "LIKE", "IN", "BETWEEN", "IS":
		if !tok.IsKeyword(upper) {
			return "", 0, false, false
		}
		prec, exists := infixPrecedence[upper]
		if !exists {
			return "", 0, false, false
		}
		return upper, prec, false, true
	case "ILIKE", "RLIKE", "REGEXP":
		return upper, precComparison, false, true
	case "SIMILAR":
		if l.peekIsWordAt(1, "TO") {
			return "SIMILAR", precComparison, false, true
		}
	}
	return "", 0, false, false
}

// parseInfix 消费运算符并解析右操作数，构造对应节点
func (l *Lexer) parseInfix(left sqlstmt.ExprNode, op string, prec int, not bool, on bool, exprStart int) (sqlstmt.ExprNode, bool) {
	raw := func() string { return l.rawTextFrom(exprStart) }
	if not {
		l.Consume() // NOT（NOT IN/NOT LIKE/NOT BETWEEN 组合）
	}

	switch op {
	case "IS":
		l.Consume() // IS
		isNot := false
		if l.Current().IsKeyword("NOT") {
			l.Consume()
			isNot = true
		}
		if l.Current().IsKeyword("NULL") {
			l.Consume() // NULL（必须消费，否则主循环停在此处终止优先级爬升）
			node := &sqlstmt.IsNullExpr{Operand: left, Not: isNot}
			node.Raw = raw()
			return node, true
		}
		// IS [NOT] DISTINCT FROM <expr>：SQL 标准空值安全比较
		if l.IsWord("DISTINCT") && l.peekIsWordAt(1, "FROM") {
			l.Consume() // DISTINCT
			l.Consume() // FROM
			right, ok := l.parseExprPrec(prec+1, on)
			if !ok {
				return nil, false
			}
			opName := "IS DISTINCT FROM"
			if isNot {
				opName = "IS NOT DISTINCT FROM"
			}
			node := &sqlstmt.BinaryExpr{Op: opName, Left: left, Right: right}
			node.Raw = raw()
			return node, true
		}
		// IS TRUE / FALSE / UNKNOWN 等布尔判定
		right, ok := l.parseExprPrec(prec+1, on)
		if !ok {
			return nil, false
		}
		opName := "IS"
		if isNot {
			opName = "IS NOT"
		}
		node := &sqlstmt.BinaryExpr{Op: opName, Left: left, Right: right}
		node.Raw = raw()
		return node, true
	case "IN":
		l.Consume() // IN
		if l.Current().Value != "(" {
			return nil, false
		}
		l.Consume()
		node := &sqlstmt.InExpr{Operand: left, Not: not}
		if l.Current().IsKeyword("SELECT", "WITH") {
			if l.SelectParser == nil {
				return nil, false
			}
			sub, ok := l.SelectParser()
			if !ok || l.Current().Value != ")" {
				return nil, false
			}
			l.Consume() // )
			node.Subquery = sub
			node.Raw = raw()
			return node, true
		}
		for !l.Current().IsEOF() && l.Current().Value != ")" {
			if l.Current().Value == "," {
				l.Consume()
				continue
			}
			e, ok := l.parseExprPrec(0, false)
			if !ok {
				return nil, false
			}
			node.List = append(node.List, e)
		}
		if l.Current().Value != ")" {
			return nil, false
		}
		l.Consume()
		node.Raw = raw()
		return node, true
	case "BETWEEN":
		l.Consume() // BETWEEN
		low, ok := l.parseExprPrec(prec+1, on)
		if !ok || !l.Current().IsKeyword("AND") {
			return nil, false
		}
		l.Consume() // AND
		high, ok := l.parseExprPrec(prec+1, on)
		if !ok {
			return nil, false
		}
		node := &sqlstmt.BetweenExpr{Operand: left, Not: not, Low: low, High: high}
		node.Raw = raw()
		return node, true
	case "LIKE":
		l.Consume() // LIKE
		pattern, ok := l.parseExprPrec(prec+1, on)
		if !ok {
			return nil, false
		}
		node := &sqlstmt.LikeExpr{Operand: left, Not: not, Pattern: pattern}
		if l.Current().IsKeyword("ESCAPE") {
			l.Consume()
			esc, ok := l.parsePrimary(on)
			if !ok {
				return nil, false
			}
			node.Escape = esc
		}
		node.Raw = raw()
		return node, true
	case "ILIKE", "RLIKE", "REGEXP":
		l.Consume()
		right, ok := l.parseExprPrec(prec+1, on)
		if !ok {
			return nil, false
		}
		opName := op
		if not {
			opName = "NOT " + op
		}
		node := &sqlstmt.BinaryExpr{Op: opName, Left: left, Right: right}
		node.Raw = raw()
		return node, true
	case "SIMILAR":
		l.Consume() // SIMILAR
		if l.IsWord("TO") {
			l.Consume()
		}
		right, ok := l.parseExprPrec(prec+1, on)
		if !ok {
			return nil, false
		}
		opName := "SIMILAR TO"
		if not {
			opName = "NOT SIMILAR TO"
		}
		node := &sqlstmt.BinaryExpr{Op: opName, Left: left, Right: right}
		node.Raw = raw()
		return node, true
	case "::":
		l.Consume() // ::
		typeStart := l.Pos
		l.consumeTypeName()
		if l.Pos == typeStart {
			return nil, false
		}
		right := &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(typeStart)},
			Kind:     sqlstmt.RawExprCast,
			FuncName: "::",
		}
		node := &sqlstmt.BinaryExpr{Op: op, Left: left, Right: right}
		node.Raw = raw()
		return node, true
	}

	// 通用二元：符号类与 AND/OR
	l.Consume() // 运算符
	right, ok := l.parseExprPrec(prec+1, on)
	if !ok {
		return nil, false
	}
	node := &sqlstmt.BinaryExpr{Op: op, Left: left, Right: right}
	node.Raw = raw()
	return node, true
}

// consumeTypeName 消费 `::` 后的类型名：支持 schema.type、多词类型（double precision /
// character varying / timestamp with time zone）与类型参数括号/数组方括号。
func (l *Lexer) consumeTypeName() {
	first := true
	consumeWord := func() bool {
		tok := l.Current()
		if tok.Type != tokenizer.TokenIdentifier && tok.Type != tokenizer.TokenKeyword {
			return false
		}
		// 子句边界/运算符关键字不得被当作类型词吞掉
		upper := strings.ToUpper(tok.Value)
		if !first {
			switch upper {
			case "AND", "OR", "NOT", "IS", "IN", "LIKE", "BETWEEN", "AS", "ON", "USING",
				"WHERE", "FROM", "ORDER", "GROUP", "HAVING", "LIMIT", "OFFSET", "UNION", "INTERSECT", "EXCEPT", "MINUS",
				"RETURNING", "FOR", "INTO", "SET", "VALUES":
				return false
			}
		}
		l.Consume()
		first = false
		return true
	}
	if !consumeWord() {
		return
	}
	for {
		switch l.Current().Value {
		case ".":
			l.Consume()
			if !consumeWord() {
				return
			}
		case "(":
			l.SkipParentheses()
		case "[":
			if l.Current().Value == "[" {
				l.skipBalanced("[", "]")
			}
		default:
			// 多词类型名（precision / varying / with time zone 等）：仅接受名称 token
			if l.Current().Type == tokenizer.TokenIdentifier || l.Current().Type == tokenizer.TokenKeyword {
				upper := strings.ToUpper(l.Current().Value)
				if upper == "WITH" || upper == "WITHOUT" || upper == "TIME" || upper == "ZONE" ||
					upper == "PRECISION" || upper == "VARYING" || upper == "CHARACTER" || upper == "DOUBLE" ||
					upper == "UNSIGNED" || upper == "SIGNED" || upper == "ZEROFILL" {
					l.Consume()
					continue
				}
			}
			return
		}
	}
}

// rawTextFrom 截取 startTok 起至「最后一个已消费 token」结束的原始 SQL 文本（去首尾空白）。
// 注意：必须以 l.Pos-1 的 End 为右边界；用 l.Current().End 会把尚未消费的边界/后续 token
// 纳入 Raw（如 `a =`、`1 AND`），污染节点原文与文本回放。
func (l *Lexer) rawTextFrom(startTok int) string {
	if startTok < 0 {
		startTok = 0
	}
	if startTok >= len(l.Tokens) {
		return ""
	}
	endIdx := l.Pos - 1
	if endIdx < startTok {
		endIdx = startTok
	}
	if endIdx >= len(l.Tokens) {
		endIdx = len(l.Tokens) - 1
	}
	endTok := l.Tokens[endIdx]
	if endTok.Type == tokenizer.TokenEOF && endIdx > 0 {
		endTok = l.Tokens[endIdx-1]
	}
	startPos := l.Tokens[startTok].Pos
	if endTok.End <= startPos {
		return ""
	}
	return strings.TrimSpace(l.SQL[startPos:endTok.End])
}

// parsePrimary 解析初级表达式（前缀/原子）
func (l *Lexer) parsePrimary(on bool) (sqlstmt.ExprNode, bool) {
	startTok := l.Pos
	rawOf := func() string {
		return l.rawTextFrom(startTok)
	}
	tok := l.Current()

	switch {
	case tok.Type == tokenizer.TokenNumber || tok.Type == tokenizer.TokenString:
		l.Consume()
		return &sqlstmt.Literal{Value: tok.Value, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
	case tok.Type == tokenizer.TokenParameter:
		l.Consume()
		return &sqlstmt.Literal{Value: tok.Value, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true

	case tok.Type == tokenizer.TokenOperator && (tok.Value == "?" || tok.Value == ":"):
		// JDBC ? 与命名参数 :name
		l.Consume()
		if tok.Value == ":" && (l.Current().Type == tokenizer.TokenIdentifier || l.Current().Type == tokenizer.TokenKeyword) {
			l.Consume()
		}
		return &sqlstmt.Literal{Value: rawOf(), NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true

	case tok.Type == tokenizer.TokenKeyword:
		switch {
		case tok.IsKeyword("NULL", "TRUE", "FALSE"):
			l.Consume()
			return &sqlstmt.Literal{Value: strings.ToUpper(tok.Value), NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
		case tok.IsKeyword("NOT"):
			l.Consume()
			// NOT 的绑定力介于 AND(2) 与比较(3) 之间：操作数 minPrec=比较级 3，
			// 保证 NOT a=1 AND b=2 解析为 (NOT a=1) AND b=2（而非吞掉 AND）
			operand, ok := l.parseExprPrec(precComparison, on)
			if !ok {
				return nil, false
			}
			return &sqlstmt.UnaryExpr{Op: "NOT", Operand: operand, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
		case tok.IsKeyword("EXISTS"):
			l.Consume()
			if l.Current().Value != "(" {
				return nil, false
			}
			l.Consume()
			node := &sqlstmt.ExistsExpr{}
			if l.SelectParser != nil {
				sub, ok := l.SelectParser()
				if !ok || l.Current().Value != ")" {
					return nil, false
				}
				node.Subquery = sub
			} else {
				l.SkipParentheses()
			}
			if l.Current().Value != ")" {
				return nil, false
			}
			l.Consume()
			node.Raw = rawOf()
			return node, true
		case tok.IsKeyword("CASE"):
			return l.parseCaseExpr(on)
		case tok.IsKeyword("INTERVAL"):
			// INTERVAL '<n>' UNIT / INTERVAL n UNIT [TO UNIT]
			l.Consume()
			if l.atCondBoundary(on) {
				return nil, false
			}
			valueExpr, valOK := l.parsePrimary(on)
			if !valOK {
				return nil, false
			}
			var unit, endUnit string
			consumeIntervalUnit := func() string {
				switch strings.ToUpper(l.Current().Value) {
				case "YEAR", "YEARS", "QUARTER", "MONTH", "MONTHS", "WEEK", "WEEKS",
					"DAY", "DAYS", "HOUR", "HOURS", "MINUTE", "MINUTES", "SECOND", "SECONDS",
					"MICROSECOND", "MICROSECONDS", "MILLISECOND", "MILLISECONDS":
					u := strings.ToUpper(l.Current().Value)
					l.Consume()
					if l.Current().Value == "(" {
						l.SkipParentheses()
					}
					return u
				}
				return ""
			}
			unit = consumeIntervalUnit()
			if l.IsWord("TO") {
				l.Consume()
				endUnit = consumeIntervalUnit()
			}
			raw := rawOf()
			// 结构化建模为 IntervalExpr
			if unit != "" {
				return &sqlstmt.IntervalExpr{
					Value:    valueExpr,
					Unit:     unit,
					EndUnit:  endUnit,
					NodeBase: sqlstmt.NodeBase{Raw: raw},
				}, true
			}
			return &sqlstmt.Literal{Value: raw, NodeBase: sqlstmt.NodeBase{Raw: raw}}, true
		case tok.IsKeyword("ANY", "ALL", "SOME") && l.Peek(1).Value == "(":
			// x = ANY (array/subquery)：整体消费括号内容，标记 Kind
			l.Consume()
			l.SkipParentheses()
			raw := rawOf()
			return &sqlstmt.RawExpr{
				NodeBase: sqlstmt.NodeBase{Raw: raw},
				Kind:     sqlstmt.RawExprArray,
				FuncName: strings.ToUpper(tok.Value),
			}, true
		}
		// 其余关键字形 token：可能是非保留字列名（oracle/dm 的 left 等），按列引用处理

	case tok.Value == "(":
		l.Consume()
		// 子查询
		if l.Current().IsKeyword("SELECT", "WITH") {
			if l.SelectParser == nil {
				l.SkipParentheses()
				return &sqlstmt.SubQueryExpr{NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
			}
			sub, ok := l.SelectParser()
			if !ok || l.Current().Value != ")" {
				return nil, false
			}
			l.Consume()
			return &sqlstmt.SubQueryExpr{Select: sub, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
		}
		inner, ok := l.parseExprPrec(0, on)
		if !ok || l.Current().Value != ")" {
			return nil, false
		}
		l.Consume()
		if b, isBinary := inner.(*sqlstmt.BinaryExpr); isBinary && b.Op == "::" {
			return inner, true // pg :: 的右操作数是类型名，无需括号包装
		}
		return &sqlstmt.ParenExpr{Inner: inner, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true

	case tok.Type == tokenizer.TokenOperator && (tok.Value == "-" || tok.Value == "+" || tok.Value == "~"):
		l.Consume()
		if tok.Value == "~" {
			// ~ 作为前缀仅在非比较语境；这里按一元位取反处理
		}
		operand, ok := l.parseExprPrec(precUnarySign, on) // 一元符号绑定最紧
		if !ok {
			return nil, false
		}
		return &sqlstmt.UnaryExpr{Op: tok.Value, Operand: operand, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
	}

	// 标识符：带引号/关键字形列名、类型化字面量、函数调用或列引用
	if tok.Type == tokenizer.TokenIdentifier || tok.Type == tokenizer.TokenKeyword || tok.Type == tokenizer.TokenString {
		// DATE '2024-01-01' / TIMESTAMP '...' / TIME '...' 类型化字面量
		if (tok.Type == tokenizer.TokenIdentifier || tok.Type == tokenizer.TokenKeyword) &&
			isTypedLiteralWord(tok.Value) && l.Peek(1).Type == tokenizer.TokenString {
			l.Consume()
			l.Consume()
			return &sqlstmt.Literal{Value: rawOf(), NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
		}
		// 注意：TokenString 只在 mysql 下可能作为双引号引用标识符出现，但独立的字符串已在上方
		// 作为字面量消费；走到这里不会出现裸字符串。
		if tok.Type == tokenizer.TokenString {
			return nil, false
		}
		parts := []string{tok.Value}
		l.Consume()
		for l.Current().Value == "." {
			l.Consume()
			next := l.Current()
			if next.Type != tokenizer.TokenIdentifier && next.Type != tokenizer.TokenKeyword && next.Type != tokenizer.TokenString {
				return nil, false
			}
			parts = append(parts, next.Value)
			l.Consume()
		}
		if l.Current().Value == "(" {
			return l.parseFuncCall(parts, startTok)
		}
		return &sqlstmt.ColumnRef{Parts: parts, NodeBase: sqlstmt.NodeBase{Raw: rawOf()}}, true
	}

	return nil, false
}

// isTypedLiteralWord 类型化字面量前缀词（DATE/TIMESTAMP 等，非保留字）
func isTypedLiteralWord(word string) bool {
	switch strings.ToUpper(word) {
	case "DATE", "TIME", "TIMESTAMP", "TIMESTAMPTZ", "TIMETZ", "DATETIME", "JSON", "JSONB", "UUID", "INTERVAL":
		return true
	}
	return false
}

// parseFuncCall 解析函数调用（当前 token 为 "("），parts 为函数名段。
//
// CAST/EXTRACT 已结构化建模为 CastExpr/ExtractExpr；窗口函数建模为 WindowExpr；
// 含方言专有语法的函数（SUBSTRING/TRIM/GROUP_CONCAT...ORDER BY 等）降级为带 Kind 的 RawExpr，
// 保证外层条件表达式仍能建树，也通过 Kind 供上层按类别差异化处理。
func (l *Lexer) parseFuncCall(nameParts []string, startTok int) (sqlstmt.ExprNode, bool) {
	parenPos := l.Pos
	fnName := strings.ToUpper(nameParts[len(nameParts)-1])
	// CAST / TRY_CAST：结构化解析为 CastExpr
	switch fnName {
	case "CAST", "TRY_CAST":
		return l.parseCastExpr(fnName, startTok)
	case "EXTRACT":
		return l.parseExtractExpr(startTok)
	case "ANY", "ALL", "SOME":
		// 子查询/数组谓词：整体跳过平衡括号，标记 Kind
		l.SkipParentheses()
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprArray,
			FuncName: fnName,
		}, true
	}
	l.Consume() // (
	node := &sqlstmt.FuncCall{
		Name: fnName,
	}
	ok := true
	// COUNT(*) / COUNT(DISTINCT a) / COUNT(ALL a)
	if l.Current().Value == "*" {
		l.Consume()
		node.Star = true
	} else {
		if l.Current().IsKeyword("DISTINCT") {
			l.Consume()
			node.Distinct = true
		} else if l.Current().IsKeyword("ALL") {
			l.Consume()
		}
		for !l.Current().IsEOF() && l.Current().Value != ")" {
			if l.Current().Value == "," {
				l.Consume()
				continue
			}
			e, argOK := l.parseExprPrec(0, false)
			if !argOK {
				ok = false
				break
			}
			node.Args = append(node.Args, e)
		}
	}
	if ok && l.Current().Value == ")" {
		l.Consume()
		// 窗口函数检测：func(...) OVER (...)。OVER 是位置性非保留字，不入关键字表，按词值匹配
		if l.IsWord("OVER") && l.Peek(1).Value == "(" {
			return l.parseWindowExpr(node, startTok)
		}
		node.Raw = l.rawTextFrom(startTok)
		return node, true
	}
	// 降级：回到 '(' 整体跳过括号（含 GROUP_CONCAT(... ORDER BY ...) 等）
	l.Pos = parenPos
	if l.Current().Value != "(" {
		return nil, false
	}
	l.SkipParentheses()
	// 降级后也检测窗口函数：func(... ORDER BY ...) OVER (...)
	if l.IsWord("OVER") && l.Peek(1).Value == "(" {
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprWindow,
			FuncName: fnName,
		}, true
	}
	return &sqlstmt.RawExpr{
		NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
		Kind:     sqlstmt.RawExprSpecialFunc,
		FuncName: fnName,
	}, true
}

// parseCastExpr 结构化解析 CAST/TRY_CAST 表达式：CAST(expr AS type)
// 调用时 CAST/TRY_CAST 已被消费，当前 token 为 "("
func (l *Lexer) parseCastExpr(fnName string, startTok int) (sqlstmt.ExprNode, bool) {
	parenPos := l.Pos
	// 降级：回到 '(' 整体跳过平衡括号，POS 精确停在括号之后，原文从函数名起算
	fallback := func() (sqlstmt.ExprNode, bool) {
		l.Pos = parenPos
		l.SkipParentheses()
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprCast,
			FuncName: fnName,
		}, true
	}
	if l.Current().Value != "(" {
		// 无括号可跳：保留已消费的函数名文本即可
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprCast,
			FuncName: fnName,
		}, true
	}
	l.Consume() // (
	// 在 CAST 内部，AS 是语法分隔符而非表达式的一部分，
	// 因此先找到 AS 的位置，只解析 AS 之前的部分作为源表达式
	exprStart := l.Pos
	if !l.skipToCastAS() {
		return fallback()
	}
	savePos := l.Pos
	l.Pos = exprStart
	expr, ok := l.parseExprPrec(0, false)
	if !ok || l.Pos != savePos {
		return fallback()
	}
	l.Consume() // AS
	typeStart := l.Pos
	l.consumeTypeName()
	typeName := l.rawTextFrom(typeStart)
	if l.Current().Value != ")" {
		return fallback()
	}
	l.Consume() // )
	return &sqlstmt.CastExpr{
		FuncName: fnName,
		Expr:     expr,
		TypeName: typeName,
		NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
	}, true
}

// skipToCastAS 在 CAST(...) 内部向前扫描找到 AS 关键字（括号平衡），
// 返回 true 时当前 token 为 AS。用于确定 CAST 内源表达式的右边界
func (l *Lexer) skipToCastAS() bool {
	depth := 0
	for !l.Current().IsEOF() {
		if l.Current().Value == "(" {
			depth++
			l.Consume()
			continue
		}
		if l.Current().Value == ")" {
			if depth == 0 {
				return false // 到右括号了还没找到 AS
			}
			depth--
			l.Consume()
			continue
		}
		if depth == 0 && l.Current().IsKeyword("AS") {
			return true
		}
		l.Consume()
	}
	return false
}

// parseExtractExpr 结构化解析 EXTRACT 表达式：EXTRACT(field FROM expr)
// 调用时 EXTRACT 已被消费，当前 token 为 "("
func (l *Lexer) parseExtractExpr(startTok int) (sqlstmt.ExprNode, bool) {
	parenPos := l.Pos
	// 降级：回到 '(' 整体跳过平衡括号，POS 精确停在括号之后，原文从函数名起算
	fallback := func() (sqlstmt.ExprNode, bool) {
		l.Pos = parenPos
		l.SkipParentheses()
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprExtract,
			FuncName: "EXTRACT",
		}, true
	}
	if l.Current().Value != "(" {
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprExtract,
			FuncName: "EXTRACT",
		}, true
	}
	l.Consume() // (
	// field 可以是关键字形（YEAR/MONTH 等）或标识符形
	fieldTok := l.Current()
	field := strings.ToUpper(fieldTok.Value)
	if fieldTok.Type != tokenizer.TokenIdentifier && fieldTok.Type != tokenizer.TokenKeyword {
		return fallback()
	}
	l.Consume() // field
	if !l.Current().IsKeyword("FROM") {
		return fallback()
	}
	l.Consume() // FROM
	expr, ok := l.parseExprPrec(0, false)
	if !ok || l.Current().Value != ")" {
		return fallback()
	}
	l.Consume() // )
	return &sqlstmt.ExtractExpr{
		Field:    field,
		Expr:     expr,
		NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
	}, true
}

// parseWindowExpr 结构化解析窗口函数：func(...) OVER (PARTITION BY ... ORDER BY ... frame)
// 调用时已完成函数参数解析，当前 token 为 OVER。OVER/PARTITION/ROWS 等是位置性非保留字，
// 不入关键字表，统一按词值（IsWord/PeekIsWord）匹配，避免污染同名标识符的名称位
func (l *Lexer) parseWindowExpr(fn *sqlstmt.FuncCall, startTok int) (sqlstmt.ExprNode, bool) {
	l.Consume() // OVER
	if l.Current().Value != "(" {
		// 降级为带 Kind 的 RawExpr
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprWindow,
			FuncName: fn.Name,
		}, true
	}
	l.Consume() // (
	w := &sqlstmt.WindowExpr{
		Function: fn.Name,
		Star:     fn.Star,
		Distinct: fn.Distinct,
		Args:     fn.Args,
	}
	// PARTITION BY
	if l.IsWord("PARTITION") && l.PeekIsWord(1, "BY") {
		l.Consume() // PARTITION
		l.Consume() // BY
		for !l.Current().IsEOF() && l.Current().Value != ")" {
			if l.Current().Value == "," {
				l.Consume()
				continue
			}
			if l.Current().IsKeyword("ORDER") || l.IsWord("ROWS", "RANGE", "GROUPS") {
				break
			}
			e, ok := l.parseExprPrec(0, false)
			if !ok {
				break
			}
			w.PartitionBy = append(w.PartitionBy, e)
		}
	}
	// ORDER BY
	if l.Current().IsKeyword("ORDER") && l.PeekIsWord(1, "BY") {
		l.Consume() // ORDER
		l.Consume() // BY
		for !l.Current().IsEOF() && l.Current().Value != ")" {
			if l.Current().Value == "," {
				l.Consume()
				continue
			}
			if l.IsWord("ROWS", "RANGE", "GROUPS") {
				break
			}
			start := l.Pos
			l.skipWindowOrderItem()
			text := TrimTrailingComma(l.TextFromExclusive(start))
			if text == "" {
				break
			}
			desc := false
			nulls := ""
			upper := strings.ToUpper(text)
			if strings.HasSuffix(upper, " NULLS LAST") {
				text = strings.TrimSpace(text[:len(text)-len(" NULLS LAST")])
				upper = strings.ToUpper(text)
				nulls = "LAST"
			} else if strings.HasSuffix(upper, " NULLS FIRST") {
				text = strings.TrimSpace(text[:len(text)-len(" NULLS FIRST")])
				upper = strings.ToUpper(text)
				nulls = "FIRST"
			}
			if strings.HasSuffix(upper, " DESC") {
				text = strings.TrimSpace(text[:len(text)-5])
				desc = true
			} else if strings.HasSuffix(upper, " ASC") {
				text = strings.TrimSpace(text[:len(text)-4])
			}
			w.OrderBy = append(w.OrderBy, sqlstmt.OrderByItem{Text: text, Desc: desc, Nulls: nulls})
		}
	}
	// 帧定义：ROWS/RANGE/GROUPS
	if l.IsWord("ROWS", "RANGE", "GROUPS") {
		w.Frame = &sqlstmt.WindowFrame{Type: strings.ToUpper(l.Current().Value)}
		l.Consume()
		if l.Current().IsKeyword("BETWEEN") {
			l.Consume()
			frameStart := l.Pos
			l.skipFrameBound()
			w.Frame.Start = normalizeKeywordText(l.rawTextFrom(frameStart))
			if l.Current().IsKeyword("AND") {
				l.Consume()
				frameEnd := l.Pos
				l.skipFrameBound()
				w.Frame.End = normalizeKeywordText(l.rawTextFrom(frameEnd))
			}
		} else {
			frameStart := l.Pos
			l.skipFrameBound()
			w.Frame.Start = normalizeKeywordText(l.rawTextFrom(frameStart))
		}
	}
	if l.Current().Value != ")" {
		// 降级：跳过剩余内容到右括号
		for !l.Current().IsEOF() && l.Current().Value != ")" {
			l.Consume()
		}
		if l.Current().Value == ")" {
			l.Consume()
		}
		return &sqlstmt.RawExpr{
			NodeBase: sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)},
			Kind:     sqlstmt.RawExprWindow,
			FuncName: fn.Name,
		}, true
	}
	l.Consume() // )
	w.NodeBase = sqlstmt.NodeBase{Raw: l.rawTextFrom(startTok)}
	return w, true
}

// skipWindowOrderItem 跳过窗口 ORDER BY 的单个排序项：
// 停在顶层逗号、右括号或帧头词（ROWS/RANGE/GROUPS）前。ROWS 不是 IsExprEnd 边界，
// 不在此截停会把帧定义吞进最后一个排序项文本
func (l *Lexer) skipWindowOrderItem() {
	for !l.Current().IsEOF() {
		if l.trySkipBracketGroup() {
			continue
		}
		if l.Current().Value == "," || l.Current().Value == ")" || l.IsWord("ROWS", "RANGE", "GROUPS") {
			return
		}
		l.Consume()
	}
}

// normalizeKeywordText 将纯关键字描述文本规范化为大写、空格折叠形态
// （如窗口帧边界 "unbounded   preceding" → "UNBOUNDED PRECEDING"），供 AST 规范比较与 SQL 生成
func normalizeKeywordText(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), " "))
}

// skipFrameBound 跳过窗口帧边界描述（UNBOUNDED PRECEDING / n PRECEDING / CURRENT ROW 等）
func (l *Lexer) skipFrameBound() {
	if l.Current().IsEOF() || l.Current().Value == ")" {
		return
	}
	// 最多消费 2 个 token（如 UNBOUNDED PRECEDING / 1 FOLLOWING / CURRENT ROW）
	if l.IsWord("UNBOUNDED", "CURRENT") {
		l.Consume()
		if !l.Current().IsEOF() && l.Current().Value != ")" && !l.Current().IsKeyword("AND") {
			l.Consume()
		}
		return
	}
	if isNumberToken(l.Current()) {
		l.Consume()
		if !l.Current().IsEOF() && l.Current().Value != ")" && !l.Current().IsKeyword("AND") {
			l.Consume()
		}
		return
	}
	// 兜底消费一个 token
	l.Consume()
}

// parseCaseExpr 解析 CASE WHEN 表达式（当前 token 为 CASE）
func (l *Lexer) parseCaseExpr(on bool) (sqlstmt.ExprNode, bool) {
	startTok := l.Pos
	l.Consume() // CASE
	node := &sqlstmt.CaseExpr{}
	// 简单形态：CASE operand WHEN...
	if !l.Current().IsKeyword("WHEN") {
		operand, ok := l.parseExprPrec(0, on)
		if !ok {
			return nil, false
		}
		node.Operand = operand
	}
	for l.Current().IsKeyword("WHEN") {
		l.Consume()
		when, ok := l.parseExprPrec(0, on)
		if !ok || !l.Current().IsKeyword("THEN") {
			return nil, false
		}
		l.Consume()
		then, ok := l.parseExprPrec(0, on)
		if !ok {
			return nil, false
		}
		node.Whens = append(node.Whens, sqlstmt.CaseWhen{When: when, Then: then})
	}
	if len(node.Whens) == 0 {
		return nil, false
	}
	if l.Current().IsKeyword("ELSE") {
		l.Consume()
		els, ok := l.parseExprPrec(0, on)
		if !ok {
			return nil, false
		}
		node.ElseExpr = els
	}
	if !l.Current().IsKeyword("END") {
		return nil, false
	}
	l.Consume()
	node.Raw = l.rawTextFrom(startTok)
	return node, true
}
