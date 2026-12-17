package sqlstmt

import "strings"

// ExprNode 条件表达式AST节点接口（WHERE/HAVING/ON等场景的结构化表示）。
// 每个节点保留其覆盖的原始SQL文本（Text），供上层回填与降级使用；
// String() 返回规范化序列化形式，供跨方言一致性断言与调试
type ExprNode interface {
	// Text 节点覆盖的原始SQL文本
	Text() string
	// String 规范化序列化（大小写归一，用于结构比对）
	String() string
}

// NodeBase 节点公共部分：节点覆盖的原始SQL文本（解析器构造节点时填充）
type NodeBase struct {
	Raw string
}

func (n NodeBase) Text() string { return n.Raw }

// Literal 字面量：数字/字符串/NULL/TRUE/FALSE/占位参数
type Literal struct {
	NodeBase
	Value string // 原始字面量文本（含引号）
}

// RawExprKind 降级表达式的结构化分类：供上层按类别做差异化处理
// （如脱敏对 FuncCast 内的列做穿透、校验器对 FuncWindow 做方言能力检查）
type RawExprKind int

const (
	RawExprUnknown     RawExprKind = iota
	RawExprCast                    // CAST(x AS type) / TRY_CAST / ::type
	RawExprExtract                 // EXTRACT(field FROM expr)
	RawExprWindow                  // func(...) OVER (...)
	RawExprArray                   // ARRAY[...] / func ANY/ALL/SOME (...)
	RawExprInterval                // INTERVAL '1' DAY
	RawExprSpecialFunc             // 其他含特殊语法的函数（EXTRACT/SUBSTRING/TRIM 等）
)

// RawExpr 降级原文表达式节点：用于结构特殊但可整体确定边界的表达式片段。
// Kind 提供结构化分类（供上层按类别差异化处理），FuncName 记录函数名（供脱敏穿透），
// 调用方对其做引用抽取时应按 Text() 原文保守扫描。
type RawExpr struct {
	NodeBase
	Kind     RawExprKind // 结构化分类（零值 = 未知，向后兼容）
	FuncName string      // 函数名（大写），空串表示非函数形态
}

func (n *RawExpr) String() string {
	return strings.ToUpper(strings.Join(strings.Fields(n.Raw), " "))
}

func (n *Literal) String() string { return n.Value }

// ColumnRef 列引用：支持 a.b.c 限定形式，Parts保留原始片段（含引号原文）
type ColumnRef struct {
	NodeBase
	Parts []string
}

func (n *ColumnRef) String() string { return strings.Join(n.Parts, ".") }

// Name 返回去引号后的列名（最后一段），供脱敏等按列名匹配的场景使用。
// 支持反引号、双引号、方括号三类按方言约定双写转义的引用形态。
func (n *ColumnRef) Name() string {
	if len(n.Parts) == 0 {
		return ""
	}
	last := n.Parts[len(n.Parts)-1]
	if len(last) >= 2 {
		switch {
		case last[0] == '`' && last[len(last)-1] == '`':
			return strings.ReplaceAll(last[1:len(last)-1], "``", "`")
		case last[0] == '"' && last[len(last)-1] == '"':
			return strings.ReplaceAll(last[1:len(last)-1], `""`, `"`)
		case last[0] == '[' && last[len(last)-1] == ']':
			return strings.ReplaceAll(last[1:len(last)-1], "]]", "]")
		}
	}
	return last
}

// UnaryExpr 一元运算：NOT / - / +
type UnaryExpr struct {
	NodeBase
	Op      string
	Operand ExprNode
}

func (n *UnaryExpr) String() string {
	return "(" + n.Op + " " + n.Operand.String() + ")"
}

// BinaryExpr 二元运算：算术/比较/逻辑/拼接/JSON等（AND OR = <> < <= > >= + - * / || :: -> ->> ...）
type BinaryExpr struct {
	NodeBase
	Op    string // 规范化为大写
	Left  ExprNode
	Right ExprNode
}

func (n *BinaryExpr) String() string {
	return "(" + n.Left.String() + " " + n.Op + " " + n.Right.String() + ")"
}

