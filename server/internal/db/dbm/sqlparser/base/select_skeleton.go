package base

// SELECT 语句骨架：投影、FROM/JOIN、WHERE、GROUP BY/HAVING、窗口/层次查询、ORDER BY、
// 集合操作、行限制、锁与 RETURNING 的统一解析实现。
//
// 与 base/stmt_skeleton.go 同一分层取向：语句级共享骨架住在 base、挂在 *Lexer 上，
// 方言只做分发与真正方言特有的子句（INSERT 冲突子句、mysql 多表 UPDATE/DELETE）。
//
// 扩展方式（开闭原则）：
//   - 词法差异（某方言认得哪些引用符、哪些词是它的关键字）→ 登记进 tokenizer.DialectConfig；
//   - 语法差异（某方言多一种子句）→ 在本骨架的对应位置新增一个消费函数，或在方言侧包一层
//     （先调骨架再消费自己的尾部）；两种都不需要改动既有方言的任何代码。
//   - 新增方言 → 只需 config + 分发，不拷贝骨架。

import (
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// parseSelectStatement 解析一条完整 SELECT 查询表达式：查询项、集合操作、语句级 ORDER BY
// 与全部尾部子句。
//
// 第二个返回值表示是否解析出了查询主体：括号内不是查询起始（如 `(CALL ...)`）或起始
// 非 SELECT/TABLE/VALUES/WITH 时为 false，调用方可据此改走自己的通用语句解析。
func (l *Lexer) parseSelectStatement() (*sqlstmt.SelectStmt, bool) {
	start := l.Pos
	parenthesized := l.Current().Value == "("
	sel, ok := l.parseQueryTerm()
	if !ok || sel == nil {
		return nil, false
	}
	sel.Parenthesized = parenthesized

	// 括号包裹的首个操作数可能自带 ORDER BY/LIMIT/SETTINGS：先暂存并在解析期间清空，
	// 以避免阻断集合操作分支的全局尾部上提与后续全局尾部解析。
	// 存在集合操作时它属于该操作数（回填到 Left* 字段，生成时放在括号内）；
	// 无集合操作时恢复回 OrderBy/Limit/Settings（单查询既有语义不变）。
	var innerOrder []sqlstmt.OrderByItem
	var innerOrderText, innerSettings string
	var innerLimit *sqlstmt.Limit
	if parenthesized {
		innerOrder, innerOrderText, innerLimit, innerSettings =
			sel.OrderBy, sel.OrderByText, sel.Limit, sel.Settings
		sel.OrderBy, sel.OrderByText, sel.Limit, sel.Settings = nil, "", nil, ""
	}

	// 集合操作（UNION/INTERSECT/EXCEPT/MINUS，具体接受哪些由该方言的关键字表决定）
	l.parseSetOperations(sel)

	l.parseSelectStatementTail(sel)

	if parenthesized {
		if len(sel.Unions) > 0 {
			sel.LeftOrderBy = innerOrder
			sel.LeftOrderByText = innerOrderText
			sel.LeftLimit = innerLimit
			sel.LeftSettings = innerSettings
		} else {
			if len(sel.OrderBy) == 0 && innerOrder != nil {
				sel.OrderBy = innerOrder
				sel.OrderByText = innerOrderText
			}
			if sel.Limit == nil {
				sel.Limit = innerLimit
			}
			if sel.Settings == "" {
				sel.Settings = innerSettings
			}
		}
	}

	// 内嵌写检测：数据修改型 CTE（包括嵌套在括号/集合操作/子查询里的）不是纯读
	if sel.WriteType == "" {
		sel.WriteType = l.scanEmbeddedSelectWrite(start)
	}
	sel.Base = sqlstmt.Base{Text: l.TextFromConsumed(start)}
	return sel, true
}

// parseQueryTerm 解析一个查询操作数：括号查询表达式、SELECT 子句体、TABLE 表查询、
// VALUES 行值查询。括号内 WITH 查询整体保留为占位 SelectStmt（写入由 token 扫描兜底）。
func (l *Lexer) parseQueryTerm() (*sqlstmt.SelectStmt, bool) {
	if l.Current().Value == "(" {
		save := l.Pos
		l.Consume() // (
		if l.Current().IsKeyword("WITH") {
			// 括号内 WITH：结构不建模（避免误判为普通 SELECT），但整体消费平衡括号并保留文本；
			// 是否含写入由 parseSelectStatement 的 token 级扫描兜底
			l.Pos = save
			l.SkipParentheses()
			return &sqlstmt.SelectStmt{}, true
		}
		if !l.isQueryTermStart() {
			l.Pos = save
			return nil, false
		}
		inner, ok := l.parseSelectStatement()
		if !ok || inner == nil || l.Current().Value != ")" {
			l.Pos = save
			return nil, false
		}
		l.Consume() // )
		return inner, true
	}
	if l.Current().IsKeyword("SELECT") {
		return l.parseSelectBody(), true
	}
	if l.Current().IsKeyword("TABLE") && l.isUsableNameAt(1) {
		start := l.Pos
		l.Consume() // TABLE
		ref := l.parseTableRef()
		return &sqlstmt.SelectStmt{
			From: []sqlstmt.TableRef{ref},
			Base: sqlstmt.Base{Text: l.TextFromConsumed(start)},
		}, true
	}
	if l.Current().IsKeyword("VALUES") {
		return l.parseValuesQuery(), true
	}
	return nil, false
}

// isQueryTermStart 当前 token 是否可作为查询操作数起始（含括号嵌套与 WITH）
func (l *Lexer) isQueryTermStart() bool {
	return l.isQueryStatementStartAt(l.Pos)
}

// isQueryStatementStartAt 从 pos 起（可跳过连续左括号）判断是否为查询语句起始。
// 用于共享语句分发：`(SELECT ...)` / `(TABLE t)` / `(VALUES ...)` 才是查询，
// `(CALL p())` 等不是查询，不能因首字符是 `(` 就误判为 SELECT。
func (l *Lexer) isQueryStatementStartAt(pos int) bool {
	i := pos
	for i < l.Length && l.Tokens[i].Value == "(" {
		i++
	}
	if i >= l.Length {
		return false
	}
	tok := l.Tokens[i]
	if tok.IsKeyword("SELECT", "VALUES", "WITH") {
		return true
	}
	if tok.IsKeyword("TABLE") && i+1 < l.Length {
		next := l.Tokens[i+1]
		return next.Type == tokenizer.TokenIdentifier || next.Type == tokenizer.TokenKeyword || next.Type == tokenizer.TokenString
	}
	return false
}

// isSelectQueryStartAt 是否为「非 WITH」查询起始（含括号嵌套）：SELECT / TABLE name / VALUES
func (l *Lexer) isSelectQueryStartAt(pos int) bool {
	i := pos
	for i < l.Length && l.Tokens[i].Value == "(" {
		i++
	}
	if i >= l.Length {
		return false
	}
	tok := l.Tokens[i]
	if tok.IsKeyword("SELECT", "VALUES") {
		return true
	}
	if tok.IsKeyword("TABLE") && i+1 < l.Length {
		next := l.Tokens[i+1]
		return next.Type == tokenizer.TokenIdentifier || next.Type == tokenizer.TokenKeyword || next.Type == tokenizer.TokenString
	}
	return false
}

// isWithQueryStartAt 是否为 WITH 起始（含括号嵌套）
func (l *Lexer) isWithQueryStartAt(pos int) bool {
	i := pos
	for i < l.Length && l.Tokens[i].Value == "(" {
		i++
	}
	return i < l.Length && l.Tokens[i].IsKeyword("WITH")
}

// parseValuesQuery 解析顶层/集合操作中的 VALUES 行值查询：VALUES (..), (..) [ROW(..)]。
// 行值不建模（只保留 Text 与语句类型），但必须消费完整，防止 VALUES 落入 OtherStmt 被当写语句。
func (l *Lexer) parseValuesQuery() *sqlstmt.SelectStmt {
	start := l.Pos
	l.Consume() // VALUES
	for !l.Current().IsEOF() {
		if l.IsWord("ROW") && l.Peek(1).Value == "(" {
			l.Consume()
		}
		if l.Current().Value != "(" {
			break
		}
		l.SkipParentheses()
		if l.Current().Value != "," {
			break
		}
		l.Consume()
	}
	return &sqlstmt.SelectStmt{
		Base: sqlstmt.Base{Text: l.TextFromConsumed(start)},
	}
}

// parseSelectBody 解析 SELECT 子句体（不含外层括号与集合操作）
func (l *Lexer) parseSelectBody() *sqlstmt.SelectStmt {
	start := l.Pos
	arrayJoinBefore := len(l.arrayJoinTexts)
	l.Consume() // SELECT（调用方已判定）

	sel := &sqlstmt.SelectStmt{}
	if l.Current().IsKeyword("DISTINCT") {
		l.Consume()
		sel.Distinct = true
		// PostgreSQL DISTINCT ON (expr, ...)：紧跟在 DISTINCT 之后的 ON ( 形态
		if l.IsWord("ON") && l.Peek(1).Value == "(" {
			l.Consume() // ON
			openStart := l.Pos
			l.SkipParentheses()
			raw := strings.TrimSpace(l.TextFromExclusive(openStart))
			if strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")") {
				raw = strings.TrimSpace(raw[1 : len(raw)-1])
			}
			sel.DistinctOn = raw
		}
	} else if l.Current().IsKeyword("ALL") {
		// SELECT ALL 是默认形态（Oracle/达梦/mysql），消费掉即可，不改变 Distinct
		l.Consume()
	}
	// TOP n 只可能出现在 SELECT [ALL|DISTINCT] 之后，此处解析不影响任何裸列名
	sel.Limit = l.parseTopLimit()

	sel.Items = l.parseSelectItems()

	// SELECT ... INTO <新表>（mssql/pg 建表写入），子句体位置的 INTO
	if intoText, ok := l.parseIntoClause(); ok {
		sel.Into = true
		sel.IntoText = intoText
	}

	if l.Current().IsKeyword("FROM") {
		l.Consume()
		sel.From = l.parseFromTables()
		sel.Joins = l.parseJoinClauses()
	}

	// ClickHouse PREWHERE 是 WHERE 的前置过滤（语义子集）：仅在该方言关键表中登记，
	// 不接住它，解析会停在 FROM 之后，后续子句内容被误当成表名污染表清单。
	if l.Current().IsKeyword("PREWHERE") {
		l.Consume()
		pre := l.ParseCondExpr(false)
		sel.Prewhere = pre
		sel.Where = pre
	}

	if l.Current().IsKeyword("WHERE") {
		l.Consume()
		where := l.ParseCondExpr(false)
		if where.Text != "" {
			if sel.Where != nil && sel.Where.Text != "" {
				// PREWHERE 与 WHERE 并存时用 AND 合并，保持谓词文本可回放
				where.Text = sel.Where.Text + " AND " + where.Text
			}
			sel.Where = where
		}
		// 层次子句在 WHERE 之后（Oracle 文档语序）
		sel.Hierarchic = mergeHierarchic(sel.Hierarchic, l.parseHierarchic())
	}

	// ClickHouse 的 ARRAY JOIN 也可出现在 WHERE 之后
	if l.isArrayJoin() {
		l.skipArrayJoinClause(l.Pos)
	}

	if l.Current().IsKeyword("GROUP") {
		l.Consume()
		l.ExpectValue("BY")
		// 分组表达式不建模，回填原始文本标记其存在，供调用方判定语句形态
		if text := l.CaptureSkip(l.SkipGroupByExpr); text != "" {
			sel.GroupBy = append(sel.GroupBy, text)
		}
	}

	if l.Current().IsKeyword("HAVING") {
		l.Consume()
		if having := l.ParseCondExpr(false); having.Text != "" {
			sel.Having = having
		}
	}

	// 层次子句也可能出现在 HAVING 之后（两种语序都存在，出现一次即消费）
	sel.Hierarchic = mergeHierarchic(sel.Hierarchic, l.parseHierarchic())

	// 子句体尾部：WINDOW/ORDER BY/行限制/SETTINGS 及未知尾部子句吸收
	l.parseSelectBodyTail(sel)

	if len(l.arrayJoinTexts) > arrayJoinBefore {
		sel.ArrayJoin = true
		sel.ArrayJoinText = strings.Join(l.arrayJoinTexts[arrayJoinBefore:], " ")
		// 回退切片：嵌套子查询的 ARRAY JOIN 原文已归它自己的 SelectStmt，不污染外层
		l.arrayJoinTexts = l.arrayJoinTexts[:arrayJoinBefore]
	}
	sel.Base = sqlstmt.Base{Text: l.TextFromConsumed(start)}
	return sel
}

