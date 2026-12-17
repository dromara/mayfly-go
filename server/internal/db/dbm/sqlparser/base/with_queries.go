package base

// WITH 语句结构化查询提取：把 CTE 的 SELECT 主体与主查询解析为 SelectStmt 树，
// 供能力校验/分析递归检查。仅作为增量结构信息，任何形态解析不出时返回 nil，
// 不影响 WithStmt 的文本、MainType 判定与既有分类语义。

import (
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// parseWithQueries 从 WITH 语句原文中提取各 SELECT 查询体（CTE 与主查询）。
// 只处理以 WITH 开头（允许前导空白）的文本；括号包裹的顶层 WITH 不提取（保守返回 nil）。
func parseWithQueries(sql string, cfg tokenizer.DialectConfig) []*sqlstmt.SelectStmt {
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";"))
	if body == "" {
		return nil
	}
	lx := NewLexer(body, cfg)
	if !lx.Current().IsKeyword("WITH") {
		return nil
	}
	lx.Consume() // WITH
	// RECURSIVE 在部分方言（如 PG）中并非保留字，按词值而非 TokenKeyword 判定
	if lx.IsWord("RECURSIVE") {
		lx.Consume()
	}

	var queries []*sqlstmt.SelectStmt
	for !lx.Current().IsEOF() {
		// CTE 名（可引用）+ 可选列清单
		if !lx.IsUsableName() {
			break
		}
		lx.Consume()
		if lx.Current().Value == "(" {
			lx.SkipParentheses()
		}
		if !lx.Current().IsKeyword("AS") {
			break
		}
		lx.Consume()
		// PG 物化提示：AS [NOT] MATERIALIZED (...)
		for lx.IsWord("NOT", "MATERIALIZED") {
			lx.Consume()
		}
		if lx.Current().Value != "(" {
			break
		}
		openIdx := lx.Pos
		lx.SkipParentheses()
		if lx.Pos <= openIdx+1 || lx.Pos > lx.Length {
			break
		}
		openTok := lx.Tokens[openIdx]
		closeTok := lx.Tokens[lx.Pos-1]
		if openTok.End < closeTok.Pos {
			queries = append(queries, parseQueryBodyQueries(lx.SQL[openTok.End:closeTok.Pos], cfg)...)
		}

		// PG 递归 CTE 尾随 SEARCH/CYCLE 子句：跳过直到下一个 CTE 逗号或主语句起始
		if lx.IsWord("SEARCH", "CYCLE") {
			for !lx.Current().IsEOF() && lx.Current().Value != "," && !isWithMainStart(lx) {
				if lx.Current().Value == "(" {
					lx.SkipParentheses()
					continue
				}
				lx.Consume()
			}
		}
		if lx.Current().Value == "," {
			lx.Consume()
			continue
		}
		break
	}

	if !lx.Current().IsEOF() {
		mainSQL := lx.SQL[lx.Current().Pos:]
		queries = append(queries, parseQueryBodyQueries(mainSQL, cfg)...)
	}
	return queries
}

// isWithMainStart 当前位置是否为主语句起始（用于跳过 SEARCH/CYCLE 子句）
func isWithMainStart(lx *Lexer) bool {
	tok := lx.Current()
	if tok.IsKeyword("SELECT", "VALUES", "TABLE", "INSERT", "UPDATE", "DELETE", "WITH") {
		return true
	}
	if tok.Value == "(" && lx.isQueryStatementStartAt(lx.Pos) {
		return true
	}
	return isMergeAt(lx.Tokens, lx.Pos)
}

// parseQueryBodyQueries 解析单个查询体文本为 SelectStmt 列表；
// 嵌套 WITH 递归提取，非查询/DML 主体返回 nil（不影响外层 MainType 判定）。
func parseQueryBodyQueries(sql string, cfg tokenizer.DialectConfig) []*sqlstmt.SelectStmt {
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";"))
	if body == "" {
		return nil
	}
	lx := NewLexer(body, cfg)
	if lx.Current().IsKeyword("WITH") {
		return parseWithQueries(body, cfg)
	}
	if !(lx.Current().IsKeyword("SELECT", "VALUES", "TABLE") || lx.Current().Value == "(") {
		return nil
	}
	sel, ok := lx.parseSelectStatement()
	if !ok || sel == nil {
		return nil
	}
	return []*sqlstmt.SelectStmt{sel}
}