// ParenExpr 括号表达式（优先级覆盖）
type ParenExpr struct {
	NodeBase
	Inner ExprNode
}

func (n *ParenExpr) String() string { return "(" + n.Inner.String() + ")" }

// FuncCall 函数调用
type FuncCall struct {
	NodeBase
	Name     string // 大写
	Args     []ExprNode
	Star     bool // COUNT(*) 形态
	Distinct bool // COUNT(DISTINCT a) 形态
}

func (n *FuncCall) String() string {
	parts := make([]string, 0, len(n.Args))
	for _, a := range n.Args {
		parts = append(parts, a.String())
	}
	inner := strings.Join(parts, ", ")
	if n.Star {
		inner = "*"
	} else if n.Distinct {
		inner = "DISTINCT " + inner
	}
	return n.Name + "(" + inner + ")"
}

// CaseExpr CASE WHEN表达式
type CaseExpr struct {
	NodeBase
	Operand  ExprNode // 可为nil（搜索形态 CASE WHEN cond...）
	Whens    []CaseWhen
	ElseExpr ExprNode // 可为nil
}

type CaseWhen struct {
	When ExprNode
	Then ExprNode
}

func (n *CaseExpr) String() string {
	var b strings.Builder
	b.WriteString("CASE")
	if n.Operand != nil {
		b.WriteString(" " + n.Operand.String())
	}
	for _, w := range n.Whens {
		b.WriteString(" WHEN " + w.When.String() + " THEN " + w.Then.String())
	}
	if n.ElseExpr != nil {
		b.WriteString(" ELSE " + n.ElseExpr.String())
	}
	b.WriteString(" END")
	return b.String()
}

// InExpr IN / NOT IN（列表或子查询二选一）
type InExpr struct {
	NodeBase
	Operand  ExprNode
	Not      bool
	List     []ExprNode  // IN (1, 2, 3)
	Subquery *SelectStmt // IN (SELECT ...)
}

func (n *InExpr) String() string {
	op := "IN"
	if n.Not {
		op = "NOT IN"
	}
	if n.Subquery != nil {
		return "(" + n.Operand.String() + " " + op + " (SUBQUERY))"
	}
	parts := make([]string, 0, len(n.List))
	for _, e := range n.List {
		parts = append(parts, e.String())
	}
	return "(" + n.Operand.String() + " " + op + " (" + strings.Join(parts, ", ") + "))"
}

// BetweenExpr BETWEEN AND / NOT BETWEEN
type BetweenExpr struct {
	NodeBase
	Operand ExprNode
	Not     bool
	Low     ExprNode
	High    ExprNode
}

func (n *BetweenExpr) String() string {
	op := "BETWEEN"
	if n.Not {
		op = "NOT BETWEEN"
	}
	return "(" + n.Operand.String() + " " + op + " " + n.Low.String() + " AND " + n.High.String() + ")"
}

// LikeExpr LIKE / NOT LIKE（可含ESCAPE）
type LikeExpr struct {
	NodeBase
	Operand ExprNode
	Not     bool
	Pattern ExprNode
	Escape  ExprNode // 可为nil
}

func (n *LikeExpr) String() string {
	op := "LIKE"
	if n.Not {
		op = "NOT LIKE"
	}
	s := "(" + n.Operand.String() + " " + op + " " + n.Pattern.String()
	if n.Escape != nil {
		s += " ESCAPE " + n.Escape.String()
	}
	return s + ")"
}

// IsNullExpr IS NULL / IS NOT NULL
type IsNullExpr struct {
	NodeBase
	Operand ExprNode
	Not     bool
}

func (n *IsNullExpr) String() string {
	if n.Not {
		return "(" + n.Operand.String() + " IS NOT NULL)"
	}
	return "(" + n.Operand.String() + " IS NULL)"
}

// ExistsExpr [NOT] EXISTS (子查询)
type ExistsExpr struct {
	NodeBase
	Not      bool
	Subquery *SelectStmt
}