// parseSelectBodyTail 消费 SELECT 子句体尾部可出现的子句：
// 窗口定义（WINDOW w AS (...)）、ORDER BY、行限制、ClickHouse SETTINGS，并吸收未建模
// 的尾部修饰（如 FORMAT/QUALIFY），保证不在已知子句前的未知 token 处静默截断。
// 遇集合操作词、右括号、分号、ON（INSERT..SELECT ON CONFLICT 的冲突子句）、
// FOR/INTO/RETURNING（由语句级尾部处理）时停止。
func (l *Lexer) parseSelectBodyTail(sel *sqlstmt.SelectStmt) {
	for !l.Current().IsEOF() {
		tok := l.Current()
		if tok.Value == ";" || tok.Value == ")" || l.isSetOpCurrent() {
			return
		}
		if tok.IsKeyword("ON", "FOR", "INTO", "RETURNING") {
			return
		}
		// LOCK IN SHARE MODE 由语句级尾部统一消费（与 FOR UPDATE 保持在同一位置处理）
		if l.isLockInShareModeHead() {
			return
		}
		if l.isWindowClauseHead() {
			appendClauseText(&sel.WindowText, l.skipWindowClause())
			continue
		}
		if tok.IsKeyword("ORDER") {
			if len(sel.OrderBy) > 0 {
				return
			}
			orderStart := l.Pos
			sel.OrderBy = l.parseOrderByClause()
			sel.OrderByText = l.TextFromExclusive(orderStart)
			continue
		}
		if tok.IsKeyword("LIMIT", "OFFSET", "FETCH") {
			if limit := l.parseRowLimitTail(); limit != nil {
				sel.Limit = limit
				continue
			}
			return
		}
		if tok.IsKeyword("SETTINGS") {
			if txt := l.skipSettingsClause(); txt != "" {
				sel.Settings = txt
			}
			continue
		}
		if l.trySkipBracketGroup() {
			continue
		}
		// Oracle MODEL 子句（仅声明该能力的方言且满足子句头词形时捕获原文）
		if l.parseModelClause(sel) {
			continue
		}
		// 未知尾部修饰（如 ClickHouse FORMAT JSON / Oracle 分区扩展等）：继续消费不截断
		l.Consume()
	}
}

