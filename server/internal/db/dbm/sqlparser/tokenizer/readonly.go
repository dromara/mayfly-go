package tokenizer

import (
	"strings"
	"unicode/utf8"
)

// readOnlyLeadingKeywords 未结构化建模语句的只读白名单。
//
// 这些动词开头的语句不会写业务数据（导航/会话/事务/维护类）。采用白名单而非黑名单：
// 漏登记一个写动词的后果是「写语句被当只读执行」（绕过审批与审计），而多登记一个无害动词
// 只会让它多走一次写通道，方向安全。
//
// 刻意不登记（按可能写处理）：CALL/EXEC/EXECUTE（过程体可写）、DO（可执行表达式）、
// PREPARE（后续可执行写）、LOAD DATA / COPY FROM（批量写入）、FLUSH/KILL/LOCK（管理写）。
var readOnlyLeadingKeywords = map[string]bool{
	"SHOW": true, "EXPLAIN": true, "DESC": true, "DESCRIBE": true,
	"SET": true, "USE": true, "RESET": true, "DISCARD": true,
	"BEGIN": true, "START": true, "COMMIT": true, "ROLLBACK": true,
	"SAVEPOINT": true, "RELEASE": true, "DEALLOCATE": true,
	// 维护类：只改统计信息/回收空间，不改业务数据
	"VACUUM": true, "ANALYZE": true, "PRAGMA": true, "CHECKPOINT": true,
}

// writeLeadingKeywords 明确会写数据的首词。与只读白名单互补：用于把「已知写」与
// 「完全未知」区分开，便于分类器给出更准确的类型（两者都走写通道，fail-closed 一致）。
var writeLeadingKeywords = map[string]bool{
	"CALL": true, "EXEC": true, "EXECUTE": true, "DO": true, "PREPARE": true,
	"LOAD": true, "COPY": true, "FLUSH": true, "KILL": true, "LOCK": true, "UNLOCK": true,
}

// txnModeWords BEGIN/START 事务起始语句允许携带的修饰词（事务模式/隔离级别等）。
// BEGIN 之后的每个整词都必须在此集合内，否则视为过程块/批处理块起始（块体可能含写语句）。
var txnModeWords = map[string]bool{
	"transaction": true, "tran": true, "work": true, "distributed": true,
	"deferred": true, "immediate": true, "exclusive": true, "commented": true,
	"isolation": true, "level": true, "read": true, "write": true, "only": true,
	"committed": true, "uncommitted": true, "repeatable": true, "serializable": true,
	"deferrable": true, "not": true, "with": true, "consistent": true,
	"snapshot": true, "chain": true, "no": true,
}

// IsReadOnlyLeadingKeyword 判定首词是否属于只读白名单。
//
// 大小写归一放在函数内部：tokenizer.LeadingKeyword 返回小写、ACL 侧取到的是大写，
// 调用点各转一次迟早漏一处（本轮 DESC 就是这么被判成"可能写"的）。
func IsReadOnlyLeadingKeyword(keyword string) bool {
	return readOnlyLeadingKeywords[strings.ToUpper(strings.TrimSpace(keyword))]
}

// IsWriteLeadingKeyword 判定首词是否属于已明确会写数据的动词（同样大小写不敏感）。
func IsWriteLeadingKeyword(keyword string) bool {
	return writeLeadingKeywords[strings.ToUpper(strings.TrimSpace(keyword))]
}

// IsReadOnlyStatement 判定整条语句是否属于「确定只读」的未结构化语句：
// 首词命中只读白名单，并对 BEGIN/START 的二义性做消解。
//
// BEGIN/START 既是事务控制（BEGIN; / BEGIN TRANSACTION / START TRANSACTION），
// 也是过程块/批处理块的起始（Oracle PL/SQL `BEGIN DELETE FROM t; END;`、T-SQL `BEGIN TRY ...`）：
// 后者块体内可含写语句，不能按首词白名单直接放行。仅当其后只出现事务修饰词时判只读，
// 其余形态（出现其他语句词、字面量或未知符号）一律按可能写处理（fail-closed）。
func IsReadOnlyStatement(sql string, cfg DialectConfig) bool {
	kw := LeadingKeyword(sql, cfg)
	if !IsReadOnlyLeadingKeyword(kw) {
		return false
	}
	switch kw {
	case "begin", "start":
		_, end := leadingKeywordSpan(sql, cfg)
		return txnHeadReadOnly(sql, end, cfg, kw == "start")
	case "explain":
		// EXPLAIN ANALYZE 会真正执行内层语句，不能按只读放行
		_, analyze := ExplainInnerStart(New(sql, cfg).Tokens, 0)
		return !analyze
	}
	return true
}

// txnHeadReadOnly 消解 BEGIN/START 之后的内容是否只构成事务控制语句。
// startMode=true 时要求首个词必须是 TRANSACTION/TRAN/WORK（START 没有裸形态）。
func txnHeadReadOnly(sql string, from int, cfg DialectConfig, startMode bool) bool {
	words := 0
	terminated := false
	for i := from; i < len(sql); {
		if end, kind, closed, ok := cfg.SkipRegion(sql, i); ok {
			switch kind {
			case RegionLineComment:
				i = end
				continue
			case RegionBlockComment:
				if cfg.IsExecutableComment(sql, i) {
					if terminated {
						return false
					}
					i += 2
					continue
				}
				if !closed {
					return false
				}
				i = end
				continue
			default:
				// 字符串/引用标识符/替代引用/dollar 区域不可能是事务修饰语
				return false
			}
		}
		r, size := utf8.DecodeRuneInString(sql[i:])
		if isScannerSpace(r) {
			i += size
			continue
		}
		switch sql[i] {
		case ';':
			if startMode && words == 0 {
				return false
			}
			// 分号后只允许空白/注释/额外分号：出现任何代码说明是多语句串，按可能写处理
			terminated = true
			i++
			continue
		case ',':
			if terminated {
				return false
			}
			i++
			continue
		}
		if terminated || !IsWordStart(i, sql) {
			return false
		}
		word, end := readWordLower(sql, i)
		i = end
		words++
		if startMode && words == 1 && word != "transaction" && word != "tran" && word != "work" {
			return false
		}
		if !txnModeWords[word] {
			return false
		}
	}
	return !(startMode && words == 0)
}
