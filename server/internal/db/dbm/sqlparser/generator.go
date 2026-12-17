package sqlparser

import (
	"fmt"
	"strings"
	"unicode"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// SQLGenerator SQL 生成器接口：将 AST 转换回 SQL 文本。
// 设计对齐 Apache Calcite 的 RelWriter 理念，按目标方言配置（DialectConfig）生成 SQL，
// 用于方言转换（MySQL → PostgreSQL）、SQL 格式化、查询改写等场景
type SQLGenerator interface {
	// GenerateStmt 生成语句级 SQL
	GenerateStmt(stmt sqlstmt.Stmt) string
	// GenerateExpr 生成表达式级 SQL
	GenerateExpr(node sqlstmt.ExprNode) string
}

// NewSQLGenerator 创建方言感知的 SQL 生成器
func NewSQLGenerator(cfg tokenizer.DialectConfig) SQLGenerator {
	return &defaultGenerator{cfg: cfg}
}

// defaultGenerator 默认 SQL 生成器实现
type defaultGenerator struct {
	cfg tokenizer.DialectConfig
}

func (g *defaultGenerator) GenerateStmt(stmt sqlstmt.Stmt) string {
	if stmt == nil {
		return ""
	}
	if sel, ok := stmt.(*sqlstmt.SelectStmt); ok {
		return g.generateSelect(sel)
	}
	// 非 SELECT 语句：AST 保留原文 Text，直接回放（不丢方言特有语法）
	return stmt.GetText()
}

func (g *defaultGenerator) GenerateExpr(node sqlstmt.ExprNode) string {
	return GenerateFromExpr(node)
}

func (g *defaultGenerator) generateSelect(sel *sqlstmt.SelectStmt) string {
	hasUnions := len(sel.Unions) > 0
	branchOrder := sel.OrderBy
	branchLimit := sel.Limit
	branchSettings := sel.Settings
	var globalOrder []sqlstmt.OrderByItem
	var globalLimit *sqlstmt.Limit
	globalSettings := ""
	if hasUnions {
		// 集合操作：尾部子句需区分「左操作数自身」与「整个集合结果」。
		// 括号包裹的左操作数自身尾部在解析时分离保存在 Left* 字段；
		// 非括号左操作数的尾部已上提为全局，分支自身无尾部。
		if sel.Parenthesized {
			branchOrder = sel.LeftOrderBy
			branchLimit = sel.LeftLimit
			branchSettings = sel.LeftSettings
		} else {
			branchOrder = nil
			branchLimit = nil
			branchSettings = ""
		}
		globalOrder = sel.OrderBy
		globalLimit = sel.Limit
		globalSettings = sel.Settings
	}
	// 行限制：TOP n 形态（SQL Server/达梦）在 SELECT 与投影之间；其余形态在语句尾部。
	// 优先回放解析期保留的原始文本（Limit.Text），保持目标方言语法；无文本时按 Count/Offset 生成。
	topSource := branchLimit
	if topSource == nil && hasUnions && !sel.Parenthesized && isTopLimitClause(globalLimit) {
		// 非括号首分支的 TOP 留在全局字段（TOP 不属于集合结果尾部），按首分支 TOP 输出
		topSource = globalLimit
		globalLimit = nil
	}
	topText, tailLimit := splitLimitClause(topSource)

	var b strings.Builder
	b.WriteString("SELECT ")

	if sel.DistinctOn != "" {
		b.WriteString("DISTINCT ON (")
		b.WriteString(sel.DistinctOn)
		b.WriteString(") ")
	} else if sel.Distinct {
		b.WriteString("DISTINCT ")
	}
	if topText != "" {
		b.WriteString(topText)
		b.WriteString(" ")
	}

	// 投影
	for i, item := range sel.Items {
		if i > 0 {
			b.WriteString(", ")
		}
		if item.Text != "" {
			b.WriteString(item.Text)
		} else if item.Kind == sqlstmt.SelectItemStar {
			if item.TableAlias != "" {
				b.WriteString(g.quoteIdent(item.TableAlias))
				b.WriteString(".*")
			} else {
				b.WriteString("*")
			}
		}
	}

	// SELECT ... INTO（结构化位置在投影与 FROM 之间；MySQL 尾置 INTO 等价可前移）
	if sel.IntoText != "" {
		b.WriteString(" ")
		b.WriteString(sel.IntoText)
	}

	// FROM
	if len(sel.From) > 0 {
		b.WriteString(" FROM ")
		for i, t := range sel.From {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(g.quoteTableRef(t))
		}
	}

	// JOIN
	for _, j := range sel.Joins {
		b.WriteString(" ")
		if j.Table.Name == "" && j.Text != "" {
			// APPLY 表值函数等无表引用的连接形态：原文已含连接词/函数/别名，直接回放
			b.WriteString(j.Text)
			continue
		}
		switch j.Feature {
		case tokenizer.FeatureStraightJoin:
			b.WriteString("STRAIGHT_JOIN")
		case tokenizer.FeatureCrossApply:
			if j.Kind == sqlstmt.JoinKindLeft {
				b.WriteString("OUTER APPLY")
			} else {
				b.WriteString("CROSS APPLY")
			}
		default:
			if j.Global {
				b.WriteString("GLOBAL ")
			}
			switch j.Kind {
			case sqlstmt.JoinKindInner:
				b.WriteString("JOIN")
			case sqlstmt.JoinKindLeft:
				b.WriteString("LEFT JOIN")
			case sqlstmt.JoinKindRight:
				b.WriteString("RIGHT JOIN")
			case sqlstmt.JoinKindFull:
				b.WriteString("FULL JOIN")
			case sqlstmt.JoinKindCross:
				b.WriteString("CROSS JOIN")
			case sqlstmt.JoinKindNatural:
				b.WriteString("NATURAL JOIN")
			}
		}
		b.WriteString(" ")
		b.WriteString(g.quoteTableRef(j.Table))
		if len(j.Using) > 0 {
			b.WriteString(" USING (")
			for i, col := range j.Using {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(g.quoteIdent(col))
			}
			b.WriteString(")")
		} else if j.On != nil && j.On.Text != "" {
			b.WriteString(" ON ")
			b.WriteString(j.On.Text)
		}
	}

	// ClickHouse ARRAY JOIN（位于 FROM/JOIN 之后、WHERE 之前）
	if sel.ArrayJoinText != "" {
		b.WriteString(" ")
		b.WriteString(sel.ArrayJoinText)
	}

	// PREWHERE/WHERE：解析时 Where.Text 可能是 PREWHERE + WHERE 合并文本，这里拆分回放
	preText, whereText := "", ""
	if sel.Prewhere != nil && sel.Prewhere.Text != "" {
		preText = sel.Prewhere.Text
		if sel.Where != nil && sel.Where.Text != "" && sel.Where.Text != sel.Prewhere.Text {
			prefix := sel.Prewhere.Text + " AND "
			if strings.HasPrefix(sel.Where.Text, prefix) {
				whereText = strings.TrimSpace(sel.Where.Text[len(prefix):])
			} else {
				whereText = sel.Where.Text
			}
		}
	} else if sel.Where != nil && sel.Where.Text != "" {
		whereText = sel.Where.Text
	}
	if preText != "" {
		b.WriteString(" PREWHERE ")
		b.WriteString(preText)
	}
	if whereText != "" {
		b.WriteString(" WHERE ")
		b.WriteString(whereText)
	}

	// 层次查询（WHERE 之后、GROUP BY 之前）
	if sel.Hierarchic != nil {
		htext := strings.TrimSpace(sel.Hierarchic.Text)
		if htext == "" {
			var parts []string
			if sel.Hierarchic.StartWith != "" {
				parts = append(parts, "START WITH "+sel.Hierarchic.StartWith)
			}
			if sel.Hierarchic.ConnectBy != "" {
				s := "CONNECT BY "
				if sel.Hierarchic.NoCycle {
					s += "NOCYCLE "
				}
				parts = append(parts, s+sel.Hierarchic.ConnectBy)
			}
			htext = strings.Join(parts, " ")
		}
		if htext != "" {
			b.WriteString(" ")
			b.WriteString(htext)
		}
	}

	// GROUP BY
	if len(sel.GroupBy) > 0 {
		b.WriteString(" GROUP BY ")
		b.WriteString(strings.Join(sel.GroupBy, ", "))
	}

	// HAVING
	if sel.Having != nil && sel.Having.Text != "" {
		b.WriteString(" HAVING ")
		b.WriteString(sel.Having.Text)
	}

	// MODEL 子句（HAVING 之后、集合操作/ORDER BY 之前）
	if sel.ModelText != "" {
		b.WriteString(" ")
		b.WriteString(sel.ModelText)
	}

	// 命名窗口定义 WINDOW w AS (...)（HAVING/MODEL 之后、ORDER BY 之前）
	if sel.WindowText != "" {
		b.WriteString(" ")
		b.WriteString(sel.WindowText)
	}

	// 分支尾部：ORDER BY / LIMIT / SETTINGS。
	// 括号包裹时这些子句必须留在括号内（如 (SELECT ... ORDER BY ... LIMIT 1) UNION ...）
	writeOrderByItems(&b, branchOrder)
	if tailLimit != "" {
		b.WriteString(" ")
		b.WriteString(tailLimit)
	}
	if branchSettings != "" {
		b.WriteString(" ")
		b.WriteString(branchSettings)
	}

	// UNION 链必须位于主体与全局 ORDER BY/LIMIT 之间（SQL 语法顺序）。
	// 左侧操作数若在源 SQL 中被括号包裹（子句归属该分支），先包住主体再接集合操作
	var full strings.Builder
	if sel.Parenthesized {
		full.WriteString("(")
		full.WriteString(b.String())
		full.WriteString(")")
	} else {
		full.WriteString(b.String())
	}
	for _, u := range sel.Unions {
		full.WriteString(" ")
		full.WriteString(u.Op)
		if u.All {
			full.WriteString(" ALL")
		}
		full.WriteString(" ")
		if u.Grouped {
			full.WriteString("(")
		}
		if u.Select != nil {
			full.WriteString(g.generateSelect(u.Select))
		} else {
			full.WriteString(u.Text)
		}
		if u.Grouped {
			full.WriteString(")")
		}
	}

	if hasUnions {
		// 全局 ORDER BY（作用于整个集合操作结果）
		writeOrderByItems(&full, globalOrder)
		if _, tail := splitLimitClause(globalLimit); tail != "" {
			full.WriteString(" ")
			full.WriteString(tail)
		}
		// ClickHouse SETTINGS（位于 LIMIT 之后，SELECT 语法末尾）
		if globalSettings != "" {
			full.WriteString(" ")
			full.WriteString(globalSettings)
		}
	}

	// 行锁子句（FOR UPDATE ... / LOCK IN SHARE MODE）位于分页与 SETTINGS 之后
	if sel.LockText != "" {
		full.WriteString(" ")
		full.WriteString(sel.LockText)
	}

	return full.String()
}

// isTopLimitClause 判断 Limit 是否为 TOP n 形态（位于 SELECT 与投影之间）
func isTopLimitClause(lim *sqlstmt.Limit) bool {
	if lim == nil {
		return false
	}
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(lim.Text)), "TOP ")
}