// isSetOpCurrent 当前 token 是否为集合操作词
func (l *Lexer) isSetOpCurrent() bool {
	return l.Current().IsKeyword(setOpKeywords...)
}

// parseSelectStatementTail 解析集合操作之后的语句级尾部：
// 全局 ORDER BY、行限制、INTO、锁子句、RETURNING、WINDOW/SETTINGS 与未建模尾部修饰。
func (l *Lexer) parseSelectStatementTail(sel *sqlstmt.SelectStmt) {
	for !l.Current().IsEOF() {
		tok := l.Current()
		if tok.Value == ";" || tok.Value == ")" || l.isSetOpCurrent() {
			return
		}
		if tok.IsKeyword("ON") {
			// INSERT ... SELECT ... ON CONFLICT / ON DUPLICATE KEY UPDATE：留给外层 INSERT 处理
			return
		}
		if l.isWindowClauseHead() {
			appendClauseText(&sel.WindowText, l.skipWindowClause())
			continue
		}
		if tok.IsKeyword("ORDER") {
			if len(sel.OrderBy) > 0 {
				return
			}
			orderStart := l.Pos
			sel.OrderBy = l.parseOrderByClause()
			sel.OrderByText = l.TextFromExclusive(orderStart)
			continue
		}
		if tok.IsKeyword("LIMIT", "OFFSET", "FETCH") {
			if limit := l.parseRowLimitTail(); limit != nil {
				sel.Limit = limit
				continue
			}
			return
		}
		if tok.IsKeyword("INTO") {
			if intoText, ok := l.parseIntoClause(); ok {
				sel.Into = true
				sel.IntoText = intoText
				continue
			}
		}
		if tok.IsKeyword("RETURNING") {
			l.ParseReturning()
			return
		}
		if tok.IsKeyword("SETTINGS") {
			if txt := l.skipSettingsClause(); txt != "" {
				sel.Settings = txt
			}
			continue
		}
		if tok.IsKeyword("FOR") && l.looksLikeLockingHead() {
			appendClauseText(&sel.LockText, l.parseLocking())
			continue
		}
		if l.isLockInShareModeHead() {
			appendClauseText(&sel.LockText, l.skipLockInShareMode())
			continue
		}
		if l.trySkipBracketGroup() {
			continue
		}
		// 未建模尾部（如 FOR JSON PATH / FOR XML、ClickHouse LIMIT ... BY ... 的尾词）：
		// 仅在当前 token 不是新的已知子句头时吸收，防止死循环与静默截断
		if l.isSelectTailBoundary(tok) {
			return
		}
		if l.parseModelClause(sel) {
			continue
		}
		l.Consume()
	}
}

