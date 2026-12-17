package sqlutil

// 语句里表/列引用的 AST 级抽取（单一真源）。
//
// 两个消费者语义不同，但必须基于同一份抽取，否则同一句 SQL 在两处的「引用了什么」会漂移：
//   - 列级访问控制（sqlexec）：拒绝判定，宁可误拦不可放过；
//   - SQL 草稿校验（sqldraft）：标识符存在性核对，只产出提示，不参与安全判定。
//
// 边界：本文件是**近似清单**。子查询/CTE/INSERT…SELECT 的来源表无法在此完整枚举
// （WithStmt 不保留内层结构），故 StatementTables 对这类语句可能少报。安全判定一律走
// sqlexec 的语句级 ACL（它有 aclTableScope 的可信度判据），不得以本文件做放行依据。

import (
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// ColumnRef 语句里显式写出的一处列引用。
//
// Table 是该列引用归属的表名：能从 SELECT 列表的表别名、FROM/JOIN 别名映射或
// 限定形式（alias.col / schema.table.col）解析出真实表名时填入；无法确定归属时为空，
// 调用方必须按整条语句的全部表清单保守判定（fail-closed）。
type ColumnRef struct {
	Table  string
	Column string
}

// StatementColumnRefs 语句里显式出现的列引用（用于列级拒绝判定）。
//
// 引用尽量带上所属表：多表 JOIN 下同名列只在所属表上判定，避免别的表上配置了同名
// 列保护时把本表可读列一并拦掉。无法确定归属（未限定的裸列名、派生表别名、解析失败
// 降级为文本等）时 Table 为空，由调用方按整条语句的表清单保守判定——只可能多拦，不会漏放。
// cfg 为目标方言的词法能力表（调用方通常经 dbi.DialectConfigOf / DbConn.LexConfig 取得），
// 文本兑底扫描的字符串、引用标识符、注释边界按方言精确定位（与解析/切割共用同一份能力表）。
func StatementColumnRefs(stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) []ColumnRef {
	switch typed := stmt.(type) {
	case *sqlstmt.SelectStmt:
		return selectStatementColumnRefs(typed, nil, cfg)
	case *sqlstmt.InsertStmt:
		scope := newTableScope([]sqlstmt.TableRef{typed.Table}, nil)
		// INSERT…SELECT/VALUES 子查询的来源列不在目标表上：原文扫描时清掉单表归属，
		// 否则 SELECT 里的来源列会被错归到写入目标表（既可能漏判来源表列保护，
		// 也可能被目标表同名列表规则误拦），归属未知交给调用方按语句表清单保守判定。
		scope.soleTable = ""
		// VALUES 里出现的列引用（如 `INSERT INTO t (a) SELECT phone FROM u` 由原文扫描覆盖）
		refs := make([]ColumnRef, 0, len(typed.Columns)+8)
		for _, column := range typed.Columns {
			refs = append(refs, ColumnRef{Table: typed.Table.Name, Column: column})
		}
		// 冲突子句/RETURNING/来源表达式没有完整结构化时按原文保守扫描，宁可多拦不可漏列。
		return append(refs, scanColumnRefs(typed.GetText(), scope, cfg)...)
	case *sqlstmt.UpdateStmt:
		scope := newTableScope(typed.Tables, nil)
		// 单表更新时 SET 列必然属于目标表；多表更新里未限定的 SET 列归属不明，留给保守判定。
		targetTable := ""
		if len(typed.Tables) == 1 {
			targetTable = typed.Tables[0].Name
		}
		refs := make([]ColumnRef, 0, len(typed.Set)*2+8)
		for _, assignment := range typed.Set {
			table, column := splitQualifiedColumn(assignment.Column, scope)
			if column != "" {
				if table == "" && !strings.Contains(assignment.Column, ".") {
					table = targetTable
				}
				refs = append(refs, ColumnRef{Table: table, Column: column})
			}
			refs = append(refs, scanColumnRefs(exprText(assignment.Value), scope, cfg)...)
		}
		refs = append(refs, condColumnRefs(typed.Where, scope, cfg)...)
		// FROM/JOIN ON/RETURNING 等未完整建模位置按原文保守扫描（限定列沿用作用域归属）。
		return append(refs, scanColumnRefs(typed.GetText(), scope, cfg)...)
	case *sqlstmt.DeleteStmt:
		scope := newTableScope(typed.Tables, nil)
		// 删除条件、USING/JOIN ON、RETURNING 都可能引用无权列。
		refs := condColumnRefs(typed.Where, scope, cfg)
		return append(refs, scanColumnRefs(typed.GetText(), scope, cfg)...)
	}
	return nil
}

// tableScope 单个 SELECT/DML 块的表别名解析作用域。
//
// byQualifier 的 key 是归一化后的限定符（表别名或表名）。value 为真实表名；
// 空串是「该限定符存在但无法解析到真实表」（派生表/别名冲突），命中后必须保守判定，
// 不能再穿透到外层作用域去猜一张表。
type tableScope struct {
	byQualifier map[string]string
	parent      *tableScope
	// soleTable 顶层块只有一张物理表时记录该表名：未限定的列在该块内必然属于它。
	// 子查询不使用该归属（相关子查询的裸列可能指向外层表），仍按归属未知保守判定。
	soleTable string
}

func newTableScope(refs []sqlstmt.TableRef, parent *tableScope) *tableScope {
	scope := &tableScope{byQualifier: make(map[string]string, len(refs)*2), parent: parent}
	physicalTables := 0
	for _, ref := range refs {
		name := strings.TrimSpace(ref.Name)
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "(") {
			// 派生表/括号项：别名指向未知表，登记为空串使限定列回落到保守判定
			scope.bind(ref.Alias, "")
			continue
		}
		physicalTables++
		scope.soleTable = name
		scope.bind(name, name)
		scope.bind(ref.Alias, name)
	}
	if physicalTables != 1 {
		scope.soleTable = ""
	}
	return scope
}

