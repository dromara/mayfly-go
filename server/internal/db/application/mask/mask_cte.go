package mask

import (
	"strings"

	"mayfly-go/pkg/utils/collx"

	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	masksvc "mayfly-go/internal/db/domain/mask"
)

// buildStmtLineage 统一处理 SELECT 与 WITH。WITH 的 AST 只保留语句边界，这里按词法 token 提取 CTE 定义和主查询，
// 再复用 SELECT 血缘逻辑，避免 WITH 查询退化成只按结果列名匹配而泄露表级标签保护的列。
func buildStmtLineage(stmt sqlstmt.Stmt, resultKeys []string, plan *masksvc.Plan, dbCode, database string, parser sqlparser.SQLParser, config tokenizer.DialectConfig, depth int, ctes map[string]*queryLineage, viewResolver *maskViewResolver) *queryLineage {
	if stmt == nil || depth > maxMaskLineageDepth {
		return nil
	}
	switch current := stmt.(type) {
	case *sqlstmt.SelectStmt:
		lin := mergeUnionLineages(current, resultKeys, plan, dbCode, database, parser, config, depth, ctes, viewResolver)
		applyDerivedOutputRefs(lin, resultKeys)
		return lin
	case *sqlstmt.WithStmt:
		mainSQL, scope, ok := parseCteScope(current.Text, parser, config, depth, viewResolver)
		if !ok {
			return nil
		}
		mainStmt, err := parser.Parse(mainSQL)
		if err != nil {
			return nil
		}
		return buildStmtLineage(mainStmt, resultKeys, plan, dbCode, database, parser, config, depth+1, scope, viewResolver)
	default:
		return nil
	}
}

// parseCteScope 按顺序解析 CTE，后续 CTE 可以引用前序 CTE；递归 CTE 先放占位，防止自引用解析失败。
func parseCteScope(sql string, parser sqlparser.SQLParser, config tokenizer.DialectConfig, depth int, viewResolver *maskViewResolver) (string, map[string]*queryLineage, bool) {
	tokens := tokenizer.New(sql, config).Tokens
	if len(tokens) == 0 || !tokens[0].IsKeyword("WITH") {
		return "", nil, false
	}
	ctes := make(map[string]*queryLineage)
	i := 1
	recursive := false
	if i < len(tokens) && strings.EqualFold(tokens[i].Value, "RECURSIVE") {
		recursive = true
		i++
	}
	for i < len(tokens) {
		name := unquoteMaskIdentifier(tokens[i].Value)
		if name == "" {
			return "", nil, false
		}
		i++
		var columns []string
		if i < len(tokens) && tokens[i].Value == "(" {
			close := matchingMaskParen(tokens, i)
			if close < 0 {
				return "", nil, false
			}
			columns = cteColumnNames(tokens[i+1 : close])
			i = close + 1
		}
		if i >= len(tokens) || !tokens[i].IsKeyword("AS") {
			return "", nil, false
		}
		i++
		if i+1 < len(tokens) && strings.EqualFold(tokens[i].Value, "NOT") && strings.EqualFold(tokens[i+1].Value, "MATERIALIZED") {
			i += 2
		} else if i < len(tokens) && strings.EqualFold(tokens[i].Value, "MATERIALIZED") {
			i++
		}
		if i >= len(tokens) || tokens[i].Value != "(" {
			return "", nil, false
		}
		close := matchingMaskParen(tokens, i)
		if close < 0 {
			return "", nil, false
		}
		body := sql[tokens[i].End:tokens[close].Pos]
		placeholder := &queryLineage{unknown: true}
		ctes[strings.ToLower(name)] = placeholder
		bodyStmt, err := parser.Parse(body)
		if err == nil {
			// 只有解析成功且 body 确实引用自身时，才允许递归占位抑制自引用未知；
			// body 解析失败或普通 CTE 必须继续传播 unknown，不能凭全局 RECURSIVE 关键字放行。
			placeholder.recursive = recursive && stmtReferencesTable(bodyStmt, name)
			if lineage := buildStmtLineage(bodyStmt, nil, nil, "", "", parser, config, depth+1, ctes, viewResolver); lineage != nil {
				renameCteOutputs(lineage, columns)
				ctes[strings.ToLower(name)] = lineage
			}
		}
		i = close + 1
		if i < len(tokens) && tokens[i].Value == "," {
			i++
			continue
		}
		break
	}
	if i >= len(tokens) || tokens[i].IsEOF() {
		return "", nil, false
	}
	return strings.TrimSpace(sql[tokens[i].Pos:]), ctes, true
}