// parseModelClause 捕获 Oracle MODEL 子句原文（从 MODEL 到下一个已知子句头/语句边界），
// 仅在方言声明 ModelClause 能力且满足子句头词形时生效；返回是否命中。
// 原文保存到 sel.ModelText 供生成器回放（解析期间作为整段消费，避免被未知尾部吸收拆散）
func (l *Lexer) parseModelClause(sel *sqlstmt.SelectStmt) bool {
	if !l.config.Supports(tokenizer.FeatureModelClause) || !l.isModelClauseHead() {
		return false
	}
	start := l.Pos
	for !l.Current().IsEOF() && l.Current().Value != ";" && l.Current().Value != ")" && !l.isSetOpCurrent() {
		if l.Current().IsKeyword("ORDER", "LIMIT", "OFFSET", "FETCH", "SETTINGS") {
			break
		}
		if l.trySkipBracketGroup() {
			continue
		}
		l.Consume()
	}
	sel.Model = true
	if txt := strings.TrimSpace(l.TextFromConsumed(start)); txt != "" {
		if sel.ModelText != "" {
			sel.ModelText += " "
		}
		sel.ModelText += txt
	}
	return true
}

// isSelectTailBoundary 判断当前 token 是否属于应由上层或其他分支处理的尾部边界
func (l *Lexer) isSelectTailBoundary(tok tokenizer.Token) bool {
	if tok.IsEOF() || tok.Value == ";" || tok.Value == ")" {
		return true
	}
	if tok.IsKeyword("FROM", "WHERE", "GROUP", "HAVING", "ON", "USING") {
		return true
	}
	for _, kw := range setOpKeywords {
		if tok.IsKeyword(kw) {
			return true
		}
	}
	return false
}