func (n *ExistsExpr) String() string {
	if n.Not {
		return "(NOT EXISTS (SUBQUERY))"
	}
	return "(EXISTS (SUBQUERY))"
}

// SubQueryExpr 子查询表达式（标量子查询/括号内SELECT）。
// SelectParser回调不可用或解析失败时降级为仅含原文文本的节点
type SubQueryExpr struct {
	NodeBase
	Select *SelectStmt // 可为nil
}

func (n *SubQueryExpr) String() string { return "(SUBQUERY)" }

// CastExpr 类型转换表达式：CAST(expr AS type) / TRY_CAST(expr AS type)。
// 结构化建模后上层可直接访问源表达式与目标类型，无需从原文抽取
type CastExpr struct {
	NodeBase
	FuncName string   // "CAST" / "TRY_CAST"
	Expr     ExprNode // 源表达式
	TypeName string   // 目标类型名（含 schema 前缀与参数，如 "INT" / "pg_catalog.numeric(10,2)"）
}

func (n *CastExpr) String() string {
	return n.FuncName + "(" + n.Expr.String() + " AS " + n.TypeName + ")"
}

// ExtractExpr 日期字段提取表达式：EXTRACT(field FROM expr)。
// 结构化建模后上层可直接访问字段名与源表达式
type ExtractExpr struct {
	NodeBase
	Field string   // 字段名（YEAR/MONTH/DAY/HOUR/MINUTE/SECOND 等，大写）
	Expr  ExprNode // 源表达式
}

func (n *ExtractExpr) String() string {
	return "EXTRACT(" + n.Field + " FROM " + n.Expr.String() + ")"
}

// WindowFrame 窗口帧定义：ROWS/RANGE/GROUPS BETWEEN ... AND ...
type WindowFrame struct {
	Type  string // "ROWS" / "RANGE" / "GROUPS"
	Start string // 帧起点原文（如 "UNBOUNDED PRECEDING" / "1 PRECEDING"）
	End   string // 帧终点原文（如 "CURRENT ROW" / "1 FOLLOWING"），空串表示无显式终点
}

// WindowExpr 窗口函数表达式：func(...) OVER (PARTITION BY ... ORDER BY ... frame)。
// 结构化建模后上层可直接访问函数名、参数、分区键、排序键与帧定义
type WindowExpr struct {
	NodeBase
	Function    string        // 函数名（大写，如 "ROW_NUMBER" / "SUM"）
	Star        bool          // COUNT(*) OVER (...) 形态
	Distinct    bool          // COUNT(DISTINCT x) OVER (...) 形态
	Args        []ExprNode    // 函数参数
	PartitionBy []ExprNode    // PARTITION BY 键（可为空）
	OrderBy     []OrderByItem // ORDER BY 排序键（可为空）
	Frame       *WindowFrame  // 帧定义（可为 nil）
}

func (n *WindowExpr) String() string {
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
			b.WriteString(a.String())
		}
	}
	b.WriteString(") OVER (")
	if len(n.PartitionBy) > 0 {
		b.WriteString("PARTITION BY ")
		for i, p := range n.PartitionBy {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(p.String())
		}
	}
	if len(n.OrderBy) > 0 {
		if len(n.PartitionBy) > 0 {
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
	}
	if n.Frame != nil {
		if len(n.PartitionBy) > 0 || len(n.OrderBy) > 0 {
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
}

// IntervalExpr 时间间隔字面量：INTERVAL '1' DAY / INTERVAL '1-2' YEAR TO MONTH。
// 结构化建模后上层可直接访问间隔值与单位
type IntervalExpr struct {
	NodeBase
	Value   ExprNode // 间隔值（通常为 Literal）
	Unit    string   // 主单位（YEAR/MONTH/DAY/HOUR/MINUTE/SECOND 等，大写）
	EndUnit string   // TO 单位（空串表示无 TO 部分）
}

func (n *IntervalExpr) String() string {
	s := "(INTERVAL " + n.Value.String() + " " + n.Unit
	if n.EndUnit != "" {
		s += " TO " + n.EndUnit
	}
	return s + ")"
}