// splitLimitClause 将行限制拆为前置 TOP 文本与尾部行限制文本；
// 优先回放解析期原始文本，无文本时按 Count/Offset 生成 LIMIT 形态
func splitLimitClause(lim *sqlstmt.Limit) (topText, tailText string) {
	if lim == nil {
		return "", ""
	}
	raw := strings.TrimSpace(lim.Text)
	if raw != "" {
		if strings.HasPrefix(strings.ToUpper(raw), "TOP ") {
			return raw, ""
		}
		return "", raw
	}
	if lim.Offset > 0 {
		return "", fmt.Sprintf("LIMIT %d OFFSET %d", lim.Count, lim.Offset)
	}
	if lim.Count > 0 {
		return "", fmt.Sprintf("LIMIT %d", lim.Count)
	}
	return "", ""
}

// writeOrderByItems 输出 ORDER BY 子句（含 ASC/DESC 与 NULLS FIRST/LAST 修饰）
func writeOrderByItems(b *strings.Builder, items []sqlstmt.OrderByItem) {
	if len(items) == 0 {
		return
	}
	b.WriteString(" ORDER BY ")
	for i, o := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(o.Text)
		if o.Desc {
			b.WriteString(" DESC")
		}
		if o.Nulls != "" {
			b.WriteString(" NULLS ")
			b.WriteString(o.Nulls)
		}
	}
}