// parseSelectItems 解析投影列表。
// 项类型与表限定符统一由 ClassifySelectItem 判定，保证跨方言 Kind 语义一致；
// 星号项不回填 ColumnName（Kind 已表达「全部列」，`*` 当列名传给下游只会成为噪声）。
// 项文本保留原文（含引用符）：Text 的契约就是原始文本，去引用后的名字在 ColumnName/Alias。
func (l *Lexer) parseSelectItems() []sqlstmt.SelectItem {
	var items []sqlstmt.SelectItem
	for !l.Current().IsEOF() && !l.IsSelectClauseEnd() {
		if l.Current().Value == "," {
			l.Consume()
			continue
		}
		itemStart := l.Pos
		l.SkipSelectItem()
		if l.Pos == itemStart {
			// 无进展：当前 token 是子句边界关键字（畸形 SQL），退出防死循环
			break
		}
		text := TrimTrailingComma(l.TextFromExclusive(itemStart))
		// 别名提取与项分类都用原文：整体 Unquote 会把 `u`.`phone` 破坏为 u`.`phone，污染限定符分段
		col, rawAlias := l.ExtractColumnAndAlias(text)
		// 分类必须用原文别名：ClassifySelectItem 靠「文本是否以该别名结尾」剥离别名
		kind, tableAlias := l.ClassifySelectItem(text, rawAlias)
		if kind == sqlstmt.SelectItemStar {
			col = ""
		}
		// 结构化投影表达式（剔除别名后的主体）：星号项留 nil；解析失败/未完整消费时 Root=nil（降级语义）
		var itemExpr *sqlstmt.Expr
		if kind != sqlstmt.SelectItemStar {
			body := extractColumnBody(text, rawAlias)
			if body != "" {
				itemExpr = &sqlstmt.Expr{Text: body, Root: l.parseSelectItemExprRoot(body)}
			}
		}
		// 存储去引用符后的名字，与 ColumnName 对称：结果集列名是服务端返回的裸名，
		// 别名带引号（`cnt` / "CNT"）会让按别名匹配的下游（脱敏血缘兜底映射）对不上
		alias := l.Unquote(rawAlias)
		items = append(items, sqlstmt.SelectItem{
			Kind:       kind,
			Text:       text,
			TableAlias: tableAlias,
			ColumnName: col,
			Alias:      alias,
			Expr:       itemExpr,
		})
	}
	return items
}

// parseSelectItemExprRoot 将投影项主体（已剔除别名）解析为表达式 AST。
// 使用独立子词法器（沿用本方言配置）并强制完整消费：解析失败或任残 token 未消费时返回 nil，
// 调用方保持 Expr.Text 降级语义；不改变既有 Text/ColumnName/Alias 字段的任何行为
func (l *Lexer) parseSelectItemExprRoot(body string) sqlstmt.ExprNode {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil
	}
	sub := NewLexer(body, l.config)
	if sub.Current().IsEOF() {
		return nil
	}
	root, ok := sub.parseExprPrec(0, false)
	if !ok || root == nil || !sub.Current().IsEOF() {
		return nil
	}
	return root
}

// parseOrderByClause 消费 ORDER 子句头部（含 Oracle 层次查询的 ORDER SIBLINGS BY）并解析排序项
func (l *Lexer) parseOrderByClause() []sqlstmt.OrderByItem {
	l.Consume() // ORDER
	if l.IsWord("SIBLINGS") {
		l.Consume()
	}
	l.ExpectValue("BY")
	return l.parseOrderBy()
}

// parseOrderBy 解析排序项列表（ASC/DESC 归一为 Desc 标志，其余保留原文）
func (l *Lexer) parseOrderBy() []sqlstmt.OrderByItem {
	var items []sqlstmt.OrderByItem
	for !l.Current().IsEOF() && !l.IsExprEnd() && !l.isSetOpCurrent() {
		if l.Current().Value == "," {
			l.Consume()
			continue
		}
		start := l.Pos
		l.SkipExpr()
		text := TrimTrailingComma(l.TextFromExclusive(start))
		if text == "" {
			break // 无进展防御
		}

		desc := false
		nulls := ""
		upper := strings.ToUpper(text)
		// 剥离 NULLS FIRST/LAST 修饰后再识别 DESC/ASC，同时结构化保留空值排序供生成回放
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
			desc = true
			text = strings.TrimSpace(text[:len(text)-5])
		} else if strings.HasSuffix(upper, " ASC") {
			text = strings.TrimSpace(text[:len(text)-4])
		}
		items = append(items, sqlstmt.OrderByItem{Text: text, Desc: desc, Nulls: nulls})
	}
	return items
}

// parseSetOperations 解析集合操作链，并把最后一个分支的全局 ORDER BY / 行限制上提到整条语句
// （UNION 之后的排序与分页作用于合并结果，属于整条语句而非某个分支）。
// 支持的操作数：SELECT 子句体、括号查询表达式、TABLE t、VALUES (...)。
func (l *Lexer) parseSetOperations(sel *sqlstmt.SelectStmt) {
	for l.isSetOpCurrent() {
		op := strings.ToUpper(l.Current().Value)
		opStart := l.Pos
		l.Consume()

		all := false
		if l.Current().IsKeyword("ALL") {
			l.Consume()
			all = true
		} else if l.Current().IsKeyword("DISTINCT") {
			l.Consume()
		}

		var next *sqlstmt.SelectStmt
		grouped := false
		termStart := l.Pos
		switch {
		case l.Current().Value == "(":
			if parsed, ok := l.parseQueryTerm(); ok && parsed != nil {
				next = parsed
				grouped = true
				// 括号形态的操作数：文本按括号 span 回填（含左右括号）
				next.Base = sqlstmt.Base{Text: l.TextFromConsumed(termStart)}
			}
		case l.Current().IsKeyword("SELECT"):
			next = l.parseSelectBody()
		case l.Current().IsKeyword("TABLE") && l.isUsableNameAt(1), l.Current().IsKeyword("VALUES"):
			if parsed, ok := l.parseQueryTerm(); ok {
				next = parsed
			}
		default:
			// 操作数非查询（畸形 SQL）：已消费集合操作词，继续看后续 token 避免死循环
			continue
		}
		if next == nil {
			continue
		}

		if !grouped {
			// 非括号分支的 ORDER/LIMIT 属于整条集合查询（SQL 语义），上提到外层
			if len(next.OrderBy) > 0 && len(sel.OrderBy) == 0 {
				sel.OrderBy = next.OrderBy
				sel.OrderByText = next.OrderByText
				next.OrderBy = nil
				next.OrderByText = ""
			}
			if next.Limit != nil {
				sel.Limit = next.Limit
				next.Limit = nil
			}
		}
		if next.Into && !grouped {
			sel.Into = true
			next.Into = false
		}
		if next.WriteType != "" && sel.WriteType == "" {
			sel.WriteType = next.WriteType
		}
		sel.Unions = append(sel.Unions, sqlstmt.UnionClause{
			Op:      op,
			Select:  next,
			All:     all,
			Text:    l.TextFromConsumed(opStart),
			Grouped: grouped,
		})
	}
}

