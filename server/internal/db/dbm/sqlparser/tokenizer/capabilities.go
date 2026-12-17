package tokenizer

// 方言能力位标识：语义化特性键（不是方言名）。
//
// 设计约定（开闭原则）：
//   - 公共解析骨架/校验器/生成器只按 Supports(feature) 查询能力，不内置任何形态的封闭枚举；
//   - 方言在自身 config.go 的 DialectConfig.Capabilities 中声明所支持的特性键；
//   - 新增一种方言语法特性只需在方言包中声明键字符串并在 Capabilities 登记，
//     公共类型与公共分支零修改；新增能力位也不需要改动任何结构体字段。
//
// 现有键集中登记于此，便于跨方言共享语义与拼写字面量；未被公共层直接消费的新特性
// 可以使用方言包内自定义的键（Supports 对任意字符串键有效）。
const (
	// 表达式
	FeatureWindowFunctions = "expr.window_functions" // 窗口函数（WindowExpr）
	FeatureJSONOperators   = "expr.json_operators"   // JSON 运算符 -> ->> #> #>> @> <@
	FeatureArrayOperators  = "expr.array_operators"  // 数组谓词 ANY/ALL/SOME

	// SELECT 子句
	FeatureDistinctOn      = "select.distinct_on" // DISTINCT ON (...)
	FeaturePrewhereClause  = "select.prewhere"    // PREWHERE
	FeatureSettingsClause  = "select.settings"    // SETTINGS
	FeatureArrayJoin       = "select.array_join"  // ARRAY JOIN
	FeatureModelClause     = "select.model"       // MODEL
	FeatureHierarchicQuery = "select.hierarchic"  // START WITH / CONNECT BY

	// 表引用 / JOIN
	FeatureLateralJoin    = "join.lateral"       // LATERAL
	FeatureCrossApply     = "join.cross_apply"   // CROSS/OUTER APPLY
	FeatureStraightJoin   = "join.straight_join" // STRAIGHT_JOIN
	FeatureGlobalJoin     = "join.global"        // GLOBAL JOIN
	FeatureIndexHints     = "table.index_hints"  // USE/FORCE/IGNORE INDEX
	FeatureNoLockHint     = "table.nolock_hint"  // WITH (NOLOCK)
	FeatureFinalClause    = "table.final"        // FINAL
	FeatureSampleClause   = "table.sample"       // SAMPLE
	FeaturePivotClause    = "table.pivot"        // PIVOT/UNPIVOT
	FeatureFlashbackQuery = "table.flashback"    // AS OF 闪回

	// CTE / 行限制 / 分页
	FeatureRecursiveCTE     = "cte.recursive"     // WITH RECURSIVE
	FeatureTopClause        = "limit.top"         // TOP n
	FeatureFetchFirst       = "limit.fetch_first" // FETCH FIRST/NEXT
	FeatureRowNumPagination = "pagination.rownum" // ROWNUM 分页

	// DML 返回/输出
	FeatureReturning    = "dml.returning"     // RETURNING
	FeatureOutputClause = "dml.output_clause" // OUTPUT

	// INSERT 冲突处理风格（通用描述见 sqlstmt.ConflictClause：Feature 存此处键）
	FeatureInsertOnConflict     = "insert.conflict.on_conflict"      // ON CONFLICT
	FeatureInsertOnDuplicateKey = "insert.conflict.on_duplicate_key" // ON DUPLICATE KEY UPDATE
	FeatureInsertOr             = "insert.conflict.insert_or"        // INSERT OR <动作>
	FeatureInsertReplaceInto    = "insert.conflict.replace_into"     // REPLACE INTO
	FeatureInsertInsertIgnore   = "insert.conflict.insert_ignore"    // INSERT IGNORE

	// 标识符引用风格
	FeatureBacktickQuote = "ident.backtick_quote" // 反引号
	FeatureBracketQuote  = "ident.bracket_quote"  // 方括号

	// SQLite 风格语法
	FeatureAutoincrement = "ddl.autoincrement"
	FeatureWithoutRowid  = "ddl.without_rowid"
	FeaturePragma        = "sql.pragma"
)

// NewCapabilities 构造能力位集合（语法糖）：传入方言支持的 Feature 常量集合。
// 空集合返回 nil，Supports 对 nil map 查询返回 false。
func NewCapabilities(features ...string) map[string]bool {
	if len(features) == 0 {
		return nil
	}
	set := make(map[string]bool, len(features))
	for _, f := range features {
		set[f] = true
	}
	return set
}