// quoteTableRef 生成表引用：派生表（原文以 "(" 开头）原样回放；
// 普通表（含 schema.table 限定）逐段按需引用；LATERAL/PIVOT/闪回归位回放，别名后接表提示原文
func (g *defaultGenerator) quoteTableRef(t sqlstmt.TableRef) string {
	name := strings.TrimSpace(t.Name)
	expr := name
	if !strings.HasPrefix(name, "(") {
		full := name
		if schema := strings.TrimSpace(t.Schema); schema != "" {
			full = schema + "." + name
		}
		expr = g.quoteQualifiedIdent(full, t.BacktickQuoted || t.BracketQuoted || t.DoubleQuoted)
	}
	if t.Lateral {
		expr = "LATERAL " + expr
	}
	if t.FlashbackText != "" {
		expr += " " + t.FlashbackText
	}
	if t.PivotText != "" {
		expr += " " + t.PivotText
	}
	if t.Alias != "" {
		expr += " " + g.quoteIdent(t.Alias)
	}
	if t.HintsText != "" {
		expr += " " + t.HintsText
	}
	return expr
}

// quoteQualifiedIdent 逐段引用限定名（schema.table / catalog.schema.table），
// 按引号感知切分，不拆开被引号包裹的标识符（如 "my.table" 保持整体）；
// forceQuote 为 true 时（源 SQL 显式引用了表名）保留引用以维持大小写敏感等语义
func (g *defaultGenerator) quoteQualifiedIdent(name string, forceQuote bool) string {
	parts := splitQualifiedIdent(name)
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if forceQuote {
			parts[i] = g.quoteIdentForce(p)
		} else {
			parts[i] = g.quoteIdent(p)
		}
	}
	return strings.Join(parts, ".")
}