// resolveColumnTable 解析一处列引用的归属表：限定列按限定符解析，
// 顶层单表块的裸列归属该表，其余保持空串（交由调用方保守判定）。
func resolveColumnTable(scope *tableScope, qualifier string) string {
	if scope == nil {
		return ""
	}
	if qualifier != "" {
		return scope.resolve(qualifier)
	}
	if scope.parent == nil {
		return scope.soleTable
	}
	return ""
}

func (s *tableScope) bind(qualifier, table string) {
	key := normalizeQualifier(qualifier)
	if key == "" {
		return
	}
	if existing, ok := s.byQualifier[key]; ok {
		if existing != table {
			s.byQualifier[key] = "" // 别名/表名冲突：无法确定归属
		}
		return
	}
	s.byQualifier[key] = table
}

// resolve 限定符 -> 真实表名；空串表示无法确定归属（调用方按全表保守判定）。
func (s *tableScope) resolve(qualifier string) string {
	key := normalizeQualifier(qualifier)
	if key == "" {
		return ""
	}
	for cur := s; cur != nil; cur = cur.parent {
		if table, ok := cur.byQualifier[key]; ok {
			return table
		}
	}
	return ""
}

// selectStatementColumnRefs 收集一条 SELECT（含 UNION 各分支）的列引用。
func selectStatementColumnRefs(stmt *sqlstmt.SelectStmt, parent *tableScope, cfg tokenizer.DialectConfig) []ColumnRef {
	if stmt == nil {
		return nil
	}
	tableRefs := make([]sqlstmt.TableRef, 0, len(stmt.From)+len(stmt.Joins))
	tableRefs = append(tableRefs, stmt.From...)
	for _, join := range stmt.Joins {
		tableRefs = append(tableRefs, join.Table)
	}
	scope := newTableScope(tableRefs, parent)

	refs := make([]ColumnRef, 0, len(stmt.Items)+8)
	for _, item := range stmt.Items {
		if item.IsStar() {
			// 星号代表「全部列」：整表导出场景由 AssertWholeTableAllowed 拒，
			// 交互查询场景由结果集裁剪兜住，这里不产生具体列引用
			continue
		}
		if item.Kind == sqlstmt.SelectItemColumn && item.ColumnName != "" {
			refs = append(refs, ColumnRef{
				Table:  resolveColumnTable(scope, item.TableAlias),
				Column: item.ColumnName,
			})
			continue
		}
		// 表达式/函数列项无法从结构化字段拆出每一处引用：按文本做作用域感知扫描，
		// 限定列（如 MAX(u.phone)）仍能归属到真实表，裸列名留空走保守判定。
		refs = append(refs, scanColumnRefs(item.Text, scope, cfg)...)
	}
	// JOIN ON 与 WHERE/HAVING 一样能用无权列做等值连接、范围判断和侧信道推断。
	for _, join := range stmt.Joins {
		refs = append(refs, condColumnRefs(join.On, scope, cfg)...)
	}
	// 条件里引用无权列同样要拦：`WHERE phone LIKE '138%'` 能把值一点点试出来，
	// 「不返回这一列」并不等于「不能用这一列做条件」
	refs = append(refs, condColumnRefs(stmt.Where, scope, cfg)...)
	// ORDER BY / GROUP BY / HAVING 同属「用这一列做条件」：
	// 按无权列排序就能二分出它的值，按它分组计数更直接暴露取值分布
	for _, group := range stmt.GroupBy {
		refs = append(refs, scanColumnRefs(group, scope, cfg)...)
	}
	refs = append(refs, condColumnRefs(stmt.Having, scope, cfg)...)
	for _, order := range stmt.OrderBy {
		refs = append(refs, scanColumnRefs(order.Text, scope, cfg)...)
	}
	// UNION 各分支是独立的表作用域：完整收集其 SELECT 列表与条件，不能只收投影列。
	for _, union := range stmt.Unions {
		refs = append(refs, selectStatementColumnRefs(union.Select, nil, cfg)...)
	}
	return refs
}

