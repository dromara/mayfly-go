package sqlstmt

// SelectItemKind SELECT 元素类型
type SelectItemKind int

const (
	SelectItemStar SelectItemKind = iota
	SelectItemColumn
	SelectItemExpr
	SelectItemFunction
)

// SelectItem 表示 SELECT 列表中的一个元素
//
// 既有字段（Kind/Text/Alias/TableAlias/ColumnName）保持原语义不变；
// Expr 为增量结构化投影表达式（剔除别名后的主体）：
//   - 星号项（* / t.*）与空主体：Expr 为 nil；
//   - 其余项：Expr 非 nil，Text 保存主体原文，Root 为表达式 AST
//     （解析失败/未完整消费时 Root 为 nil，降级为纯文本语义）
type SelectItem struct {
	Kind       SelectItemKind
	Text       string // 原始文本
	Alias      string
	TableAlias string // 对于 t.* 或 t.col，这是表别名
	ColumnName string // 对于列引用
	// Expr 投影表达式结构化表示（星号项为 nil）；Root 可含 ColumnRef/FuncCall/WindowExpr/CastExpr 等
	Expr *Expr
}

// IsStar 判断是否为 *
func (s SelectItem) IsStar() bool {
	return s.Kind == SelectItemStar
}

// JoinKind JOIN 类型
type JoinKind int

const (
	JoinKindInner JoinKind = iota
	JoinKindLeft
	JoinKindRight
	JoinKindFull
	JoinKindCross
	JoinKindNatural
)

// JoinClause JOIN 子句
type JoinClause struct {
	Kind  JoinKind
	Table TableRef
	On    *Expr
	Text  string
	// Global 标记 ClickHouse GLOBAL JOIN 修饰
	Global bool
	// Using JOIN ... USING (col...) 的同名列清单（无 ON 表达式时非空）
	Using []string
	// Feature 连接形态的方言能力位键（如 CROSS/OUTER APPLY、STRAIGHT_JOIN）；空串为普通 JOIN。
	// 公共层只把它当不透明键交给能力校验，不枚举方言形态（开闭原则）
	Feature string
}

// HierarchicClause 层次查询子句（Oracle/达梦 START WITH / CONNECT BY）
type HierarchicClause struct {
	StartWith string // START WITH 条件原文（可为空）
	ConnectBy string // CONNECT BY 条件原文（可为空）
	NoCycle   bool   // CONNECT BY NOCYCLE
	Text      string // 层次子句整体原文
}

// UnionClause 集合操作子句（UNION/INTERSECT/EXCEPT/MINUS）
type UnionClause struct {
	Select *SelectStmt
	Op     string // 集合操作符：UNION/INTERSECT/EXCEPT/MINUS
	All    bool
	Text   string
	// Grouped 操作数被括号包裹（(SELECT ...) UNION ...），生成时必须保留括号以保持子句归属
	Grouped bool
}

// SelectStmt SELECT 语句（含 UNION、子查询等）
type SelectStmt struct {
	Base
	Distinct bool
	Items    []SelectItem
	From     []TableRef
	Joins    []JoinClause
	Where    *Expr
	GroupBy  []string
	Having   *Expr
	OrderBy  []OrderByItem
	// OrderByText ORDER BY 子句原文（从 ORDER 到最后一个排序项）。
	// 改写器需要在不改变排序语义的前提下把子句原样移出/回放时使用。
	OrderByText string
	Limit       *Limit
	Unions      []UnionClause
	// Into 标记 SELECT ... INTO（mssql/pg 建表、mysql INTO OUTFILE/DUMPFILE、变量赋值）：
	// 它写出数据或文件，不是纯读。解析器消费 INTO 目标但不建模，仅置此标志供 Classify 判为写。
	Into bool
	// WriteType 语句内嵌写入类型：如 SELECT 中嵌套的数据修改型 CTE（WITH x AS (DELETE ...)
	// SELECT ...）或集合操作分支内的写 CTE。非空时 Classify 优先按该写类型分类。
	WriteType StmtType
	// Prewhere ClickHouse PREWHERE 前置过滤表达式（仅 Prewhere 时与 Where 指向同一节点；
	// 同时存在 WHERE 时 Where.Text 仍为合并文本，保持既有消费语义）
	Prewhere *Expr
	// Settings ClickHouse 查询级 SETTINGS 子句原文（非空表示存在）
	Settings string
	// ArrayJoin 是否使用 ClickHouse ARRAY JOIN；ArrayJoinText 保存该子句原文（可多段）
	ArrayJoin     bool
	ArrayJoinText string
	// DistinctOn PostgreSQL DISTINCT ON (...) 的表达式列表原文（非空表示 DISTINCT ON 形态）
	DistinctOn string
	// Parenthesized 该查询项在集合操作左侧以括号包裹（(SELECT ...) UNION ...），生成时需保留括号
	Parenthesized bool
	// LeftOrderBy / LeftOrderByText / LeftLimit / LeftSettings：括号包裹的首个查询操作数
	// 在存在集合操作时自带的尾部子句（属于该操作数而非整个集合结果）。
	// 无集合操作时这些字段为空，尾部子句仍在 OrderBy/OrderByText/Limit/Settings 中。
	LeftOrderBy     []OrderByItem
	LeftOrderByText string
	LeftLimit       *Limit
	LeftSettings    string
	// IntoText SELECT INTO 子句原文（消费并保留供生成器回放）
	IntoText string
	// Hierarchic Oracle/达梦层次查询子句（非 nil 表示存在 START WITH / CONNECT BY）
	Hierarchic *HierarchicClause
	// Model Oracle MODEL 子句出现标记；ModelText 为 MODEL 子句原文
	Model     bool
	ModelText string
	// WindowText 命名窗口定义子句原文（WINDOW w AS (...)），生成时回放
	WindowText string
	// LockText 行锁子句原文（FOR UPDATE / FOR SHARE / LOCK IN SHARE MODE 及其修饰），生成时回放
	LockText string
}

func (*SelectStmt) StmtKind() Kind { return KindSelect }