// splitQualifiedIdent 按顶层 '.' 切分限定名，引号/方括号内的 '.' 不切分
func splitQualifiedIdent(name string) []string {
	var parts []string
	start := 0
	var closeQuote byte
	for i := 0; i < len(name); i++ {
		c := name[i]
		if closeQuote != 0 {
			if c == closeQuote {
				closeQuote = 0
			}
			continue
		}
		switch c {
		case '`', '"':
			closeQuote = c
		case '[':
			closeQuote = ']'
		case '.':
			parts = append(parts, name[start:i])
			start = i + 1
		}
	}
	return append(parts, name[start:])
}

// quoteIdent 按目标方言按需引用标识符：
// 已是引用形态直接返回；简单标识符（字母/下划线开头，仅含字母/数字/_/$）且非本方言关键字
// 保持未引用形态（避免 README 的语义漂移：PG 中未引用 Users 折叠为小写，加引号会变成区分大小写）；
// 必须引用时用方言首选引用符并按方言规则双写转义内部闭合符
func (g *defaultGenerator) quoteIdent(name string) string {
	if name == "" {
		return ""
	}
	prefix, suffix := g.cfg.IdentQuoting.Prefix, g.cfg.IdentQuoting.Suffix
	// 已有引用形态：按目标方言重新引用（脱引用后再按目标引用符双写转义），
	// 避免把反引号/方括号原样带到不识别它们的方言
	if raw, quoted := unquoteIdentifier(name); quoted {
		if prefix == 0 {
			return raw
		}
		if suffix != 0 {
			raw = strings.ReplaceAll(raw, string(suffix), string(suffix)+string(suffix))
		}
		return string(prefix) + raw + string(suffix)
	}
	if prefix == 0 {
		return name
	}
	if isSimpleIdentifier(name) && !g.cfg.IsKeyword(name) {
		return name
	}
	if suffix != 0 {
		// 引用符内部同形闭合符按各方言约定双写转义（反引号/双引号/方括号均适用）
		name = strings.ReplaceAll(name, string(suffix), string(suffix)+string(suffix))
	}
	return string(prefix) + name + string(suffix)
}

