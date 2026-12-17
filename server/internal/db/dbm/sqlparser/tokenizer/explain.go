package tokenizer

import "strings"

// ExplainInnerStart 定位 EXPLAIN 包装内的真实语句（只读 token 流，不移动外部位置）：
// 返回内层语句首个 token 的下标（无法定位返回 -1），以及是否为会让内层真实执行的 ANALYZE 形态。
//
// 支持的包装形态：
//   - PostgreSQL：EXPLAIN [ANALYZE] [(ANALYZE [bool], COSTS OFF, FORMAT JSON, ...)] <stmt>
//     （括号选项里的 ANALYZE false/off/0 视为不执行）；
//   - MySQL：EXPLAIN [EXTENDED|PARTITIONS] [FORMAT=JSON] [ANALYZE] <stmt>；
//   - Oracle：EXPLAIN PLAN [SET ...] [INTO ...] FOR <stmt>；
//   - SQLite：EXPLAIN [QUERY PLAN] <stmt>；
//   - ClickHouse：EXPLAIN [AST|SYNTAX|PLAN|PIPELINE|ESTIMATE|QUERY TREE|TABLE OVERRIDE]
//     [key=value, ...] <stmt>。
//
// 内层语句起点按「SELECT/WITH/INSERT/UPDATE/DELETE/MERGE INTO/VALUES/TABLE/(」结构识别，
// 不依赖方言名：字符串/引用标识符/注释已被词法器归为非起始 token，不会误判。
func ExplainInnerStart(tokens []Token, from int) (int, bool) {
	if from < 0 || from >= len(tokens) {
		return -1, false
	}
	i := from
	for i < len(tokens) && tokens[i].Value == ";" {
		i++
	}
	if i >= len(tokens) || !strings.EqualFold(tokens[i].Value, "EXPLAIN") {
		return -1, false
	}
	i++
	planSeen := false
	analyze := false
	for i < len(tokens) {
		tok := tokens[i]
		if tok.IsEOF() || tok.Value == ";" {
			return -1, analyze
		}
		// 紧跟 EXPLAIN 的括号：若括号内不是查询表达式则按选项组处理
		if tok.Value == "(" && isExplainOptionParen(tokens, i) {
			end := matchParen(tokens, i)
			if end < 0 {
				return -1, analyze
			}
			analyze = explainOptionAnalyze(tokens, i+1, end-1, analyze)
			i = end
			continue
		}
		upper := strings.ToUpper(tok.Value)
		// Oracle EXPLAIN PLAN ... FOR <stmt>
		if planSeen && upper == "FOR" {
			return i + 1, analyze
		}
		switch upper {
		case "ANALYZE", "ANALYSE":
			// 裸 ANALYZE（MySQL EXPLAIN ANALYZE / PG 简写形态）
			analyze = true
			i++
			continue
		case "VERBOSE", "EXTENDED", "PARTITIONS":
			i++
			continue
		case "FORMAT":
			i++
			if i < len(tokens) && tokens[i].Value == "=" {
				i++
			}
			if i < len(tokens) && isExplainOptionValueToken(tokens[i]) {
				i++
			}
			continue
		case "QUERY":
			if i+1 < len(tokens) && strings.EqualFold(tokens[i+1].Value, "PLAN") {
				i += 2
				continue
			}
		case "PLAN":
			planSeen = true
			i++
			continue
		case "AST", "SYNTAX", "PIPELINE", "ESTIMATE", "TREE", "OVERRIDE":
			i++
			continue
		case "TABLE":
			if i+1 < len(tokens) && strings.EqualFold(tokens[i+1].Value, "OVERRIDE") {
				i += 2
				continue
			}
		}
		// ClickHouse 设置项 key = value
		if isExplainSettingPair(tokens, i) {
			i += 3
			if i < len(tokens) && tokens[i].Value == "," {
				i++
			}
			continue
		}
		if isExplainInnerStartToken(tokens, i) {
			return i, analyze
		}
		i++
	}
	return -1, analyze
}