// condColumnRefs 条件表达式里的列引用：有结构化 AST 时按节点逐个归属，否则降级文本扫描。
func condColumnRefs(expr *sqlstmt.Expr, scope *tableScope, cfg tokenizer.DialectConfig) []ColumnRef {
	if expr == nil {
		return nil
	}
	if expr.Root != nil {
		return exprNodeColumnRefs(expr.Root, scope, cfg)
	}
	return scanColumnRefs(expr.Text, scope, cfg)
}

func exprText(expr *sqlstmt.Expr) string {
	if expr == nil {
		return ""
	}
	return expr.Text
}

// exprNodeColumnRefs 遍历条件表达式 AST，收集列引用并解析限定列所属表。
func exprNodeColumnRefs(node sqlstmt.ExprNode, scope *tableScope, cfg tokenizer.DialectConfig) []ColumnRef {
	switch n := node.(type) {
	case nil:
		return nil
	case *sqlstmt.ColumnRef:
		if n == nil || len(n.Parts) == 0 {
			return nil
		}
		column := cfg.UnquoteIdent(n.Parts[len(n.Parts)-1])
		if column == "" {
			return nil
		}
		qualifier := ""
		if len(n.Parts) >= 2 {
			qualifier = cfg.UnquoteIdent(n.Parts[len(n.Parts)-2])
		}
		return []ColumnRef{{Table: resolveColumnTable(scope, qualifier), Column: column}}
	case *sqlstmt.UnaryExpr:
		if n == nil {
			return nil
		}
		return exprNodeColumnRefs(n.Operand, scope, cfg)
	case *sqlstmt.BinaryExpr:
		if n == nil {
			return nil
		}
		return append(exprNodeColumnRefs(n.Left, scope, cfg), exprNodeColumnRefs(n.Right, scope, cfg)...)
	case *sqlstmt.ParenExpr:
		if n == nil {
			return nil
		}
		return exprNodeColumnRefs(n.Inner, scope, cfg)
	case *sqlstmt.FuncCall:
		if n == nil {
			return nil
		}
		refs := make([]ColumnRef, 0, len(n.Args))
		for _, arg := range n.Args {
			refs = append(refs, exprNodeColumnRefs(arg, scope, cfg)...)
		}
		return refs
	case *sqlstmt.CaseExpr:
		if n == nil {
			return nil
		}
		refs := exprNodeColumnRefs(n.Operand, scope, cfg)
		for _, when := range n.Whens {
			refs = append(refs, exprNodeColumnRefs(when.When, scope, cfg)...)
			refs = append(refs, exprNodeColumnRefs(when.Then, scope, cfg)...)
		}
		return append(refs, exprNodeColumnRefs(n.ElseExpr, scope, cfg)...)
	case *sqlstmt.InExpr:
		if n == nil {
			return nil
		}
		refs := exprNodeColumnRefs(n.Operand, scope, cfg)
		for _, item := range n.List {
			refs = append(refs, exprNodeColumnRefs(item, scope, cfg)...)
		}
		if n.Subquery != nil {
			refs = append(refs, selectStatementColumnRefs(n.Subquery, scope, cfg)...)
		}
		return refs
	case *sqlstmt.BetweenExpr:
		if n == nil {
			return nil
		}
		refs := exprNodeColumnRefs(n.Operand, scope, cfg)
		refs = append(refs, exprNodeColumnRefs(n.Low, scope, cfg)...)
		return append(refs, exprNodeColumnRefs(n.High, scope, cfg)...)
	case *sqlstmt.LikeExpr:
		if n == nil {
			return nil
		}
		refs := exprNodeColumnRefs(n.Operand, scope, cfg)
		refs = append(refs, exprNodeColumnRefs(n.Pattern, scope, cfg)...)
		return append(refs, exprNodeColumnRefs(n.Escape, scope, cfg)...)
	case *sqlstmt.IsNullExpr:
		if n == nil {
			return nil
		}
		return exprNodeColumnRefs(n.Operand, scope, cfg)
	case *sqlstmt.ExistsExpr:
		if n == nil || n.Subquery == nil {
			return nil
		}
		return selectStatementColumnRefs(n.Subquery, scope, cfg)
	case *sqlstmt.SubQueryExpr:
		if n == nil {
			return nil
		}
		return selectStatementColumnRefs(n.Select, scope, cfg)
	case *sqlstmt.Literal:
		return nil
	default:
		// 未来新增节点类型：降级为文本扫描，宁可多拦不可漏列
		return scanColumnRefs(node.Text(), scope, cfg)
	}
}