func matchingMaskParen(tokens []tokenizer.Token, open int) int {
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch tokens[i].Value {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func cteColumnNames(tokens []tokenizer.Token) []string {
	columns := make([]string, 0)
	depth := 0
	for _, tok := range tokens {
		switch tok.Value {
		case "(":
			depth++
		case ")":
			depth--
		case ",":
			if depth == 0 {
				continue
			}
		default:
			if depth == 0 {
				if name := unquoteMaskIdentifier(tok.Value); name != "" {
					columns = append(columns, name)
				}
			}
		}
	}
	return columns
}

func unquoteMaskIdentifier(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		switch {
		case value[0] == '`' && value[len(value)-1] == '`':
			value = value[1 : len(value)-1]
		case value[0] == '"' && value[len(value)-1] == '"':
			value = value[1 : len(value)-1]
		case value[0] == '[' && value[len(value)-1] == ']':
			value = value[1 : len(value)-1]
		}
	}
	return strings.ReplaceAll(value, "''", "'")
}

func stmtReferencesTable(stmt sqlstmt.Stmt, name string) bool {
	switch current := stmt.(type) {
	case *sqlstmt.SelectStmt:
		for _, ref := range current.From {
			if tableRefReferences(ref, name) {
				return true
			}
		}
		for _, join := range current.Joins {
			if tableRefReferences(join.Table, name) {
				return true
			}
		}
		for _, union := range current.Unions {
			if union.Select != nil && stmtReferencesTable(union.Select, name) {
				return true
			}
		}
	}
	return false
}

func tableRefReferences(ref sqlstmt.TableRef, name string) bool {
	return !strings.Contains(ref.Name, "(") && strings.EqualFold(stripTableName(ref.Name), name)
}

func normalizeExprRefs(refs map[string]exprColRef) map[string]exprColRef {
	normalized := make(map[string]exprColRef, len(refs))
	for key, ref := range refs {
		normalized[strings.ToLower(key)] = ref
	}
	return normalized
}

// flattenExprRefAlternatives 展开完整依赖树，避免多层 UNION 只检查一层 alternatives。
func flattenExprRefAlternatives(ref exprColRef) []exprColRef {
	return flattenExprRefAlternativesAtDepth(ref, 0)
}

func flattenExprRefAlternativesAtDepth(ref exprColRef, depth int) []exprColRef {
	if depth > maxMaskLineageDepth {
		return []exprColRef{{forceFull: true}}
	}
	result := []exprColRef{ref}
	for _, alternative := range ref.alternatives {
		result = append(result, flattenExprRefAlternativesAtDepth(alternative, depth+1)...)
	}
	return result
}

func exprRefsEqual(a, b exprColRef) bool {
	if a.colName != b.colName || a.table != b.table || a.locked != b.locked || a.forceFull != b.forceFull {
		return false
	}
	left := flattenExprRefAlternatives(a)[1:]
	right := flattenExprRefAlternatives(b)[1:]
	if len(left) != len(right) {
		return false
	}
	used := make([]bool, len(right))
	for _, candidate := range left {
		found := false
		for i, other := range right {
			if used[i] || candidate.colName != other.colName || candidate.table != other.table || candidate.locked != other.locked || candidate.forceFull != other.forceFull {
				continue
			}
			used[i] = true
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}

func renameCteOutputs(lineage *queryLineage, columns []string) {
	if lineage == nil || len(columns) == 0 {
		return
	}
	if len(columns) != len(lineage.outputColumns) {
		// SELECT * + CTE 列清单等无法知道源列顺序的形态，按输出列名保守完整遮盖。
		table := ""
		if len(lineage.tables) == 1 {
			table = lineage.tables[0]
		}
		lineage.refs = make(map[string]exprColRef, len(columns))
		for _, column := range columns {
			lineage.refs[strings.ToLower(column)] = exprColRef{colName: column, table: table, locked: true, forceFull: true}
		}
		lineage.outputColumns = append([]string(nil), columns...)
		return
	}
	refs := normalizeExprRefs(lineage.refs)
	renamed := make(map[string]exprColRef, len(columns))
	for i, oldName := range lineage.outputColumns {
		if ref, ok := refs[strings.ToLower(oldName)]; ok {
			renamed[strings.ToLower(columns[i])] = ref
			continue
		}
		// 输出列存在但血缘缺失时必须保守遮盖，不能留下一个外层永远匹配不到的键。
		lineage.unknown = true
		renamed[strings.ToLower(columns[i])] = exprColRef{colName: columns[i], forceFull: true}
	}
	lineage.refs = renamed
	lineage.outputColumns = append([]string(nil), columns...)
}

// mergeUnionLineages 合并集合操作各分支的同位置输出列血缘。不同分支源列不同时不只看首分支，
// 而是把其他分支作为 alternatives 带给计划层，确保任一敏感分支都不会被首分支的非敏感血缘放行。
func mergeUnionLineages(sel *sqlstmt.SelectStmt, resultKeys []string, plan *masksvc.Plan, dbCode, database string, parser sqlparser.SQLParser, config tokenizer.DialectConfig, depth int, ctes map[string]*queryLineage, viewResolver *maskViewResolver) *queryLineage {
	if len(sel.Unions) == 0 {
		return buildQueryLineage(sel, resultKeys, plan, dbCode, database, parser, config, depth, ctes, viewResolver)
	}
	mainCopy := *sel
	mainCopy.Unions = nil
	merged := buildQueryLineage(&mainCopy, resultKeys, plan, dbCode, database, parser, config, depth, ctes, viewResolver)
	if merged == nil {
		return nil
	}
	branches := []*queryLineage{merged}
	for _, union := range sel.Unions {
		if union.Select == nil {
			merged.unknown = true
			continue
		}
		branch := buildStmtLineage(union.Select, resultKeys, plan, dbCode, database, parser, config, depth+1, ctes, viewResolver)
		if branch == nil {
			merged.unknown = true
			continue
		}
		if branch.unknown {
			merged.unknown = true
		}
		branches = append(branches, branch)
	}
	keys := resultKeys
	if keys == nil {
		// 集合操作按输出位置合并，输出列名取首分支；后续分支别名不是额外输出列。
		keys = append([]string(nil), merged.outputColumns...)
		if len(keys) == 0 && len(merged.starTables) == 0 {
			merged.unknown = true
		}
	}
	for position, key := range keys {
		refs := make([]exprColRef, 0, len(branches))
		missing := false
		for _, branch := range branches {
			branchKey := key
			if resultKeys == nil {
				if position >= len(branch.outputColumns) {
					missing = true
					break
				}
				branchKey = branch.outputColumns[position]
			}
			ref, ok := branch.refs[branchKey]
			if !ok {
				missing = true
				break
			}
			refs = append(refs, flattenExprRefAlternatives(ref)...)
		}
		if missing || len(refs) == 0 {
			merged.unknown = true
			merged.refs[key] = exprColRef{colName: key, forceFull: true}
			continue
		}
		chosen := refs[0]
		chosen.alternatives = append([]exprColRef(nil), refs[1:]...)
		merged.refs[key] = chosen
	}
	for _, branch := range branches[1:] {
		for _, table := range branch.tables {
			if !collx.ArrayContains(merged.tables, table) {
				merged.tables = append(merged.tables, table)
			}
		}
		for _, table := range branch.starTables {
			if !collx.ArrayContains(merged.starTables, table) {
				merged.starTables = append(merged.starTables, table)
			}
		}
	}
	return merged
}

// applyDerivedOutputRefs 为外层 SELECT * 或名称兜底补齐派生表/CTE 的已知输出列血缘。
func applyDerivedOutputRefs(lineage *queryLineage, resultKeys []string) {
	if lineage == nil {
		return
	}
	for _, key := range resultKeys {
		if _, exists := lineage.refs[key]; exists {
			continue
		}
		var selected *exprColRef
		ambiguous := false
		for _, refs := range lineage.derivedOf {
			ref, ok := refs[strings.ToLower(key)]
			if !ok {
				continue
			}
			if selected != nil && !exprRefsEqual(*selected, ref) {
				ambiguous = true
				break
			}
			copy := ref
			selected = &copy
		}
		if selected != nil && !ambiguous {
			lineage.refs[key] = *selected
		} else if ambiguous || (selected == nil && (len(lineage.derivedOf) > 0 || len(lineage.derivedStar) > 1 || (len(lineage.derivedStar) > 0 && len(lineage.tables) > 1))) {
			// 多个派生来源或派生与真实表混合时，缺失结果列无法按名称证明归属，必须 fail-closed。
			// 单一派生星号来源保留 tables 兜底，避免把可精确归属的普通 SELECT * 全量遮盖。
			lineage.unknown = true
		}
	}
}