// ExplainInnerSQL 返回 EXPLAIN 包装下的内层语句原文（去掉尾随空白与分号），
// 无法定位内层语句时返回空串；第二个返回值表示是否带 ANALYZE（会真实执行内层语句）。
func ExplainInnerSQL(sql string, cfg DialectConfig) (string, bool) {
	tokens := New(sql, cfg).Tokens
	idx, analyze := ExplainInnerStart(tokens, 0)
	if idx < 0 || idx >= len(tokens) || tokens[idx].IsEOF() {
		return "", analyze
	}
	inner := strings.TrimRight(sql[tokens[idx].Pos:], " \t\r\n")
	inner = strings.TrimSuffix(inner, ";")
	return strings.TrimSpace(inner), analyze
}

// isExplainOptionParen 判断下标 i 处的 "(" 是否为 EXPLAIN 选项组（而非括号包裹的内层查询）。
// 选项组以选项词开头；以查询起始词/左括号开头的视为内层查询表达式。
func isExplainOptionParen(tokens []Token, i int) bool {
	if i+1 >= len(tokens) {
		return false
	}
	next := tokens[i+1]
	if next.Value == "(" || isExplainInnerStartToken(tokens, i+1) {
		return false
	}
	return true
}

// matchParen 返回与下标 open 处 "(" 配对的 ")" 之后的下标；未闭合返回 -1。
func matchParen(tokens []Token, open int) int {
	depth := 0
	for k := open; k < len(tokens); k++ {
		if tokens[k].IsEOF() {
			return -1
		}
		switch tokens[k].Value {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return k + 1
			}
		}
	}
	return -1
}

// explainOptionAnalyze 扫描括号选项组 [from, to) 内的 ANALYZE [boolean]：
// 支持可选 "=" 与布尔值 false/off/0（显式关闭时 analyze=false），缺省或 true/on/1 为 true。
func explainOptionAnalyze(tokens []Token, from, to int, analyze bool) bool {
	for k := from; k < to; k++ {
		tok := tokens[k]
		if !strings.EqualFold(tok.Value, "ANALYZE") && !strings.EqualFold(tok.Value, "ANALYSE") {
			continue
		}
		value := true
		j := k + 1
		if j < to && tokens[j].Value == "=" {
			j++
		}
		if j < to {
			if b, ok := explainBoolToken(tokens[j]); ok {
				value = b
				k = j
			}
		}
		analyze = value
	}
	return analyze
}

// explainBoolToken 解析布尔选项值 token；非布尔值返回 ok=false。
func explainBoolToken(tok Token) (bool, bool) {
	if tok.Type != TokenKeyword && tok.Type != TokenIdentifier && tok.Type != TokenNumber && tok.Type != TokenString {
		return false, false
	}
	switch strings.ToLower(strings.Trim(tok.Value, "'\"")) {
	case "true", "on", "1":
		return true, true
	case "false", "off", "0":
		return false, true
	}
	return false, false
}

// isExplainOptionValueToken 判断 token 是否可作为选项值（FORMAT JSON 等）。
func isExplainOptionValueToken(tok Token) bool {
	return tok.Type == TokenKeyword || tok.Type == TokenIdentifier || tok.Type == TokenString || tok.Type == TokenNumber
}

// isExplainSettingPair 判断 tokens[i] 起是否为 ClickHouse 风格 key = value 设置项。
func isExplainSettingPair(tokens []Token, i int) bool {
	if i+2 >= len(tokens) {
		return false
	}
	tok := tokens[i]
	if tok.Type != TokenIdentifier && tok.Type != TokenKeyword {
		return false
	}
	if tokens[i+1].Value != "=" {
		return false
	}
	return isExplainOptionValueToken(tokens[i+2])
}

// isExplainInnerStartToken 判断 token 是否为内层语句起始。
func isExplainInnerStartToken(tokens []Token, i int) bool {
	if i < 0 || i >= len(tokens) {
		return false
	}
	tok := tokens[i]
	if tok.Value == "(" {
		return true
	}
	if tok.IsKeyword("SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "VALUES", "TABLE") {
		return true
	}
	if strings.EqualFold(tok.Value, "MERGE") && i+1 < len(tokens) && strings.EqualFold(tokens[i+1].Value, "INTO") {
		return true
	}
	return false
}
