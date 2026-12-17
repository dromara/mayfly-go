package sqlstmt

import (
	"strconv"
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// 分页改写约定：
//   - 尾部分号与空白保留在原位，分页子句插在分号之前；
//   - 尾部行锁子句（FOR UPDATE / FOR NO KEY UPDATE / FOR SHARE / FOR KEY SHARE /
//     LOCK IN SHARE MODE）保持在最后：分页子句插在锁子句之前
//     （MySQL/Oracle 要求 LIMIT/OFFSET/FETCH 在锁子句之前，避免生成非法 SQL）；
//   - 无 LIMIT 仅 OFFSET 的形态按方言区分：PG/CH 用纯 OFFSET，MySQL 用最大 LIMIT 占位，
//     SQLite 用 LIMIT -1（其 OFFSET 必须跟在 LIMIT 之后）；
//   - SQL Server 需要顶层 ORDER BY，按 token 深度判定（子查询/窗口函数内的 ORDER BY 不算）。

// paginationDefaultConfig 未显式传入方言能力表时的通用词法配置（兼容常见引用与注释）
var paginationDefaultConfig = tokenizer.DialectConfig{
	IdentQuoting: tokenizer.IdentQuoting{
		Prefix: '"', Suffix: '"', BacktickAsIdentifier: true, DoubleQuoteAsIdentifier: true, BracketQuote: true,
	},
	BackslashEscape:    true,
	DollarQuote:        true,
	EscapeStringPrefix: true,
	AltQuoteLiteral:    true,
	NestedBlockComment: true,
}

// paginationLexConfig 取调用方方言能力表；未提供时用通用配置
func paginationLexConfig(overrides []tokenizer.DialectConfig) tokenizer.DialectConfig {
	if len(overrides) > 0 {
		return overrides[0]
	}
	return paginationDefaultConfig
}

// tokenDepths 计算每个 token 所在的括号深度（"(" 自身记在外层，其内 token 记 +1）
func tokenDepths(tokens []tokenizer.Token) []int {
	depths := make([]int, len(tokens))
	depth := 0
	for i, tok := range tokens {
		if tok.IsEOF() {
			depths[i] = depth
			continue
		}
		if tok.Value == ")" && depth > 0 {
			depth--
		}
		depths[i] = depth
		if tok.Value == "(" {
			depth++
		}
	}
	return depths
}

// splitSQLTerminator 拆分尾部空白与分号：body 为有效语句体，suffix 为需原样保留在末尾的后缀。
// 多语句/空语句输入保持原样（仅剥离尾部分号与尾随空白后仍非空时才会改写）。
func splitSQLTerminator(sql string) (body, suffix string) {
	end := len(sql)
	i := end
	for i > 0 && isPaginationSpace(sql[i-1]) {
		i--
	}
	ws := sql[i:end]
	semis := ""
	for i > 0 && sql[i-1] == ';' {
		semis = ";" + semis
		i--
	}
	// 分号与尾随空白之间若还有空白，一并归入 suffix 前缀保留其相对位置
	spBefore := i
	for spBefore > 0 && isPaginationSpace(sql[spBefore-1]) {
		spBefore--
	}
	body = sql[:spBefore]
	if spBefore == i {
		return body, semis + ws
	}
	return body, sql[spBefore:i] + semis + ws
}

func isPaginationSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// isLockClauseStart 判断 tokens[i] 处是否为行锁子句起始（FOR UPDATE / FOR NO KEY UPDATE /
// FOR SHARE / FOR KEY SHARE；不匹配 FOR JSON/XML/SYSTEM_TIME 等修饰）
func isLockClauseStart(tokens []tokenizer.Token, i int) bool {
	if !strings.EqualFold(tokens[i].Value, "FOR") {
		return false
	}
	wordAt := func(off int) string {
		if i+off >= len(tokens) {
			return ""
		}
		t := tokens[i+off]
		if t.IsEOF() {
			return ""
		}
		return strings.ToUpper(t.Value)
	}
	switch wordAt(1) {
	case "UPDATE", "SHARE":
		return true
	case "NO":
		return wordAt(2) == "KEY" && wordAt(3) == "UPDATE"
	case "KEY":
		return wordAt(2) == "SHARE"
	}
	return false
}

// trailingLockClauseStart 返回顶层尾部行锁子句的起始字节偏移；无锁子句返回 -1。
// 按括号深度只认顶层子句，注释/字符串/引用标识符由词法器排除。
func trailingLockClauseStart(sql string, cfg tokenizer.DialectConfig) int {
	tokens := tokenizer.New(sql, cfg).Tokens
	depths := tokenDepths(tokens)
	for i, tok := range tokens {
		if tok.IsEOF() {
			break
		}
		if depths[i] != 0 {
			continue
		}
		if isLockClauseStart(tokens, i) {
			return tok.Pos
		}
		if strings.EqualFold(tok.Value, "LOCK") && i+3 < len(tokens) &&
			strings.EqualFold(tokens[i+1].Value, "IN") &&
			strings.EqualFold(tokens[i+2].Value, "SHARE") &&
			strings.EqualFold(tokens[i+3].Value, "MODE") {
			return tok.Pos
		}
	}
	return -1
}

// hasTopLevelSemicolon 判断 body 中是否存在顶层分号（多语句输入）；
// 字符串/注释/括号内的分号不计。
func hasTopLevelSemicolon(body string, cfg tokenizer.DialectConfig) bool {
	tokens := tokenizer.New(body, cfg).Tokens
	depths := tokenDepths(tokens)
	for i, tok := range tokens {
		if tok.IsEOF() {
			break
		}
		if depths[i] == 0 && tok.Value == ";" {
			return true
		}
	}
	return false
}

// insertPaginationClause 将分页子句插到 body 的顶层尾部行锁子句之前，并保留尾部分号/空白。
func insertPaginationClause(sql, clause string, cfg tokenizer.DialectConfig) string {
	if clause == "" {
		return sql
	}
	body, suffix := splitSQLTerminator(sql)
	if strings.TrimSpace(body) == "" || hasTopLevelSemicolon(body, cfg) {
		return sql
	}
	before, after := body, ""
	if lockPos := trailingLockClauseStart(body, cfg); lockPos >= 0 {
		before = body[:lockPos]
		after = body[lockPos:]
	}
	before = strings.TrimRight(before, " \t\r\n")
	after = strings.TrimLeft(after, " \t\r\n")
	if before == "" {
		return sql
	}
	if after == "" {
		return before + " " + clause + suffix
	}
	return before + " " + clause + " " + after + suffix
}

// limitOffsetClause 构造 LIMIT/OFFSET 子句体；
// offsetOnly 为 limit<=0 且 offset>0 时使用的无界上限写法（PG/CH 为空串，直接仅输出 OFFSET）。
func limitOffsetClause(offset, limit int64, offsetOnly string) string {
	switch {
	case limit > 0 && offset > 0:
		return "LIMIT " + strconv.FormatInt(limit, 10) + " OFFSET " + strconv.FormatInt(offset, 10)
	case limit > 0:
		return "LIMIT " + strconv.FormatInt(limit, 10)
	case offset > 0:
		if offsetOnly == "" {
			return "OFFSET " + strconv.FormatInt(offset, 10)
		}
		return offsetOnly + " OFFSET " + strconv.FormatInt(offset, 10)
	}
	return ""
}

// DefaultRewritePagination 默认分页改写（标准 LIMIT/OFFSET 语法）。
// 适用于 PostgreSQL/ClickHouse 等支持纯 OFFSET（无 LIMIT 时）的方言；
// MySQL/SQLite 的 offset-only 形态分别由 MysqlRewritePagination/SqliteRewritePagination 处理。
// 尾部分号与锁子句会被正确处理（分页子句插在二者之前）。
func DefaultRewritePagination(sql string, offset, limit int64, cfg ...tokenizer.DialectConfig) string {
	if limit <= 0 && offset <= 0 {
		return sql
	}
	conf := paginationLexConfig(cfg)
	return insertPaginationClause(sql, limitOffsetClause(offset, limit, ""), conf)
}

// PgsqlRewritePagination PostgreSQL 分页改写（LIMIT n OFFSET m；仅 offset 时用 OFFSET m）
func PgsqlRewritePagination(sql string, offset, limit int64, cfg ...tokenizer.DialectConfig) string {
	return DefaultRewritePagination(sql, offset, limit, cfg...)
}

// MysqlRewritePagination MySQL 分页改写：仅 offset 时必须以最大 LIMIT 占位
// （MySQL 不支持单独的 OFFSET，LIMIT -1 也不是合法语法）。
func MysqlRewritePagination(sql string, offset, limit int64, cfg ...tokenizer.DialectConfig) string {
	if limit <= 0 && offset <= 0 {
		return sql
	}
	conf := paginationLexConfig(cfg)
	return insertPaginationClause(sql, limitOffsetClause(offset, limit, "LIMIT 18446744073709551615"), conf)
}

// SqliteRewritePagination SQLite 分页改写：SQLite 的 OFFSET 必须跟在 LIMIT 之后，
// 仅 offset 时用 LIMIT -1（SQLite 文档约定的无上限写法）。
func SqliteRewritePagination(sql string, offset, limit int64, cfg ...tokenizer.DialectConfig) string {
	if limit <= 0 && offset <= 0 {
		return sql
	}
	conf := paginationLexConfig(cfg)
	return insertPaginationClause(sql, limitOffsetClause(offset, limit, "LIMIT -1"), conf)
}

// hasTopLevelOrderBy 判断 body 中是否存在顶层 ORDER BY（括号深度 0，排除子查询/窗口函数内的 ORDER BY）
func hasTopLevelOrderBy(tokens []tokenizer.Token, depths []int, bodyLen int) bool {
	for i, tok := range tokens {
		if tok.IsEOF() || tok.Pos >= bodyLen {
			break
		}
		if depths[i] != 0 || !strings.EqualFold(tok.Value, "ORDER") {
			continue
		}
		if i+1 < len(tokens) && depths[i+1] == 0 && strings.EqualFold(tokens[i+1].Value, "BY") {
			return true
		}
	}
	return false
}

// mssqlTrailingClauseStart 返回 T-SQL 尾随子句（OPTION (...)、FOR JSON/XML）的起始偏移；无则 -1。
// ORDER BY / OFFSET-FETCH 需插在这些子句之前。
func mssqlTrailingClauseStart(body string, cfg tokenizer.DialectConfig) int {
	tokens := tokenizer.New(body, cfg).Tokens
	depths := tokenDepths(tokens)
	for i, tok := range tokens {
		if tok.IsEOF() {
			break
		}
		if depths[i] != 0 {
			continue
		}
		if strings.EqualFold(tok.Value, "OPTION") {
			return tok.Pos
		}
		if strings.EqualFold(tok.Value, "FOR") && i+1 < len(tokens) && depths[i+1] == 0 {
			next := strings.ToUpper(tokens[i+1].Value)
			if next == "JSON" || next == "XML" {
				return tok.Pos
			}
		}
	}
	return -1
}

// MssqlRewritePagination SQL Server 分页改写（OFFSET-FETCH 语法）。
// SQL Server 要求 OFFSET-FETCH 必须跟在顶层 ORDER BY 后面；
// 若原 SQL 顶层不含 ORDER BY（子查询/OVER() 内的 ORDER BY 不算），自动插入占位排序
// "ORDER BY (SELECT NULL)"。分页子句插在 OPTION/FOR JSON/FOR XML 与尾部分号之前。
func MssqlRewritePagination(sql string, offset, limit int64, cfg ...tokenizer.DialectConfig) string {
	if limit <= 0 && offset <= 0 {
		return sql
	}
	conf := paginationLexConfig(cfg)
	body, suffix := splitSQLTerminator(sql)
	if strings.TrimSpace(body) == "" || hasTopLevelSemicolon(body, conf) {
		return sql
	}
	if offset < 0 {
		offset = 0
	}
	tailClausePos := mssqlTrailingClauseStart(body, conf)
	if tailClausePos < 0 {
		tailClausePos = len(body)
	}
	before := strings.TrimRight(body[:tailClausePos], " \t\r\n")
	after := strings.TrimLeft(body[tailClausePos:], " \t\r\n")
	tokens := tokenizer.New(body, conf).Tokens
	depths := tokenDepths(tokens)
	clause := ""
	if !hasTopLevelOrderBy(tokens, depths, tailClausePos) {
		// 使用 (SELECT NULL) 作为占位排序：语义为任意顺序，满足语法要求
		clause += "ORDER BY (SELECT NULL) "
	}
	clause += "OFFSET " + strconv.FormatInt(offset, 10) + " ROWS"
	if limit > 0 {
		clause += " FETCH NEXT " + strconv.FormatInt(limit, 10) + " ROWS ONLY"
	}
	if before == "" {
		return sql
	}
	if after == "" {
		return before + " " + clause + suffix
	}
	return before + " " + clause + " " + after + suffix
}

// OracleRewritePagination Oracle 12c+ 分页改写（OFFSET-FETCH 语法）。
// Oracle 不强制要求 ORDER BY；分页子句插在尾部 FOR UPDATE 锁子句与分号之前。
func OracleRewritePagination(sql string, offset, limit int64, cfg ...tokenizer.DialectConfig) string {
	if limit <= 0 && offset <= 0 {
		return sql
	}
	conf := paginationLexConfig(cfg)
	parts := make([]string, 0, 2)
	if offset > 0 {
		parts = append(parts, "OFFSET "+strconv.FormatInt(offset, 10)+" ROWS")
	}
	if limit > 0 {
		parts = append(parts, "FETCH NEXT "+strconv.FormatInt(limit, 10)+" ROWS ONLY")
	}
	return insertPaginationClause(sql, strings.Join(parts, " "), conf)
}