// splitQualifiedColumn 拆分 UPDATE SET 的列文本为「归属表 + 列名」。
// 解析器产出的是逐段去引用后的列路径（段间用 . 连接），此处只拆最后一段限定符。
func splitQualifiedColumn(raw string, scope *tableScope) (table, column string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", ""
	}
	idx := strings.LastIndex(text, ".")
	if idx < 0 {
		return "", text
	}
	column = strings.TrimSpace(text[idx+1:])
	qualifier := strings.TrimSpace(text[:idx])
	if inner := strings.LastIndex(qualifier, "."); inner >= 0 {
		qualifier = strings.TrimSpace(qualifier[inner+1:])
	}
	if scope != nil {
		table = scope.resolve(qualifier)
	}
	return table, column
}

// scanColumnRefs 文本里的列引用扫描（表达式降级/ORDER BY/GROUP BY/DML 原文兜底）。
//
// 连续的点分标识符识别为一处引用：a.b 视为「限定符 a + 列 b」，限定符经作用域解析到
// 真实表；裸标识符 Table 留空交给调用方保守判定。词法上只把真正的标识符当列引用：
// 字符串字面量、数字、注释、函数名（后接 '('）、AS 后别名与 SQL 结构关键字跳过；
// 引号包裹的标识符仍按标识符保留。
//
// 字符串/引用标识符/注释与方言字面量（PG dollar-quote、Oracle q-quote、E'...' 等）的边界
// 统一交给 cfg.SkipRegion（与解析器/切割器共用 tokenizer.DialectConfig），不在此重写方言词法；
// 未闭合或歧义形态按保守方向继续扫描（宁可多报列，不可漏列）。
func scanColumnRefs(text string, scope *tableScope, cfg tokenizer.DialectConfig) []ColumnRef {
	if text == "" {
		return nil
	}
	n := len(text)
	refs := make([]ColumnRef, 0, 8)

	skipSpaces := func(i int) int {
		for i < n && isSpaceByte(text[i]) {
			i++
		}
		return i
	}

	// readIdent 读取 i 处的一个标识符：未加引号标识符，或方言词法判定为引用标识符的区域。
	// MySQL/ClickHouse 的双引号在词法能力表里默认是字符串，但 ANSI_QUOTES 等模式下是标识符：
	// 列引用抽取无法知道会话模式，双引号内容仍按「可能是标识符」保守提取。
	readIdent := func(start int) scannedIdent {
		if start >= n {
			return scannedIdent{next: start}
		}
		if end, kind, closed, hit := cfg.SkipRegion(text, start); hit {
			if !closed {
				return scannedIdent{next: start + 1}
			}
			isIdentRegion := kind == tokenizer.RegionIdentifier ||
				(kind == tokenizer.RegionString && text[start] == '"')
			if !isIdentRegion {
				return scannedIdent{next: end}
			}
			name := cfg.UnquoteIdent(text[start:end])
			if name == "" {
				return scannedIdent{next: end}
			}
			return scannedIdent{text: name, quoted: true, next: end, ok: true}
		}
		if !isIdentStart(text[start]) {
			return scannedIdent{next: start}
		}
		j := start
		for j < n && isIdentPart(text[j]) {
			j++
		}
		return scannedIdent{text: text[start:j], next: j, ok: true}
	}
	// consumeChain 跳过一段点分标识符链（用于 AS 别名 / ::type）
	consumeChain := func(start int) (int, bool) {
		id := readIdent(start)
		if !id.ok {
			return start, false
		}
		i := id.next
		for {
			j := skipSpaces(i)
			if j >= n || text[j] != '.' {
				break
			}
			k := skipSpaces(j + 1)
			part := readIdent(k)
			if !part.ok || part.text == "" {
				break
			}
			i = part.next
		}
		return i, true
	}

	i := 0
	skipAlias := false
	for i < n {
		c := text[i]
		if isSpaceByte(c) {
			i++
			continue
		}
		if end, kind, closed, hit := cfg.SkipRegion(text, i); hit {
			switch kind {
			case tokenizer.RegionLineComment:
				i = end
				continue
			case tokenizer.RegionBlockComment:
				if cfg.IsExecutableComment(text, i) {
					// 可执行注释的内容会被 MySQL 服务端当作 SQL 执行：不整段跳过，继续扫描内容
					i += 2
					continue
				}
				if !closed {
					// 未闭合不吞剩余文本，继续按普通文本扫描（宁可多报）
					i += 2
					continue
				}
				i = end
				continue
			case tokenizer.RegionAltQuote, tokenizer.RegionDollar:
				if !closed {
					i++
					continue
				}
				if skipAlias {
					skipAlias = false
				}
				i = end
				continue
			case tokenizer.RegionString:
				// 单引号始终是字符串；双引号（MySQL/ClickHouse 默认字符串、ANSI_QUOTES 下是标识符）
				// 留给下方标识符链按「可能是列引用」保守提取。
				if c != '"' {
					if !closed {
						i++
						continue
					}
					if skipAlias {
						skipAlias = false
					}
					i = end
					continue
				}
			case tokenizer.RegionIdentifier:
				// 引用标识符：交给下方标识符链读取/解码
			}
		}
		// PostgreSQL ::type 类型转换：类型名不是列引用
		if c == ':' && i+1 < n && text[i+1] == ':' {
			i = skipSpaces(i + 2)
			if end, ok := consumeChain(i); ok {
				i = end
			}
			continue
		}
		if skipAlias {
			if end, ok := consumeChain(i); ok {
				i = end
				skipAlias = false
				continue
			}
			skipAlias = false
			i++
			continue
		}

		first := readIdent(i)
		if !first.ok {
			i++
			continue
		}
		parts := []scannedIdent{first}
		i = first.next
		for {
			j := skipSpaces(i)
			if j >= n || text[j] != '.' {
				break
			}
			k := skipSpaces(j + 1)
			part := readIdent(k)
			if !part.ok || part.text == "" {
				break
			}
			parts = append(parts, part)
			i = part.next
		}

		if len(parts) == 1 && !parts[0].quoted {
			lower := strings.ToLower(parts[0].text)
			if lower == "as" {
				skipAlias = true
				continue
			}
			if _, ok := columnScanKeywords[lower]; ok {
				continue
			}
			// PG E'...' 转义字符串前缀不是列引用（引号区域由下一轮 SkipRegion 按方言跳过）
			if i < n && text[i] == '\'' && cfg.IsEscapeStringQuote(text, i) {
				continue
			}
		}
		// 标识符后紧跟 '('：是函数调用名，不是列引用（参数由后续循环继续扫描）
		if next := skipSpaces(i); next < n && text[next] == '(' {
			continue
		}
		column := parts[len(parts)-1].text
		if column == "" {
			continue
		}
		qualifier := ""
		if len(parts) >= 2 {
			qualifier = parts[len(parts)-2].text
		}
		refs = append(refs, ColumnRef{Table: resolveColumnTable(scope, qualifier), Column: column})
	}
	return refs
}