// quoteIdentForce 强制按目标方言首选引用符引用标识符（用于源 SQL 显式引用、需保持原大小写的标识符）
func (g *defaultGenerator) quoteIdentForce(name string) string {
	if name == "" {
		return ""
	}
	raw := name
	if unquoted, quoted := unquoteIdentifier(name); quoted {
		raw = unquoted
	}
	prefix, suffix := g.cfg.IdentQuoting.Prefix, g.cfg.IdentQuoting.Suffix
	if prefix == 0 {
		return raw
	}
	if suffix != 0 {
		raw = strings.ReplaceAll(raw, string(suffix), string(suffix)+string(suffix))
	}
	return string(prefix) + raw + string(suffix)
}

// unquoteIdentifier 脱去标识符外层引用符并反转义内部闭合符；非引用形态返回 (原文, false)
func unquoteIdentifier(name string) (string, bool) {
	if len(name) < 2 {
		return name, false
	}
	switch name[0] {
	case '`':
		if name[len(name)-1] == '`' {
			return strings.ReplaceAll(name[1:len(name)-1], "``", "`"), true
		}
	case '"':
		if name[len(name)-1] == '"' {
			return strings.ReplaceAll(name[1:len(name)-1], `""`, `"`), true
		}
	case '[':
		if name[len(name)-1] == ']' {
			return strings.ReplaceAll(name[1:len(name)-1], "]]", "]"), true
		}
	}
	return name, false
}

// isSimpleIdentifier 判断是否为可安全不加引号的简单标识符
func isSimpleIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if unicode.IsLetter(r) || r == '_' {
			continue
		}
		if unicode.IsDigit(r) || r == '$' {
			if i == 0 {
				return false
			}
			continue
		}
		return false
	}
	return true
}

// GenerateFromExpr 从表达式 AST 生成 SQL（供外部直接调用）
func GenerateFromExpr(node sqlstmt.ExprNode) string {
	if node == nil {
		return ""
	}
	switch n := node.(type) {
	case *sqlstmt.CastExpr:
		return n.FuncName + "(" + GenerateFromExpr(n.Expr) + " AS " + n.TypeName + ")"
	case *sqlstmt.ExtractExpr:
		return "EXTRACT(" + n.Field + " FROM " + GenerateFromExpr(n.Expr) + ")"
	case *sqlstmt.IntervalExpr:
		s := "INTERVAL " + GenerateFromExpr(n.Value) + " " + n.Unit
		if n.EndUnit != "" {
			s += " TO " + n.EndUnit
		}
		return s
	case *sqlstmt.WindowExpr:
		var b strings.Builder
		b.WriteString(n.Function)
		b.WriteString("(")
		if n.Star {
			b.WriteString("*")
		} else {
			if n.Distinct {
				b.WriteString("DISTINCT ")
			}
			for i, a := range n.Args {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(GenerateFromExpr(a))
			}
		}
		b.WriteString(") OVER (")
		wrote := false
		if len(n.PartitionBy) > 0 {
			b.WriteString("PARTITION BY ")
			for i, p := range n.PartitionBy {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(GenerateFromExpr(p))
			}
			wrote = true
		}
		if len(n.OrderBy) > 0 {
			if wrote {
				b.WriteString(" ")
			}
			b.WriteString("ORDER BY ")
			for i, o := range n.OrderBy {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(o.Text)
				if o.Desc {
					b.WriteString(" DESC")
				}
				if o.Nulls != "" {
					b.WriteString(" NULLS ")
					b.WriteString(o.Nulls)
				}
			}
			wrote = true
		}
		if n.Frame != nil {
			if wrote {
				b.WriteString(" ")
			}
			b.WriteString(n.Frame.Type)
			b.WriteString(" ")
			if n.Frame.End != "" {
				b.WriteString("BETWEEN " + n.Frame.Start + " AND " + n.Frame.End)
			} else {
				b.WriteString(n.Frame.Start)
			}
		}
		b.WriteString(")")
		return b.String()
	default:
		// 非专门构造的节点：优先返回原始文本保真（大小写/字面量不被规范化改写），
		// 手工构造无原文时退回规范化 String()
		if raw := strings.TrimSpace(node.Text()); raw != "" {
			return raw
		}
		return node.String()
	}
}
