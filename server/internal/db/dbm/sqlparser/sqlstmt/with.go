package sqlstmt

// WithStmt WITH 语句
type WithStmt struct {
	Base
	// MainType WITH 主语句或数据修改型 CTE 解析出的实际语句类型（Select/Insert/Update/Delete）。
	// 由 base 解析器 ParseWithStmt 扫描回填，供 sqlparser.Classify 判定「WITH 开头但实为写」的语句
	// （如 `WITH c AS (SELECT..) DELETE FROM t` 或 `WITH c AS (DELETE..) SELECT`）。
	// 空表示未解析（手工构造等），Classify 兜底按查询，与历史一致。
	// StmtKind 仍返回 KindWith（结构类别），MainType 只表达主语句语义，两者正交。
	MainType StmtType
	// Recursive 标记 WITH RECURSIVE（递归 CTE），供方言能力校验与层数分析使用
	Recursive bool
	// Queries 结构化查询部分：CTE 中的 SELECT 主体与主语句为查询时的 AST（解析器尽力填充，
	// 纯文本兜底时可为空）。供能力校验/分析递归检查；数据修改型 CTE 仍由 MainType 判定
	Queries []*SelectStmt
}

func (*WithStmt) StmtKind() Kind { return KindWith }
