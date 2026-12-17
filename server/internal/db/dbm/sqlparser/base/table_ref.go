package base

// 表引用、JOIN 与 FROM 子句的统一解析实现。
//
// 四方言曾各写一份近似代码，漂移会以「静默少解析一段」暴露：
//   - 派生表分支曾把别名一并写进 TableRef.Name（四方言全中），使下游按文本再解析内层 SQL 时多带一段；
//   - 括号内子查询在部分方言走「递归建树」而树实际被丢弃（TableRef 无子查询字段，
//     脱敏血缘是按 Name 文本重新解析的），且遇 `(SELECT ... UNION SELECT ...) x` 会在 UNION 处停下，
//     把别名与其后的 WHERE 整段丢掉；
//   - IsJoinStart 含 STRAIGHT_JOIN 但各方言的 parseJoinClause 无对应分支，且该词从未登记为关键字。
//
// 因此这里统一实现：结构差异交由词法能力表（tokenizer.DialectConfig）表达，语法骨架只留一份。

import (
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// parseTableRef 解析单个表引用：schema.table、带/不带引用符、别名（AS 或隐式）、派生表与括号表。
//
// 派生表只消费括号内容而不递归建子查询树：TableRef 不持有子查询节点，递归产物无人消费；
// 且 SkipParentheses 按括号配对消费，天然能吃下 UNION 等任何内层形态。
// Name 只保留括号表达式本身，别名交给 Alias（下游据此重新解析内层 SQL）。
func (l *Lexer) parseTableRef() sqlstmt.TableRef {
	// PG 的 `FROM ONLY t`：仅当本方言把 ONLY 声明为关键字（PG 系）时才作修饰词消费；
	// 其他方言里 only 可是普通表名（如 MySQL `FROM only`），不能无条件吞掉。
	if l.Current().IsKeyword("ONLY") {
		l.Consume()
	}
	// LATERAL 是数据源修饰词（仅声明该关键字的方言），消费后继续解析括号派生表。
	isLateral := false
	if l.Current().IsKeyword("LATERAL") {
		l.Consume()
		isLateral = true
	}
	// 括号项：派生表或括号表名列表
	if l.Current().Value == "(" {
		start := l.Pos
		// 派生表：尝试将括号内子查询解析为结构化 SelectStmt 树（Name 仍保留括号原文，向后兼容）；
		// 括号内非查询形态（如 `(t1, t2)`）或解析失败时回退为平衡括号跳过，Subquery 为 nil
		var sub *sqlstmt.SelectStmt
		consumed := false
		if parsed, ok := l.parseQueryTerm(); ok && parsed != nil {
			consumed = true
			if parsed.Base.Text != "" || len(parsed.Items) > 0 || len(parsed.From) > 0 || len(parsed.Unions) > 0 {
				sub = parsed
			}
		}
		if !consumed {
			// parseQueryTerm 失败时已自行回退起始位置；统一重新从 '(' 跳过平衡括号
			l.Pos = start
			l.SkipParentheses()
		}
		ref := sqlstmt.TableRef{
			Name:     l.TextFromExclusive(start),
			Lateral:  isLateral,
			Subquery: sub,
		}
		l.finishTableRef(&ref)
		return ref
	}

	if !l.IsUsableName() {
		return sqlstmt.TableRef{}
	}

	// 逐段吃掉 a.b.c...：段数不限（mysql 的 db.table、T-SQL 的 server.db.schema.table）。
	// 最后一段是表名，之前的段合成限定前缀写入 Schema——
	// 消费方（回滚采集层）只看 Schema 是否非空来判定「跨 schema 限定，无法按默认库定位」，
	// 因此 n 段与 2 段同样被 fail-closed，不会因为段数变化而漏判
	segments := []string{l.Consume().Value}
	for l.Current().Value == "." && l.isUsableNameAt(1) {
		l.Consume()
		segments = append(segments, l.Consume().Value)
	}

	backtickQuoted, bracketQuoted, doubleQuoted := false, false, false
	for _, seg := range segments {
		if strings.HasPrefix(seg, "`") {
			backtickQuoted = true
		}
		if strings.HasPrefix(seg, "[") {
			bracketQuoted = true
		}
		if strings.HasPrefix(seg, `"`) {
			doubleQuoted = true
		}
	}
	ref := sqlstmt.TableRef{
		Name:           l.Unquote(segments[len(segments)-1]),
		Lateral:        isLateral,
		BacktickQuoted: backtickQuoted,
		BracketQuoted:  bracketQuoted,
		DoubleQuoted:   doubleQuoted,
	}
	if len(segments) > 1 {
		qualifiers := make([]string, 0, len(segments)-1)
		for _, seg := range segments[:len(segments)-1] {
			qualifiers = append(qualifiers, l.Unquote(seg))
		}
		ref.Schema = strings.Join(qualifiers, ".")
	}

	// MySQL 表级分区选择：t PARTITION (p0, p1) 位于表名与别名之间
	if l.IsWord("PARTITION") && l.Peek(1).Value == "(" {
		l.Consume()
		l.SkipParentheses()
	}
	l.finishTableRef(&ref)
	return ref
}

// finishTableRef 消费表引用之后的后缀子句：PIVOT/UNPIVOT、闪回、别名与表提示。
// 普通表与派生表共用同一路径：派生表曾在此处早退，使 `(SELECT ...) PIVOT (...)`
// 的 PIVOT 与后续括号被当成额外 FROM 表，生成非法 SQL。
func (l *Lexer) finishTableRef(ref *sqlstmt.TableRef) {
	// Oracle PIVOT/UNPIVOT 子句：PIVOT (...) 紧跟在表引用后（在别名之前）
	if pivotText, ok := l.tryConsumePivot(); ok {
		ref.Pivot = true
		ref.PivotText = pivotText
	}
	// Oracle 闪回查询：AS OF TIMESTAMP/SCN ...（仅在声明 FlashbackQuery 能力的方言生效，
	// 用 AS OF 词对判定，不与普通 AS alias 冲突）
	if flashbackText, ok := l.tryConsumeFlashback(); ok {
		ref.Flashback = true
		ref.FlashbackText = flashbackText
	}
	ref.Alias = l.parseOptionalTableAlias()
	// 别名之后仍可能跟索引提示（JOIN t2 USE INDEX (idx) ON ...）、FINAL/SAMPLE/WITH(NOLOCK)，一并消费并回填标记
	hints := l.skipTableHints()
	ref.IndexHint = hints.indexHint
	ref.NoLock = hints.noLock
	ref.Final = hints.final
	ref.Sample = hints.sample
	ref.HintsText = hints.text
}

// tableHintFlags 表级提示消费结果：consumed 表示是否整体消费过提示，
// 其余字段回填到 TableRef 的对应结构标记供能力位校验使用，text 为提示原文供生成器回放
type tableHintFlags struct {
	consumed  bool
	indexHint bool
	noLock    bool
	final     bool
	sample    bool
	text      string
}

// skipTableHints 消费表级提示并返回结构标记：T-SQL 的 WITH (NOLOCK|UPDLOCK|...)、
// MySQL 的 USE|FORCE|IGNORE INDEX|KEY [FOR JOIN|ORDER BY|GROUP BY] (列清单)、
// ClickHouse 的 FINAL/SAMPLE、PG/T-SQL 的 TABLESAMPLE。
//
// MySQL 的提示是 `USE INDEX (...)` 而非 `USE (...)`：
// 只认「关键字后紧跟 (」时，INDEX 一词会被当作下一张表收进 FROM。
func (l *Lexer) skipTableHints() tableHintFlags {
	var flags tableHintFlags
	startPos := l.Pos
	for {
		if l.Current().IsKeyword("TABLESAMPLE") {
			// PG：TABLESAMPLE <method> ( <args> ) [REPEATABLE ( <seed> )]
			// T-SQL：TABLESAMPLE ( <n> [PERCENT | ROWS] ) [REPEATABLE ( <seed> )]
			// 采样修饰不改变被作用的表，但必须整体消费，否则方法名/括号内容会被当成下一张表
			l.Consume()
			if l.Current().Value == "(" {
				l.SkipParentheses() // T-SQL 直接跟参数括号，无方法名
			} else {
				l.Consume() // PG 采样方法名
				if l.Current().Value == "(" {
					l.SkipParentheses()
				}
			}
			if l.IsWord("REPEATABLE") {
				l.Consume()
				if l.Current().Value == "(" {
					l.SkipParentheses()
				}
			}
			flags.consumed = true
			flags.sample = true
			continue
		}
		if l.Current().IsKeyword("FINAL") {
			// ClickHouse FINAL：强制合并去重，不改变被作用的表
			l.Consume()
			flags.consumed = true
			flags.final = true
			continue
		}
		if l.Current().IsKeyword("SAMPLE") {
			// ClickHouse SAMPLE k [OFFSET m]：表级采样，不改变被作用的表
			l.Consume()
			if isNumberToken(l.Current()) {
				l.Consume()
			} else if l.Current().Value == "(" {
				l.SkipParentheses()
			}
			if l.Current().IsKeyword("OFFSET") {
				l.Consume()
				if isNumberToken(l.Current()) {
					l.Consume()
				}
			}
			flags.consumed = true
			flags.sample = true
			continue
		}
		if l.Current().IsKeyword("WITH") && l.Peek(1).Value == "(" {
			l.Consume()
			parenStart := l.Pos
			l.SkipParentheses()
			// T-SQL WITH (NOLOCK) 表提示：按 token 识别 NOLOCK（避免 INDEX(nolock_idx) 之类误命中）
			if l.parenHasWord(parenStart, "NOLOCK") {
				flags.noLock = true
			}
			flags.consumed = true
			continue
		}
		if l.Current().IsKeyword("USE", "FORCE", "IGNORE") && l.Peek(1).IsKeyword("INDEX", "KEY") {
			l.Consume()
			l.Consume()
			if l.Current().IsKeyword("FOR") {
				l.Consume()
				l.Consume()
				if l.Current().IsKeyword("BY") {
					l.Consume()
				}
			}
			if l.Current().Value == "(" {
				l.SkipParentheses()
			}
			flags.consumed = true
			flags.indexHint = true
			continue
		}
		if flags.consumed {
			flags.text = strings.TrimSpace(l.TextFromConsumed(startPos))
		}
		return flags
	}
}

// parenHasWord 判断刚刚消费的括号片段（从 parenStart 起）中是否存在给定单词 token。
// 按词法 token 比对而非子串包含，避免 NOLOCK 子串误命中其他标识符。
func (l *Lexer) parenHasWord(parenStart int, word string) bool {
	text := l.TextFromExclusive(parenStart)
	for _, tok := range tokenizer.New(text, l.config).Tokens {
		if tok.IsEOF() {
			break
		}
		if strings.EqualFold(tok.Value, word) {
			return true
		}
	}
	return false
}

// tryConsumePivot 消费 PIVOT/UNPIVOT (...) 子句（位置性非保留词，按词值 + 后随括号判定），
// 返回子句原文与是否命中。
func (l *Lexer) tryConsumePivot() (string, bool) {
	if !(l.IsWord("PIVOT") || l.IsWord("UNPIVOT")) || l.Peek(1).Value != "(" {
		return "", false
	}
	start := l.Pos
	l.Consume()
	l.SkipParentheses()
	return strings.TrimSpace(l.TextFromConsumed(start)), true
}

// tryConsumeFlashback 消费 Oracle 闪回查询值：AS OF TIMESTAMP '...' / AS OF SCN n / AS OF <expr>。
// 仅在声明 FlashbackQuery 能力的方言生效，且必须是 AS + OF 词对，不与普通 AS 别名冲突。
// 返回子句原文与是否命中。
func (l *Lexer) tryConsumeFlashback() (string, bool) {
	if !l.config.Supports(tokenizer.FeatureFlashbackQuery) {
		return "", false
	}
	if !(l.IsWord("AS") && l.PeekIsWord(1, "OF")) {
		return "", false
	}
	start := l.Pos
	l.Consume() // AS
	l.Consume() // OF
	if l.IsWord("TIMESTAMP", "SCN") {
		l.Consume()
	}
	// 消费一个值表达式：括号 / 字符串 / 数字 / 函数调用 / 裸词
	switch {
	case l.Current().Value == "(":
		l.SkipParentheses()
	case l.Current().Type == tokenizer.TokenString || isNumberToken(l.Current()):
		l.Consume()
	case l.IsUsableName() && l.Peek(1).Value == "(":
		l.Consume()
		l.SkipParentheses()
	case l.IsUsableName():
		l.Consume()
	}
	return strings.TrimSpace(l.TextFromConsumed(start)), true
}

// isGlobalJoinStart 是否为 ClickHouse GLOBAL JOIN 起始（GLOBAL 后随 JOIN 或 join 前缀词）
func (l *Lexer) isGlobalJoinStart() bool {
	if !l.config.Supports(tokenizer.FeatureGlobalJoin) || !l.IsWord("GLOBAL") {
		return false
	}
	next := l.Peek(1)
	return next.IsKeyword("JOIN") || next.IsKeyword("LEFT", "RIGHT", "INNER", "FULL", "CROSS")
}

// tryConsumeGlobalJoinPrefix 在 JOIN 前缀词之后消费 GLOBAL 修饰（如 LEFT GLOBAL JOIN）
func (l *Lexer) tryConsumeGlobalJoinPrefix() bool {
	if !l.config.Supports(tokenizer.FeatureGlobalJoin) {
		return false
	}
	if l.IsWord("GLOBAL") && l.Peek(1).IsKeyword("JOIN") {
		l.Consume()
		return true
	}
	return false
}

// parseOptionalTableAlias 解析可选的表别名（AS 显式，或隐式的裸名称）
//
// 名称位一律走 IsUsableName：它已排除所有子句边界词与（声明了层次能力的方言的）
// `START WITH` / `CONNECT BY` 头部词对，因此 `FROM t START WITH ...` 里的 start
// 不会被当成别名而把整个层次子句吞掉，`FROM quick`（quick 是 mysql 登记的修饰词）
// 也不会解析成空表
func (l *Lexer) parseOptionalTableAlias() string {
	if l.Current().IsKeyword("AS") {
		l.Consume()
	}
	// 这些位置性词只在特定形态下不是别名，且全部由方言能力表/结构判据声明：
	//   - MySQL 索引提示 `USE|FORCE|IGNORE INDEX|KEY (...)`：若当别名，INDEX 会变成下一张表；
	//   - T-SQL 表提示 `WITH (...)`；
	//   - ClickHouse 的 FINAL/SAMPLE/PREWHERE/SETTINGS 修饰、ARRAY JOIN 与 GLOBAL JOIN 前缀；
	//   - PG/T-SQL 的 TABLESAMPLE 采样修饰；
	//   - Oracle PIVOT/UNPIVOT (...)、MySQL PARTITION (...)。
	if (l.Current().IsKeyword("USE", "FORCE", "IGNORE") && l.Peek(1).IsKeyword("INDEX", "KEY")) ||
		(l.Current().IsKeyword("WITH") && l.Peek(1).Value == "(") ||
		(l.Current().IsKeyword("DEFAULT") && l.Peek(1).IsKeyword("VALUES")) ||
		l.Current().IsKeyword("FINAL", "TABLESAMPLE", "SAMPLE", "SETTINGS", "PREWHERE") ||
		(l.Current().IsKeyword("ARRAY") && l.Peek(1).IsKeyword("JOIN")) ||
		(l.IsWord("PARTITION") && l.Peek(1).Value == "(") ||
		((l.IsWord("PIVOT") || l.IsWord("UNPIVOT")) && l.Peek(1).Value == "(") ||
		l.isGlobalJoinStart() || l.isModelClauseHead() {
		return ""
	}
	if !l.IsUsableName() {
		return ""
	}
	return l.Unquote(l.Consume().Value)
}

// parseJoinClause 解析一个 JOIN 子句（含 CROSS/NATURAL/STRAIGHT_JOIN 与 ON/USING 条件）。
// 起始 token 解析不出合法 JOIN 时恢复位置并返回 nil，由调用方退出循环（防止 Pos 不前进导致死循环）。
func (l *Lexer) parseJoinClause() *sqlstmt.JoinClause {
	start := l.Pos
	joinType := sqlstmt.JoinKindInner
	joined := false
	global := false
	feature := ""
	// ClickHouse GLOBAL JOIN / GLOBAL LEFT JOIN：GLOBAL 位于前缀词前
	if l.isGlobalJoinStart() {
		l.Consume() // GLOBAL
		global = true
	}

	switch {
	case l.Current().IsKeyword("STRAIGHT_JOIN"):
		// mysql 特有：等价于 INNER JOIN，仅强制左表先行；该 token 自身即连接词，后不再跟 JOIN
		l.Consume()
		joined = true
		feature = tokenizer.FeatureStraightJoin
	case l.Current().IsKeyword("LEFT"):
		l.Consume()
		l.ExpectValue("OUTER")
		if l.isArrayJoin() {
			l.skipArrayJoinClause(start)
			return nil
		}
		if l.tryConsumeGlobalJoinPrefix() {
			global = true
		}
		joinType = sqlstmt.JoinKindLeft
	case l.Current().IsKeyword("RIGHT"):
		l.Consume()
		l.ExpectValue("OUTER")
		if l.isArrayJoin() {
			l.skipArrayJoinClause(start)
			return nil
		}
		if l.tryConsumeGlobalJoinPrefix() {
			global = true
		}
		joinType = sqlstmt.JoinKindRight
	case l.Current().IsKeyword("FULL"):
		l.Consume()
		l.ExpectValue("OUTER")
		if l.isArrayJoin() {
			l.skipArrayJoinClause(start)
			return nil
		}
		if l.tryConsumeGlobalJoinPrefix() {
			global = true
		}
		joinType = sqlstmt.JoinKindFull
	case l.Current().IsKeyword("CROSS"):
		l.Consume()
		joinType = sqlstmt.JoinKindCross
		// T-SQL CROSS APPLY：右侧是表值函数/相关子查询，同样是被连接的数据源
		if l.Current().IsKeyword("APPLY") {
			l.Consume()
			joined = true
			feature = tokenizer.FeatureCrossApply
			// CROSS APPLY fn(x)：右侧可能是表值函数而非表——函数名不能进表清单
			// （表级 ACL 会在函数名上误命中）。括号内是参数，整段消费即可，原文存 Text 供生成。
			if l.IsUsableName() && l.Peek(1).Value == "(" {
				l.Consume()
				l.SkipParentheses()
				l.parseOptionalTableAlias()
				l.skipTableHints()
				return &sqlstmt.JoinClause{Kind: joinType, Text: l.TextFromConsumed(start), Global: global, Feature: feature}
			}
		}
	case l.isArrayJoin():
		// ClickHouse ARRAY JOIN：右侧是数组列/表达式，不是表——整段消费但不登记表引用
		l.skipArrayJoinClause(start)
		return nil
	case l.Current().IsKeyword("OUTER") && l.Peek(1).IsKeyword("APPLY"):
		// T-SQL OUTER APPLY：右侧数据源保留（表要进清单），语义同 LEFT JOIN
		l.Consume()
		l.Consume()
		joinType = sqlstmt.JoinKindLeft
		joined = true
		feature = tokenizer.FeatureCrossApply
	case l.Current().IsKeyword("NATURAL"):
		// NATURAL JOIN 无 ON/USING 条件（按同名列自动连接），仅标记连接类型；
		// IsJoinStart 已含 NATURAL（跨方言共用），此处必须消费，否则解析器停在 NATURAL
		// 使整个 JOIN 连同其后的 WHERE/ORDER 一起被丢弃
		l.Consume()
		joinType = sqlstmt.JoinKindNatural
	case l.Current().IsKeyword("INNER"):
		l.Consume()
		if l.isArrayJoin() {
			l.skipArrayJoinClause(start)
			return nil
		}
		if l.tryConsumeGlobalJoinPrefix() {
			global = true
		}
	}

	if !joined {
		if !l.Current().IsKeyword("JOIN") {
			l.Pos = start
			return nil
		}
		l.Consume()
	}

	tableRef := l.parseTableRef()
	if tableRef.Name == "" {
		l.Pos = start
		return nil
	}

	var onExpr *sqlstmt.Expr
	var usingCols []string
	if l.Current().IsKeyword("ON") {
		l.Consume()
		onExpr = l.ParseCondExpr(true)
	} else if l.Current().IsKeyword("USING") {
		// USING (c1, c2) 按同名列连接：结构回填列清单，同时消费括号防止其泄漏为 FROM 表
		l.Consume()
		if l.Current().Value == "(" {
			usingCols = l.parseColumnList()
		}
	}

	return &sqlstmt.JoinClause{
		Kind:    joinType,
		Table:   tableRef,
		On:      onExpr,
		Text:    l.TextFromExclusive(start),
		Global:  global,
		Using:   usingCols,
		Feature: feature,
	}
}

// parseFromTables 解析 FROM 后的表引用列表（逗号分隔），遇 JOIN 起始或子句边界结束。
// JOIN 由 parseJoinClauses 单独解析，使「逗号交叉表」与「显式 JOIN」在任意先后顺序下都能被吃下
func (l *Lexer) parseFromTables() []sqlstmt.TableRef {
	var tables []sqlstmt.TableRef
	for !l.Current().IsEOF() && !l.IsFromClauseEnd() {
		if l.Current().Value == "," {
			l.Consume()
			continue
		}
		if l.IsJoinStart() || l.Current().IsKeyword("JOIN") || l.isArrayJoin() || l.isGlobalJoinStart() {
			break
		}
		// 表提示：T-SQL 的 WITH (NOLOCK|UPDLOCK)、MySQL 的 USE|FORCE|IGNORE INDEX|KEY (...)、
		// ClickHouse FINAL/SAMPLE 等。提示不改变被作用的行列集合，但必须消费并回填结构标记，
		// 否则 INDEX 一词会被当成 FROM 的第二张表，让表级 ACL/策略在错误的表上命中。
		if hints := l.skipTableHints(); hints.consumed {
			if len(tables) > 0 {
				last := &tables[len(tables)-1]
				last.IndexHint = last.IndexHint || hints.indexHint
				last.NoLock = last.NoLock || hints.noLock
				last.Final = last.Final || hints.final
				last.Sample = last.Sample || hints.sample
				if hints.text != "" {
					if last.HintsText != "" {
						last.HintsText += " "
					}
					last.HintsText += hints.text
				}
			}
			continue
		}
		// 防御：解析无进展时退出，避免异常输入导致死循环
		before := l.Pos
		ref := l.parseTableRef()
		if l.Pos == before {
			break
		}
		if ref.Name != "" {
			tables = append(tables, ref)
		}
	}
	return tables
}

// parseJoinClauses 解析连续的 JOIN 子句链
func (l *Lexer) parseJoinClauses() []sqlstmt.JoinClause {
	var joins []sqlstmt.JoinClause
	for l.IsJoinStart() || l.Current().IsKeyword("JOIN") || l.isArrayJoin() || l.isGlobalJoinStart() {
		before := l.Pos
		join := l.parseJoinClause()
		if join == nil {
			// ARRAY JOIN 等“识别并整段消费但不建模表引用”的形态已推进位置，继续扫描后续 JOIN；
			// 未推进则说明是畸形输入，退出防止死循环
			if l.Pos > before {
				continue
			}
			break
		}
		joins = append(joins, *join)
	}
	return joins
}

// skipArrayJoinClause 消费 ClickHouse 的 `[LEFT] ARRAY JOIN <expr>[, <expr>]`（从 start 起算，
// 以便保留 LEFT 前缀供生成回放）：右侧是数组列/表达式而非表，只消费不建模表引用，
// 避免数组列名进入表清单；原文追加到 arrayJoinTexts 供 SELECT 骨架回填。
func (l *Lexer) skipArrayJoinClause(start int) {
	if l.Current().IsKeyword("ARRAY") {
		l.Consume() // ARRAY
	}
	l.Consume() // JOIN
	for !l.Current().IsEOF() && !l.IsFromClauseEnd() && l.Current().Value != ";" {
		if l.Current().Value == "(" {
			l.SkipParentheses()
			continue
		}
		l.Consume()
	}
	if text := strings.TrimSpace(l.TextFromConsumed(start)); text != "" {
		l.arrayJoinTexts = append(l.arrayJoinTexts, text)
	}
}