// isHierarchicHead 是否处于层次查询子句头部（START WITH / CONNECT BY）。
//
// 单一判定点，三处共用：骨架消费层次子句、名称位拒绝吞掉子句头部词、条件扫描在此收口。
// 只在声明了层次查询能力的方言（Oracle 系）生效：START 不是保留字，
// 若无条件地按词值配对，T-SQL 的 `FROM start WITH (NOLOCK)`（start 作表名）会被当成层次子句头而截断 FROM
func (l *Lexer) isHierarchicHead() bool {
	return l.isHierarchicHeadAt(0)
}

// isHierarchicHeadAt 判断相对当前位置偏移 offset 起是否为层次子句头部词对
func (l *Lexer) isHierarchicHeadAt(offset int) bool {
	if !l.config.Supports(tokenizer.FeatureHierarchicQuery) {
		return false
	}
	return l.isWordPairAt(offset, "START", "WITH") || l.isWordPairAt(offset, "CONNECT", "BY")
}

// parseHierarchic 解析层次查询子句（Oracle/达梦的 START WITH 与 CONNECT BY，两种先后顺序皆可，
// 且 Oracle 允许同一语句多次交替出现），并返回结构化描述（无条件时返回 nil）。
// 条件表达式本身不建模——消费方只需知道「有层次条件」这一形态并保留原文；
// 未消费会导致其后的 WHERE/ORDER 整段被丢弃。
func (l *Lexer) parseHierarchic() *sqlstmt.HierarchicClause {
	if !l.config.Supports(tokenizer.FeatureHierarchicQuery) {
		return nil
	}
	start := l.Pos
	var h *sqlstmt.HierarchicClause
	for {
		switch {
		case l.isWordPair("START", "WITH"):
			l.Consume()
			l.Consume()
			condStart := l.Pos
			l.skipHierarchicCond()
			if h == nil {
				h = &sqlstmt.HierarchicClause{}
			}
			cond := strings.TrimSpace(l.TextFromConsumed(condStart))
			if h.StartWith != "" && cond != "" {
				h.StartWith += " " + cond
			} else if cond != "" {
				h.StartWith = cond
			}
		case l.isWordPair("CONNECT", "BY"):
			l.Consume()
			l.Consume()
			// CONNECT BY NOCYCLE 形态
			nocycle := false
			if l.IsWord("NOCYCLE") {
				l.Consume()
				nocycle = true
			}
			condStart := l.Pos
			l.skipHierarchicCond()
			if h == nil {
				h = &sqlstmt.HierarchicClause{}
			}
			h.NoCycle = h.NoCycle || nocycle
			cond := strings.TrimSpace(l.TextFromConsumed(condStart))
			if h.ConnectBy != "" && cond != "" {
				h.ConnectBy += " " + cond
			} else if cond != "" {
				h.ConnectBy = cond
			}
		default:
			if h == nil {
				return nil
			}
			h.Text = strings.TrimSpace(l.TextFromConsumed(start))
			return h
		}
	}
}

// mergeHierarchic 合并多次调用 parseHierarchic 得到的结果（交集处取非空/累加文本）
func mergeHierarchic(dst, src *sqlstmt.HierarchicClause) *sqlstmt.HierarchicClause {
	if src == nil {
		return dst
	}
	if dst == nil {
		return src
	}
	dst.NoCycle = dst.NoCycle || src.NoCycle
	for _, pair := range []struct {
		dst *string
		src string
	}{
		{&dst.StartWith, src.StartWith},
		{&dst.ConnectBy, src.ConnectBy},
		{&dst.Text, src.Text},
	} {
		if pair.src != "" {
			if *pair.dst != "" {
				*pair.dst += " " + pair.src
			} else {
				*pair.dst = pair.src
			}
		}
	}
	return dst
}

// skipHierarchicCond 跳过层次查询条件：在下一个 START WITH / CONNECT BY 头部
// 或常规子句边界处结束（IsExprEnd 不含这两个词，故单独判定）
func (l *Lexer) skipHierarchicCond() {
	for !l.Current().IsEOF() {
		if l.trySkipBracketGroup() {
			continue
		}
		if l.IsExprEnd() || l.isHierarchicHead() {
			return
		}
		l.Consume()
	}
}

