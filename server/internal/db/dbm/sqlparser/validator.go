package sqlparser

import (
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// Validator 语句校验器接口：对已解析的 AST 做轻量级语义/性能/方言能力校验。
// 设计对齐 Apache Calcite 的校验层理念，但采用「规则链」模式而非重量级类型推断，
// 保持解析器的容错优势的同时提供诊断能力
type Validator interface {
	// Validate 对语句做校验，返回警告列表（空列表表示无问题）
	Validate(stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) []ParseWarning
}

// ValidatorChain 校验器链：按注册顺序执行多个校验器，合并警告结果。
// 新增规则只需实现 Validator 接口并注册进链中，无需改动既有校验器（开闭原则）
type ValidatorChain struct {
	validators []Validator
}

// NewValidatorChain 创建默认校验器链（性能风险 + 方言能力校验）
func NewValidatorChain() *ValidatorChain {
	return &ValidatorChain{
		validators: []Validator{
			&SelectStarValidator{},
			&DialectCapabilityValidator{},
		},
	}
}

// Validate 执行所有校验器并合并结果
func (c *ValidatorChain) Validate(stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) []ParseWarning {
	var warnings []ParseWarning
	for _, v := range c.validators {
		warnings = append(warnings, v.Validate(stmt, cfg)...)
	}
	return warnings
}

// ParseWithWarnings 解析 SQL 并收集诊断警告：不阻断解析，提供 IDE/CI 诊断能力。
// splitter 为 nil 时退化为使用标准 SQL 词法配置做词法级校验（不 panic）
func ParseWithWarnings(parser SQLParser, splitter SQLSplitter, sql string) *ParseResult {
	result := &ParseResult{}
	if parser == nil {
		result.Err = fmt.Errorf("sqlparser: nil parser")
		return result
	}

	stmt, err := parser.Parse(sql)
	result.Stmt = stmt
	result.Err = err
	if err != nil {
		return result
	}

	cfg := tokenizer.StdConfig
	if splitter != nil {
		cfg = splitter.Config()
	}

	// 词法级括号配对校验（不依赖 splitter，使用上面确定的 cfg）
	result.Warnings = append(result.Warnings, checkParenBalance(sql, cfg)...)

	// AST 级校验
	if stmt != nil {
		chain := NewValidatorChain()
		result.Warnings = append(result.Warnings, chain.Validate(stmt, cfg)...)
	}

	return result
}

// checkParenBalance 词法级别括号配对校验（行/列取 token.Pos 换算，1-based）
func checkParenBalance(sql string, cfg tokenizer.DialectConfig) []ParseWarning {
	tok := tokenizer.New(sql, cfg)
	var warnings []ParseWarning
	var stack []tokenizer.Token

	addWarning := func(t tokenizer.Token, msg string) {
		line, col := lineColumnAt(sql, t.Pos)
		warnings = append(warnings, ParseWarning{
			Line:     line,
			Column:   col,
			Message:  msg,
			Kind:     WarningUnmatchedParen,
			Severity: SeverityError,
		})
	}

	for _, t := range tok.Tokens {
		if t.IsEOF() {
			break
		}
		switch t.Value {
		case "(", "[", "{":
			stack = append(stack, t)
		case ")":
			if len(stack) == 0 || stack[len(stack)-1].Value != "(" {
				addWarning(t, "unmatched closing parenthesis ')'")
			} else {
				stack = stack[:len(stack)-1]
			}
		case "]":
			if len(stack) == 0 || stack[len(stack)-1].Value != "[" {
				addWarning(t, "unmatched closing bracket ']'")
			} else {
				stack = stack[:len(stack)-1]
			}
		case "}":
			if len(stack) == 0 || stack[len(stack)-1].Value != "{" {
				addWarning(t, "unmatched closing brace '}'")
			} else {
				stack = stack[:len(stack)-1]
			}
		}
	}
	for _, t := range stack {
		addWarning(t, "unmatched opening '"+t.Value+"'")
	}
	return warnings
}

// lineColumnAt 根据字节偏移计算 1-based 行列位置
func lineColumnAt(sql string, pos int) (int, int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(sql) {
		pos = len(sql)
	}
	line, col := 1, 1
	for i := 0; i < pos; i++ {
		if sql[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// SelectStarValidator SELECT * 性能风险校验器（含 UNION 分支、结构化可达子查询，
// 以及 WITH 的 CTE 与主查询结构化部分）
type SelectStarValidator struct{}

func (v *SelectStarValidator) Validate(stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) []ParseWarning {
	var roots []*sqlstmt.SelectStmt
	switch s := stmt.(type) {
	case *sqlstmt.SelectStmt:
		roots = append(roots, s)
	case *sqlstmt.WithStmt:
		roots = append(roots, s.Queries...)
	default:
		return nil
	}
	var warnings []ParseWarning
	for _, sel := range roots {
		if sel == nil {
			continue
		}
		WalkSelects(sel, func(s *sqlstmt.SelectStmt) {
			for _, item := range s.Items {
				if item.Kind == sqlstmt.SelectItemStar {
					warnings = append(warnings, ParseWarning{
						Message:  "SELECT * is not recommended: explicitly list columns for better performance and maintainability",
						Kind:     WarningPerformance,
						Severity: SeverityWarning,
					})
					break
				}
			}
		})
	}
	return warnings
}

// DialectCapabilityValidator 方言能力校验器：检测 AST 中使用了未由 cfg 声明支持的能力位特性。
// 完全数据驱动：仅按 cfg.Supports(featureKey) 查询；能力键为语义化常量（见 tokenizer/capabilities.go）
// 或方言自定义键，公共层不维护方言/语法形态的封闭枚举（开闭原则）。
// 同一能力键在一条语句内只告警一次（Info 级别，不阻断解析）。
type DialectCapabilityValidator struct{}

func (v *DialectCapabilityValidator) Validate(stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) []ParseWarning {
	supports := cfg.Supports
	warned := map[string]bool{}
	var warnings []ParseWarning
	warn := func(feature, msg string) {
		if warned[feature] {
			return
		}
		warned[feature] = true
		warnings = append(warnings, ParseWarning{
			Message:  msg,
			Kind:     WarningDialectCapability,
			Severity: SeverityInfo,
		})
	}
	require := func(feature, msg string) {
		if !supports(feature) {
			warn(feature, msg)
		}
	}

	checkExpr := func(node sqlstmt.ExprNode) {
		if node == nil {
			return
		}
		WalkExpr(node, func(n sqlstmt.ExprNode) bool {
			switch x := n.(type) {
			case *sqlstmt.WindowExpr:
				require(tokenizer.FeatureWindowFunctions, "window functions are not declared supported by this dialect")
			case *sqlstmt.BinaryExpr:
				switch x.Op {
				case "->", "->>", "#>", "#>>", "@>", "<@":
					require(tokenizer.FeatureJSONOperators, "JSON operators are not declared supported by this dialect")
				}
			case *sqlstmt.RawExpr:
				if x.Kind == sqlstmt.RawExprArray {
					require(tokenizer.FeatureArrayOperators, "array predicates (ANY/ALL/SOME) are not declared supported by this dialect")
				}
				if x.Kind == sqlstmt.RawExprWindow {
					require(tokenizer.FeatureWindowFunctions, "window functions are not declared supported by this dialect")
				}
			case *sqlstmt.ColumnRef:
				for _, p := range x.Parts {
					if strings.EqualFold(strings.Trim(p, "`\"[]"), "ROWNUM") {
						require(tokenizer.FeatureRowNumPagination, "ROWNUM pagination is not declared supported by this dialect")
					}
					if strings.HasPrefix(p, "`") {
						require(tokenizer.FeatureBacktickQuote, "backtick-quoted identifiers are not declared supported by this dialect")
					}
					if strings.HasPrefix(p, "[") {
						require(tokenizer.FeatureBracketQuote, "bracket-quoted identifiers are not declared supported by this dialect")
					}
				}
			}
			return true
		})
	}
	checkExprField := func(e *sqlstmt.Expr) {
		if e != nil {
			checkExpr(e.Root)
		}
	}
	checkLimit := func(lim *sqlstmt.Limit) {
		if lim == nil {
			return
		}
		up := strings.ToUpper(strings.TrimSpace(lim.Text))
		if strings.HasPrefix(up, "TOP ") {
			require(tokenizer.FeatureTopClause, "TOP clause is not declared supported by this dialect")
		}
		// OFFSET n ROWS FETCH NEXT m ROWS ONLY 形态中 FETCH 不在首部
		if strings.Contains(up, "FETCH ") {
			require(tokenizer.FeatureFetchFirst, "FETCH FIRST/NEXT clause is not declared supported by this dialect")
		}
	}
	checkTable := func(ref sqlstmt.TableRef) {
		if ref.Lateral {
			require(tokenizer.FeatureLateralJoin, "LATERAL data source is not declared supported by this dialect")
		}
		if ref.IndexHint {
			require(tokenizer.FeatureIndexHints, "index hints are not declared supported by this dialect")
		}
		if ref.NoLock {
			require(tokenizer.FeatureNoLockHint, "WITH (NOLOCK) table hint is not declared supported by this dialect")
		}
		if ref.Final {
			require(tokenizer.FeatureFinalClause, "FINAL modifier is not declared supported by this dialect")
		}
		if ref.Sample {
			require(tokenizer.FeatureSampleClause, "SAMPLE clause is not declared supported by this dialect")
		}
		if ref.Pivot {
			require(tokenizer.FeaturePivotClause, "PIVOT/UNPIVOT clause is not declared supported by this dialect")
		}
		if ref.Flashback {
			require(tokenizer.FeatureFlashbackQuery, "flashback query is not declared supported by this dialect")
		}
		if ref.BacktickQuoted {
			require(tokenizer.FeatureBacktickQuote, "backtick-quoted identifiers are not declared supported by this dialect")
		}
		if ref.BracketQuoted {
			require(tokenizer.FeatureBracketQuote, "bracket-quoted identifiers are not declared supported by this dialect")
		}
	}
	checkOutput := func(text string) {
		if text != "" {
			require(tokenizer.FeatureOutputClause, "OUTPUT clause is not declared supported by this dialect")
		}
	}

	validateSelect := func(root *sqlstmt.SelectStmt) {
		WalkSelects(root, func(sel *sqlstmt.SelectStmt) {
			checkExprField(sel.Prewhere)
			checkExprField(sel.Where)
			checkExprField(sel.Having)
			if sel.Prewhere != nil {
				require(tokenizer.FeaturePrewhereClause, "PREWHERE clause is not declared supported by this dialect")
			}
			if sel.Settings != "" {
				require(tokenizer.FeatureSettingsClause, "SETTINGS clause is not declared supported by this dialect")
			}
			if sel.ArrayJoin {
				require(tokenizer.FeatureArrayJoin, "ARRAY JOIN clause is not declared supported by this dialect")
			}
			if sel.DistinctOn != "" {
				require(tokenizer.FeatureDistinctOn, "DISTINCT ON is not declared supported by this dialect")
			}
			if sel.Hierarchic != nil {
				require(tokenizer.FeatureHierarchicQuery, "hierarchical query (START WITH/CONNECT BY) is not declared supported by this dialect")
			}
			if sel.Model {
				require(tokenizer.FeatureModelClause, "MODEL clause is not declared supported by this dialect")
			}
			for _, it := range sel.Items {
				checkExprField(it.Expr)
			}
			for _, f := range sel.From {
				checkTable(f)
			}
			for _, j := range sel.Joins {
				checkExprField(j.On)
				checkTable(j.Table)
				if j.Feature != "" {
					require(j.Feature, fmt.Sprintf("join feature %q is not declared supported by this dialect", j.Feature))
				}
				if j.Global {
					require(tokenizer.FeatureGlobalJoin, "GLOBAL JOIN is not declared supported by this dialect")
				}
			}
			checkLimit(sel.Limit)
		})
	}

	switch s := stmt.(type) {
	case *sqlstmt.SelectStmt:
		validateSelect(s)
	case *sqlstmt.WithStmt:
		if s.Recursive {
			require(tokenizer.FeatureRecursiveCTE, "WITH RECURSIVE is not declared supported by this dialect")
		}
		// CTE 与主查询的结构化部分同样纳入能力校验（与主语句共享同一 warned 去重集）
		for _, q := range s.Queries {
			if q != nil {
				validateSelect(q)
			}
		}
	case *sqlstmt.InsertStmt:
		if s.HasReturning {
			require(tokenizer.FeatureReturning, "RETURNING clause is not declared supported by this dialect")
		}
		if s.Conflict != nil {
			require(s.Conflict.Feature, fmt.Sprintf("conflict clause %q is not declared supported by this dialect", s.Conflict.Feature))
		}
		checkOutput(s.OutputClause)
	case *sqlstmt.UpdateStmt:
		if s.HasReturning {
			require(tokenizer.FeatureReturning, "RETURNING clause is not declared supported by this dialect")
		}
		checkOutput(s.OutputClause)
		checkExprField(s.Where)
		checkLimit(s.Limit)
		for _, t := range s.Tables {
			checkTable(t)
		}
	case *sqlstmt.DeleteStmt:
		if s.HasReturning {
			require(tokenizer.FeatureReturning, "RETURNING clause is not declared supported by this dialect")
		}
		checkOutput(s.OutputClause)
		checkExprField(s.Where)
		checkLimit(s.Limit)
		for _, t := range s.Tables {
			checkTable(t)
		}
	case *sqlstmt.MergeStmt:
		if s.HasOutput {
			require(tokenizer.FeatureOutputClause, "OUTPUT clause is not declared supported by this dialect")
		}
	}
	return warnings
}

// WalkExpr 遍历表达式树中的所有节点，供校验器/分析器使用。
// 注意：不递归进入子查询节点（SubQueryExpr/ExistsExpr/InExpr.Subquery），
// 子查询内部表与表达式通过 WalkSelects 单独遍历
func WalkExpr(node sqlstmt.ExprNode, fn func(sqlstmt.ExprNode) bool) {
	if node == nil {
		return
	}
	if !fn(node) {
		return
	}
	switch n := node.(type) {
	case *sqlstmt.BinaryExpr:
		WalkExpr(n.Left, fn)
		WalkExpr(n.Right, fn)
	case *sqlstmt.UnaryExpr:
		WalkExpr(n.Operand, fn)
	case *sqlstmt.ParenExpr:
		WalkExpr(n.Inner, fn)
	case *sqlstmt.FuncCall:
		for _, arg := range n.Args {
			WalkExpr(arg, fn)
		}
	case *sqlstmt.CastExpr:
		WalkExpr(n.Expr, fn)
	case *sqlstmt.ExtractExpr:
		WalkExpr(n.Expr, fn)
	case *sqlstmt.WindowExpr:
		for _, arg := range n.Args {
			WalkExpr(arg, fn)
		}
		for _, p := range n.PartitionBy {
			WalkExpr(p, fn)
		}
	case *sqlstmt.InExpr:
		WalkExpr(n.Operand, fn)
		for _, e := range n.List {
			WalkExpr(e, fn)
		}
	case *sqlstmt.BetweenExpr:
		WalkExpr(n.Operand, fn)
		WalkExpr(n.Low, fn)
		WalkExpr(n.High, fn)
	case *sqlstmt.LikeExpr:
		WalkExpr(n.Operand, fn)
		WalkExpr(n.Pattern, fn)
		if n.Escape != nil {
			WalkExpr(n.Escape, fn)
		}
	case *sqlstmt.IsNullExpr:
		WalkExpr(n.Operand, fn)
	case *sqlstmt.CaseExpr:
		WalkExpr(n.Operand, fn)
		for _, w := range n.Whens {
			WalkExpr(w.When, fn)
			WalkExpr(w.Then, fn)
		}
		WalkExpr(n.ElseExpr, fn)
	case *sqlstmt.IntervalExpr:
		WalkExpr(n.Value, fn)
	case *sqlstmt.SubQueryExpr:
		// 子查询不递归进入（由 WalkSelects 处理）
	case *sqlstmt.ExistsExpr:
		// 子查询不递归进入
	case *sqlstmt.RawExpr:
		// 降级节点无子节点
	case *sqlstmt.Literal:
		// 叶子节点
	case *sqlstmt.ColumnRef:
		// 叶子节点
	}
}

// walkExprSubSelects 遍历表达式树中直接持有的子查询（不进入子查询内部）
func walkExprSubSelects(node sqlstmt.ExprNode, fn func(*sqlstmt.SelectStmt)) {
	WalkExpr(node, func(n sqlstmt.ExprNode) bool {
		switch x := n.(type) {
		case *sqlstmt.SubQueryExpr:
			if x.Select != nil {
				fn(x.Select)
			}
		case *sqlstmt.ExistsExpr:
			if x.Subquery != nil {
				fn(x.Subquery)
			}
		case *sqlstmt.InExpr:
			if x.Subquery != nil {
				fn(x.Subquery)
			}
		}
		return true
	})
}

// WalkSelects 遍历 SELECT 语句中所有结构化可达的 SELECT 节点：
// 含 UNION/INTERSECT/EXCEPT 分支、派生表（TableRef.Subquery，含多层嵌套）、
// 投影表达式（SelectItem.Expr）与 WHERE/HAVING/JOIN ON 表达式中的子查询，递归展开。
func WalkSelects(sel *sqlstmt.SelectStmt, fn func(*sqlstmt.SelectStmt)) {
	if sel == nil {
		return
	}
	fn(sel)
	var sub []*sqlstmt.SelectStmt
	addSub := func(s *sqlstmt.SelectStmt) {
		if s != nil {
			sub = append(sub, s)
		}
	}
	visitExpr := func(e *sqlstmt.Expr) {
		if e == nil || e.Root == nil {
			return
		}
		walkExprSubSelects(e.Root, addSub)
	}
	for _, it := range sel.Items {
		visitExpr(it.Expr)
	}
	for _, f := range sel.From {
		addSub(f.Subquery)
	}
	visitExpr(sel.Where)
	visitExpr(sel.Having)
	for _, j := range sel.Joins {
		visitExpr(j.On)
		addSub(j.Table.Subquery)
	}
	for _, u := range sel.Unions {
		addSub(u.Select)
	}
	for _, s := range sub {
		WalkSelects(s, fn)
	}
}

// CollectColumns 收集表达式中所有列引用（去限定符后的裸列名）
func CollectColumns(node sqlstmt.ExprNode) []string {
	var cols []string
	seen := make(map[string]bool)
	WalkExpr(node, func(n sqlstmt.ExprNode) bool {
		if col, ok := n.(*sqlstmt.ColumnRef); ok {
			name := col.Name()
			if name != "" && !seen[name] {
				seen[name] = true
				cols = append(cols, name)
			}
		}
		return true
	})
	return cols
}

// CollectTables 收集 SELECT 语句中所有源表名（含 UNION 分支、派生表内部、投影与条件中的
// 子查询，递归展开），去重并保持出现顺序。派生表外层括号项以 "(" 开头不计作表名
func CollectTables(sel *sqlstmt.SelectStmt) []string {
	var tables []string
	seen := make(map[string]bool)
	WalkSelects(sel, func(s *sqlstmt.SelectStmt) {
		add := func(name string) {
			name = strings.TrimSpace(name)
			if name == "" || strings.HasPrefix(name, "(") || seen[name] {
				return
			}
			seen[name] = true
			tables = append(tables, name)
		}
		for _, t := range s.From {
			add(t.Name)
		}
		for _, j := range s.Joins {
			add(j.Table.Name)
		}
	})
	return tables
}
