package sqlstmt

// TableRef 表示表引用
//
// 除常规表名/别名外：
//   - Lateral 标记由 LATERAL 修饰的数据源（PG/MySQL/Oracle 系的 LATERAL 派生表）；
//   - Subquery 为派生表 `(SELECT ...)` 的结构化子查询树（Name 仍保留括号原文，向后兼容；
//     括号内非查询形态如 `(t1, t2)` 时为 nil，仅保留 Name 文本）
type TableRef struct {
	Schema   string      // 数据库/模式名
	Name     string      // 表名（派生表时为括号原文，以 "(" 开头）
	Alias    string      // 别名
	Lateral  bool        // 是否带 LATERAL 修饰
	Subquery *SelectStmt // 派生表的结构化子查询（非派生表或解析失败时为 nil）

	// 以下为方言语法结构标记（供能力位校验/生成消费）
	IndexHint      bool // MySQL USE/FORCE/IGNORE INDEX|KEY 索引提示
	NoLock         bool // T-SQL WITH (NOLOCK) 表提示
	Final          bool // ClickHouse FINAL
	Sample         bool // ClickHouse SAMPLE / PG、T-SQL TABLESAMPLE
	Pivot          bool // PIVOT/UNPIVOT 子句（Oracle/达梦/T-SQL）
	Flashback      bool // Oracle AS OF 闪回查询
	BacktickQuoted bool // 标识符使用反引号引用
	BracketQuoted  bool // 标识符使用方括号引用
	DoubleQuoted   bool // 标识符使用双引号引用（标准 SQL / PG / Oracle 系）

	// 以下为上述结构标记对应子句的原文，供 SQL 生成器保真回放（解析器填充）
	PivotText     string // PIVOT/UNPIVOT (...) 子句原文
	FlashbackText string // AS OF ... 闪回子句原文
	HintsText     string // 表级提示原文（FINAL/SAMPLE/TABLESAMPLE/WITH(...)/索引提示等）
}

// FullName 返回完整表名（含 schema）
func (t TableRef) FullName() string {
	if t.Schema != "" {
		return t.Schema + "." + t.Name
	}
	return t.Name
}

// Expr 表示表达式（WHERE、ON、HAVING 等）
type Expr struct {
	Text string   // 原始表达式文本
	Root ExprNode // 结构化AST（Pratt解析成功时非nil）；nil表示降级为纯文本
}

// Limit LIMIT/OFFSET
type Limit struct {
	Count  int
	Offset int
	Text   string
}

// OrderByItem ORDER BY 项
type OrderByItem struct {
	Text  string
	Desc  bool
	Nulls string // 空值排序修饰（"FIRST"/"LAST"；空串表示未显式指定）
}

// Assignment SET 赋值
type Assignment struct {
	Column string
	Value  *Expr
	Text   string
}