// columnScanKeywords SQL 结构保留字：只在单段未加引号的单词形态下跳过；
// 限定形式（如 t.order）仍按列引用处理。
var columnScanKeywords = map[string]struct{}{
	"select": {}, "from": {}, "where": {}, "and": {}, "or": {}, "not": {},
	"is": {}, "null": {}, "true": {}, "false": {}, "unknown": {},
	"like": {}, "ilike": {}, "in": {}, "between": {}, "exists": {}, "as": {},
	"case": {}, "when": {}, "then": {}, "else": {}, "end": {},
	"distinct": {}, "all": {}, "any": {}, "some": {},
	"order": {}, "by": {}, "asc": {}, "desc": {},
	"group": {}, "having": {}, "limit": {}, "offset": {},
	"union": {}, "intersect": {}, "except": {},
	"join": {}, "straight_join": {}, "inner": {}, "outer": {}, "full": {},
	"left": {}, "right": {}, "cross": {}, "natural": {}, "on": {}, "using": {},
	"insert": {}, "into": {}, "update": {}, "delete": {}, "set": {},
	"values": {}, "returning": {}, "with": {}, "for": {},
	"over": {}, "partition": {}, "window": {},
	"unbounded": {}, "preceding": {}, "following": {},
}

type scannedIdent struct {
	text   string
	quoted bool
	next   int
	ok     bool
}

