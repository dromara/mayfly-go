package sqlexec

import (
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// rowFilterSQLSafe 行过滤改写的词法层兜底。
//
// 解析器对未建模结构可能静默截断（CTE/子查询/集合操作），词法层再兜一道：
// 只允许恰好一个 SELECT，且字符串/引用标识符之外不得出现关联、集合、CTE、写目标、
// 分组/锁、注释或多语句分号。用词法扫描而不是子串匹配：`selection` 列名、
// `note = 'select'`、`'a join b'` 这类字面量/标识符内容不应被误判。
//
// 字符串、引用标识符、注释与方言字面量（PG dollar-quote、Oracle q-quote 等）的边界
// 统一走 tokenizer.DialectConfig.SkipRegion：方言语义只有一份实现，此处只消费区域分类；
// 注释、分号、未闭合字面量一律拒绝（不可安全改写即拒绝）。
func rowFilterSQLSafe(sql string, cfg tokenizer.DialectConfig) bool {
	tokens, ok := rowFilterScanTokens(sql, cfg)
	if !ok {
		return false
	}
	return rowFilterTokensSafe(tokens)
}

// rowFilterScanTokens 扫描出字符串/引用标识符/注释之外的关键字 token。
// ok=false 表示见到注释、分号、未闭合字面量等直接判不安全的形态。
func rowFilterScanTokens(sql string, cfg tokenizer.DialectConfig) (tokens []string, ok bool) {
	n := len(sql)
	tokens = make([]string, 0, 16)
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			tokens = append(tokens, strings.ToLower(word.String()))
			word.Reset()
		}
	}
	for i := 0; i < n; {
		c := sql[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			flush()
			i++
			continue
		}
		if c == ';' {
			return nil, false
		}
		if end, kind, closed, hit := cfg.SkipRegion(sql, i); hit {
			switch kind {
			case tokenizer.RegionLineComment, tokenizer.RegionBlockComment:
				// 注释（含 MySQL 可执行注释）一律拒绝：注释后的结构无法按单一语义证明
				return nil, false
			default:
				// 字符串、引用标识符、替代引用字面量、dollar-quote：内容不作为结构关键字参与判定
				if !closed {
					return nil, false
				}
				flush()
				i = end
				continue
			}
		}
		if isRowFilterIdentStart(c) {
			for i < n && isRowFilterIdentPart(sql[i]) {
				word.WriteByte(sql[i])
				i++
			}
			continue
		}
		flush()
		i++
	}
	flush()
	return tokens, true
}

// rowFilterTokensSafe 校验 token 序列：恰好一个 SELECT，无禁止关键字/短语。
func rowFilterTokensSafe(tokens []string) bool {
	selects := 0
	for i, token := range tokens {
		switch token {
		case "select":
			selects++
		case "join", "straight_join", "union", "with", "into", "having":
			return false
		}
		if rowFilterHasPhrase(tokens, i, "group", "by") ||
			rowFilterHasPhrase(tokens, i, "connect", "by") ||
			rowFilterHasPhrase(tokens, i, "for", "update") ||
			rowFilterHasPhrase(tokens, i, "for", "share") ||
			rowFilterHasPhrase(tokens, i, "lock", "in", "share", "mode") {
			return false
		}
	}
	return selects == 1
}

func rowFilterHasPhrase(tokens []string, i int, phrase ...string) bool {
	if i+len(phrase) > len(tokens) {
		return false
	}
	for j, want := range phrase {
		if tokens[i+j] != want {
			return false
		}
	}
	return true
}

func isRowFilterIdentStart(b byte) bool {
	return b == '_' || b == '$' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b >= 0x80
}

func isRowFilterIdentPart(b byte) bool {
	return isRowFilterIdentStart(b) || (b >= '0' && b <= '9')
}