// skipSettingsClause 消费 ClickHouse 查询级 `SETTINGS k = v, ...` 尾部子句并返回原文，
// 遇集合操作词/语句分隔符/外层右括号/后续行限制子句则停止，避免吞掉 UNION 分支或 LIMIT。
func (l *Lexer) skipSettingsClause() string {
	start := l.Pos
	l.Consume() // SETTINGS
	for !l.Current().IsEOF() && !l.isSetOpCurrent() &&
		l.Current().Value != ";" && l.Current().Value != ")" &&
		!l.Current().IsKeyword("LIMIT", "OFFSET", "FETCH", "ORDER") {
		if l.trySkipBracketGroup() {
			continue
		}
		l.Consume()
	}
	return strings.TrimSpace(l.TextFromConsumed(start))
}

// skipWindowClause 消费 WINDOW w AS (...), w2 AS (...) 窗口定义子句并返回原文
func (l *Lexer) skipWindowClause() string {
	start := l.Pos
	l.Consume() // WINDOW
	for !l.Current().IsEOF() {
		if l.trySkipBracketGroup() {
			continue
		}
		if l.Current().Value == "," {
			l.Consume()
			continue
		}
		if l.IsExprEnd() || l.isSetOpCurrent() || l.Current().Value == ";" || l.Current().Value == ")" ||
			l.Current().IsKeyword("ORDER", "LIMIT", "OFFSET", "FETCH", "WINDOW", "SETTINGS", "FOR", "INTO", "RETURNING", "ON") {
			break
		}
		l.Consume()
	}
	return strings.TrimSpace(l.TextFromConsumed(start))
}

// parseIntoClause 消费 SELECT ... INTO 目标（SQL Server 的 SELECT INTO 建表、
// PostgreSQL 的 SELECT INTO、mysql 的 INTO OUTFILE/DUMPFILE/INTO @var）。
//
// 目标不建模（它是写出目的地，不参与行列集合判定），但必须消费：
// 子句体位置不消费会让紧随的 FROM/WHERE 整段丢失，尾部位置不消费则整个导出子句失联。
// 返回是否消费了 INTO，供调用方置 SelectStmt.Into，使 SELECT INTO 被判为写而非读。
func (l *Lexer) parseIntoClause() (string, bool) {
	if !l.Current().IsKeyword("INTO") {
		return "", false
	}
	start := l.Pos
	l.Consume()
	// 目标可含逗号列表（INTO @a, @b）、OUTFILE 选项（FIELDS TERMINATED BY ',' 的逗号在
	// 字符串 token 内）等，故不能用遇逗号即停的 SkipExpr；按子句边界完整消费
	for !l.Current().IsEOF() {
		if l.trySkipBracketGroup() {
			continue
		}
		if l.Current().Value == ";" || l.Current().Value == ")" || l.IsExprEnd() {
			break
		}
		l.Consume()
	}
	return strings.TrimSpace(l.TextFromConsumed(start)), true
}

// looksLikeLockingHead 当前位置是否构成 FOR UPDATE / FOR SHARE 锁子句头
func (l *Lexer) looksLikeLockingHead() bool {
	if !l.Current().IsKeyword("FOR") {
		return false
	}
	if l.PeekIsWord(1, "UPDATE", "SHARE") {
		return true
	}
	if l.isWordPairAt(1, "NO", "KEY") && l.peekIsWordAt(3, "UPDATE") {
		return true
	}
	if l.isWordPairAt(1, "KEY", "SHARE") {
		return true
	}
	return false
}

// parseLocking 解析行锁子句：FOR UPDATE / FOR NO KEY UPDATE / FOR SHARE / FOR KEY SHARE
// 及其修饰（OF 引用列表、NOWAIT、WAIT n、SKIP LOCKED），返回子句原文供生成器回放。
//
// 锁修饰词在 Oracle 系不是保留字，故只在「FOR UPDATE/SHARE 之后」这一无歧义位置按单词值匹配。
// 锁模式不建模（消费方不区分），但必须整段消费：残留的 NOWAIT/SKIP LOCKED 会让其后的
// RETURNING 等子句被当成未解析文本，也会让语句原文截断使下游按文本再解析时失败。
func (l *Lexer) parseLocking() string {
	if !l.looksLikeLockingHead() {
		return ""
	}
	start := l.Pos
	l.Consume() // FOR
	switch {
	case l.PeekIsWord(0, "UPDATE", "SHARE"):
		l.Consume()
	case l.isWordPair("NO", "KEY"):
		l.Consume()
		l.Consume()
		if l.PeekIsWord(0, "UPDATE") {
			l.Consume()
		}
	case l.isWordPair("KEY", "SHARE"):
		l.Consume()
		l.Consume()
	}

	if l.IsWord("OF") {
		l.Consume()
		// OF 后是被锁定表/列引用列表（逗号分隔），消费到锁修饰词或子句边界
		for !l.Current().IsEOF() {
			tok := l.Current()
			if tok.Value == ";" || tok.Value == ")" || l.IsExprEnd() {
				break
			}
			if l.IsWord("NOWAIT", "WAIT", "SKIP") {
				break
			}
			if tok.Type == tokenizer.TokenIdentifier || tok.Type == tokenizer.TokenKeyword ||
				tok.Value == "." || tok.Value == "," || tok.Value == "*" {
				l.Consume()
				continue
			}
			break
		}
	}
	for {
		switch {
		case l.IsWord("NOWAIT"):
			l.Consume()
		case l.IsWord("WAIT"):
			l.Consume()
			if isNumberToken(l.Current()) {
				l.Consume()
			}
		case l.IsWord("SKIP") && l.peekIsWordAt(1, "LOCKED"):
			l.Consume()
			l.Consume()
		default:
			return strings.TrimSpace(l.TextFromConsumed(start))
		}
	}
}