// normalizeQualifier 归一限定符（表别名/表名）：解析器与扫描器均已去引用，仅做大小写归一
func normalizeQualifier(qualifier string) string {
	return strings.ToLower(strings.TrimSpace(qualifier))
}

func isIdentStart(b byte) bool {
	return b == '_' || b == '$' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b >= 0x80
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// StatementTables 语句里可静态确定的表名（去重、保持出现顺序、忽略 schema 前缀）。
//
// 只处理「表引用一目了然」的四种形态；CTE / 子查询 / INSERT…SELECT 的来源表返回空，
// 由调用方据此把结论降级为「未能核对」而不是「核对通过」。
func StatementTables(stmt sqlstmt.Stmt) []string {
	var tables []string
	seen := make(map[string]struct{})
	add := func(ref sqlstmt.TableRef) {
		name := strings.TrimSpace(ref.Name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		tables = append(tables, name)
	}

	switch typed := stmt.(type) {
	case *sqlstmt.SelectStmt:
		collectSelectTables(typed, add)
	case *sqlstmt.InsertStmt:
		add(typed.Table)
	case *sqlstmt.UpdateStmt:
		for _, table := range typed.Tables {
			add(table)
		}
	case *sqlstmt.DeleteStmt:
		for _, table := range typed.Tables {
			add(table)
		}
	}
	return tables
}

// collectSelectTables 递归收 FROM / JOIN / UNION 各分支的表引用
func collectSelectTables(stmt *sqlstmt.SelectStmt, add func(sqlstmt.TableRef)) {
	if stmt == nil {
		return
	}
	for _, from := range stmt.From {
		add(from)
	}
	for _, join := range stmt.Joins {
		add(join.Table)
	}
	for _, union := range stmt.Unions {
		collectSelectTables(union.Select, add)
	}
}

// IdentifierWords 从表达式文本里取标识符（字母/下划线开头）。
//
// 不做关键字过滤：本函数只用于「与具体列名/表名比对」，关键字永远配不上真正的标识符，
// 多留几个词不会带来误判，却能避免维护一份与解析器不同步的关键字表。
func IdentifierWords(text string) []string {
	words := make([]string, 0, 8)
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			words = append(words, current.String())
			current.Reset()
		}
	}
	for _, r := range text {
		switch {
		case r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			current.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return words
}