// skipLockInShareMode 消费 MySQL 旧式锁子句 LOCK IN SHARE MODE 并返回原文
func (l *Lexer) skipLockInShareMode() string {
	start := l.Pos
	l.Consume() // LOCK
	l.Consume() // IN
	if l.PeekIsWord(0, "SHARE") {
		l.Consume()
	}
	if l.PeekIsWord(0, "MODE") {
		l.Consume()
	}
	return strings.TrimSpace(l.TextFromConsumed(start))
}

// appendClauseText 追加子句原文（非空时用单个空格分隔多次命中的同类子句）
func appendClauseText(dst *string, txt string) {
	txt = strings.TrimSpace(txt)
	if txt == "" {
		return
	}
	if *dst != "" {
		*dst += " "
	}
	*dst += txt
}

// ParseReturning 解析 RETURNING 子句（pg / oracle / SQLite 的 DML 返回值形态）。
// 返回列不建模：它是执行侧的输出契约，与采集/准入决策无关，但必须消费到语句末尾。
// 返回是否消费了 RETURNING 子句，供 DML 结构回填 HasReturning 标志
func (l *Lexer) ParseReturning() bool {
	if !l.Current().IsKeyword("RETURNING") {
		return false
	}
	l.Consume()
	l.SkipToStatementEnd()
	return true
}

// SkipToStatementEnd 消费到本条语句结束（分号前或 EOF），分号本身留给调用方/下一条语句
func (l *Lexer) SkipToStatementEnd() {
	for !l.Current().IsEOF() && l.Current().Value != ";" {
		l.Consume()
	}
}

// scanEmbeddedSelectWrite 扫描已经消费的 SELECT 语句 token 区间，检测其中内嵌的写入形态
// （实现统一在 scanEmbeddedWriteRange）。
func (l *Lexer) scanEmbeddedSelectWrite(start int) sqlstmt.StmtType {
	return l.scanEmbeddedWriteRange(start, l.Pos)
}

// scanEmbeddedWriteRange 扫描 [start,end) token 区间，检测内嵌写入形态：
//   - 数据修改型 CTE：WITH x AS (DELETE/UPDATE/INSERT/MERGE ...) SELECT ...（任意嵌套层级）；
//   - SELECT ... INTO（嵌套在括号/CTE 里的写出）；
//   - 遇 FOR UPDATE / FOR NO KEY UPDATE 等行锁子句中的 UPDATE 不算写。
//
// 普通 SELECT 中 INSERT/DELETE/UPDATE/FOR UPDATE 之外的写动词只有 CTE 内嵌一种合法来源，
// 因此按 token 级 fail-closed 扫描不会误伤字符串/注释/引用标识符（tokenizer 已区分）。
func (l *Lexer) scanEmbeddedWriteRange(start, end int) sqlstmt.StmtType {
	if end > l.Length {
		end = l.Length
	}
	if start < 0 {
		start = 0
	}
	var prev1, prev2, prev3 string
	for i := start; i < end && i < l.Length; i++ {
		tok := l.Tokens[i]
		if tok.IsEOF() {
			break
		}
		if tok.Type != tokenizer.TokenKeyword && tok.Type != tokenizer.TokenIdentifier {
			prev3, prev2, prev1 = prev2, prev1, ""
			continue
		}
		upper := strings.ToUpper(tok.Value)
		if tok.IsKeyword("INSERT") {
			return sqlstmt.StmtTypeInsert
		}
		if tok.IsKeyword("DELETE") {
			return sqlstmt.StmtTypeDelete
		}
		if tok.IsKeyword("INTO") {
			// SELECT ... INTO 在 SELECT 上下文中一定是写出（建表/导出/变量/CTE 内嵌）
			return sqlstmt.StmtTypeInsert
		}
		if tok.IsKeyword("UPDATE") {
			// FOR UPDATE / FOR NO KEY UPDATE 是行锁而非写
			isLock := prev1 == "FOR" || (prev1 == "KEY" && prev2 == "NO" && prev3 == "FOR")
			if !isLock {
				return sqlstmt.StmtTypeUpdate
			}
		}
		if strings.EqualFold(tok.Value, "MERGE") && i+1 < end && l.Tokens[i+1].IsKeyword("INTO") {
			return sqlstmt.StmtTypeMerge
		}
		prev3, prev2, prev1 = prev2, prev1, upper
	}
	return ""
}
