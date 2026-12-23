package sqlexec

// 视图依赖展开：ACL 作用域里只有视图名，列/行规则却配置在底层表上。
// 执行链、结果出口与同步产物出口共用本文件的同一份展开实现与短 TTL 缓存，
// 避免不同出口各自解析视图定义而出现判定与裁剪口径不一致。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mayfly-go/internal/db/application/sqlutil"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/errorx"
)

// viewCacheTtl 视图清单缓存有效期：够短，新建/删除视图很快就会生效；够长，翻页不会反复查系统表
const viewCacheTtl = 5 * time.Second

// viewNamesEntry 某库的视图名集合与取数时间
type viewNamesEntry struct {
	names map[string]bool
	at    time.Time
}

// ViewScope 语句展开视图依赖后的 ACL 作用域。
type ViewScope struct {
	// Tables 展开后的表清单（保留原视图名，并追加视图定义引用的底层表）
	Tables []string
	// Resolvable false 表示视图定义取不到/解析不出完整依赖，或方言不支持视图内省
	Resolvable bool
	// HasView true 表示表清单里至少有一张表被识别为视图
	HasView bool
}

// ViewScopeExpander 视图依赖展开能力（由 TableAcl 数据面实现）。
// 独立成可选接口而不是给 TableAclGate 加方法，避免逼迫大量测试替身跟着改（ISP）。
type ViewScopeExpander interface {
	ExpandViewScope(ctx context.Context, conn *dbi.DbConn, tables []string) (ViewScope, error)
}

// viewScopeRuleAssertor 视图作用域列/行规则的专用拒绝能力（由 TableAcl 数据面实现）。
// 独立成可选能力位的原因同 ViewScopeExpander：未实现时回退到 AssertWholeTableAllowed。
type viewScopeRuleAssertor interface {
	AssertViewScopeAllowed(ctx context.Context, dbCode string, tables []string) error
}

// ExpandAclViewScope 统一的视图依赖展开入口（执行链与同步产物出口共用）。
// 未实现该能力的闸门不能证明表清单里没有视图，按不可解析处理（fail-closed 方向）。
func ExpandAclViewScope(ctx context.Context, gate TableAclGate, conn *dbi.DbConn, tables []string) (ViewScope, error) {
	if len(tables) == 0 {
		return ViewScope{Tables: tables, Resolvable: true}, nil
	}
	expander, ok := gate.(ViewScopeExpander)
	if !ok {
		return ViewScope{Tables: tables, Resolvable: false}, nil
	}
	return expander.ExpandViewScope(ctx, conn, tables)
}

// AssertViewScopeRulesAllowed 视图作用域的规则判定（执行链、导出、同步预检共用一份）。
//
// 视图列与底层列的对应关系无法静态建立：只要作用域里有视图，展开失败按不可解析拒绝；
// 展开成功时要求底层表在当前账号下整表只读口径完全放行（任一行/列规则都拒绝）。
// 未实现专用能力的闸门回退到 AssertWholeTableAllowed，同样保守拒绝。
func AssertViewScopeRulesAllowed(ctx context.Context, gate TableAclGate, dbCode string, scope ViewScope) error {
	if !scope.HasView {
		return nil
	}
	if gate == nil {
		return errAclNotReady()
	}
	if !scope.Resolvable {
		return errorx.NewBizI(ctx, imsg.ErrViewReadDeniedByRule)
	}
	if assertor, ok := gate.(viewScopeRuleAssertor); ok {
		return assertor.AssertViewScopeAllowed(ctx, dbCode, scope.Tables)
	}
	return gate.AssertWholeTableAllowed(ctx, dbCode, scope.Tables)
}

func viewCacheKey(conn *dbi.DbConn) string {
	return fmt.Sprintf("%s|%s|%s|%s", conn.Info.DbCode, conn.Info.Type, conn.Info.Database, conn.Info.Schema)
}

// viewNames 取某库的视图名集合（短 TTL 缓存）。
//
// 缓存键是实例内的库定位：视图清单变化频率远低于查询频率，而 ACL 判定是逐语句的，
// 不缓存等于给每次查询加两次系统表往返。
func (a *tableAclAppImpl) viewNames(ctx context.Context, conn *dbi.DbConn) (map[string]bool, error) {
	key := viewCacheKey(conn)
	a.viewCacheMu.Lock()
	entry, ok := a.viewCache[key]
	a.viewCacheMu.Unlock()
	if ok && time.Since(entry.at) < viewCacheTtl {
		return entry.names, nil
	}
	views, err := conn.Metadata().ListObjects(ctx, "", dbi.KindView)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(views))
	for _, view := range views {
		names[aclTableKey(view.Name)] = true
	}
	a.viewCacheMu.Lock()
	if a.viewCache == nil {
		a.viewCache = make(map[string]viewNamesEntry)
	}
	a.viewCache[key] = viewNamesEntry{names: names, at: time.Now()}
	a.viewCacheMu.Unlock()
	return names, nil
}

// invalidateViewCache 清理指定库的视图清单缓存（DDL 执行成功后调用，避免新视图短暂不可见）。
func (a *tableAclAppImpl) invalidateViewCache(dbCode string) {
	prefix := fmt.Sprintf("%s|", dbCode)
	a.viewCacheMu.Lock()
	for key := range a.viewCache {
		if strings.HasPrefix(key, prefix) {
			delete(a.viewCache, key)
		}
	}
	a.viewCacheMu.Unlock()
}

// ExpandViewScope 把表清单里的视图递归展开成其定义中引用的表。
//
// 三种情况：
//   - 方言不支持列举视图（ErrUnsupportedKind）：保持原清单，视为可解析，
//     不能因为平台读不到视图元数据就把该库所有查询挡死；
//   - 目标是视图且能取到定义：把定义里的表并进清单一起判定；
//   - 是视图但取不到定义/提取不出完整依赖/循环引用：Resolvable=false。
func (a *tableAclAppImpl) ExpandViewScope(ctx context.Context, conn *dbi.DbConn, tables []string) (ViewScope, error) {
	scope := ViewScope{Tables: tables, Resolvable: true}
	if len(tables) == 0 {
		return scope, nil
	}
	if conn == nil || conn.Info == nil {
		scope.Resolvable = false
		return scope, nil
	}
	viewNames, err := a.viewNames(ctx, conn)
	if err != nil {
		if errors.Is(err, dbi.ErrUnsupportedKind) {
			return scope, nil
		}
		scope.Resolvable = false
		return scope, err
	}
	expanded := append([]string{}, tables...)
	seen := make(map[string]bool, len(tables))
	for _, table := range tables {
		seen[aclTableKey(table)] = true
	}
	// 已成功展开的视图不再重复取定义：菱形依赖（多个视图引用同一个下层视图）
	// 会让同一条 ObjectDDL 按路径数重复往返，深依赖链下是指数级放大
	expandedViews := make(map[string]bool)
	var expand func(string, map[string]bool) bool
	expand = func(table string, stack map[string]bool) bool {
		key := aclTableKey(table)
		if !viewNames[key] || expandedViews[key] {
			return true
		}
		scope.HasView = true
		if stack[key] {
			return false // 循环视图定义无法得到有限依赖清单
		}
		stack[key] = true
		defer delete(stack, key)
		ddl, ddlErr := conn.Metadata().ObjectDDL(ctx, "", dbi.KindView, table)
		if ddlErr != nil {
			return false
		}
		refs, resolvable := viewDefinitionTables(ddl, conn.GetDialect().GetSQLParser(), conn.LexConfig())
		if !resolvable || len(refs) == 0 {
			return false
		}
		for _, ref := range refs {
			if !seen[aclTableKey(ref)] {
				seen[aclTableKey(ref)] = true
				expanded = append(expanded, ref)
			}
			if !expand(ref, stack) {
				return false
			}
		}
		expandedViews[key] = true
		return true
	}
	for _, table := range tables {
		if !expand(table, map[string]bool{}) {
			scope.Tables = expanded
			scope.Resolvable = false
			return scope, nil
		}
	}
	scope.Tables = expanded
	return scope, nil
}

// viewDefinitionTables 从视图定义里解析真实表引用。
//
// 不再用 FROM/JOIN 正则：它会漏掉逗号连接（FROM a, secret）以及部分 UNION/子查询形态，
// 而漏一张表就等于给 ACL 开旁路。这里按方言词法定位顶层 AS 后的查询体（跳过字符串、
// 引用标识符与注释中的 AS），复用当前方言解析器收集 FROM/JOIN/逗号连接/UNION；
// 出现额外 SELECT（子查询/CTE）或派生表时按不可解析拒绝。
func viewDefinitionTables(ddl string, parser sqlparser.SQLParser, cfg tokenizer.DialectConfig) ([]string, bool) {
	if parser == nil {
		return nil, false
	}
	body := viewDefinitionQuery(ddl, cfg)
	if body == "" {
		return nil, false
	}
	stmt, err := parser.Parse(body)
	if err != nil || stmt == nil {
		return nil, false
	}
	sel, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok {
		return nil, false
	}
	// parser 的 UNION 各分支都在 sel.Unions 里；额外 SELECT 只可能来自子查询/CTE，
	// 这些来源表不在 StatementTables 的完整清单内，必须 fail-closed。
	expectedSelects := 1 + len(sel.Unions)
	if cfg.CountKeyword(body, "select") != expectedSelects {
		return nil, false
	}
	tables := sqlutil.StatementTables(stmt)
	for _, table := range tables {
		if strings.HasPrefix(strings.TrimSpace(table), "(") {
			return nil, false
		}
	}
	// StatementTables 保留原始 schema/别名形态；视图依赖清单统一归一为物理表名并去重，
	// 与 ExpandViewScope 的 seen 判定保持同一口径。
	names := make([]string, 0, len(tables))
	seen := make(map[string]bool, len(tables))
	for _, table := range tables {
		name := aclTableKey(table)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, true
}

// viewDefinitionQuery 定位 CREATE VIEW 定义中的顶层 AS 之后的查询体。
// 词法区域复用 DialectConfig.SkipRegion，注释/字符串/引用标识符里的 "as" 不会被误命中。
func viewDefinitionQuery(ddl string, cfg tokenizer.DialectConfig) string {
	depth := 0
	for i := 0; i < len(ddl); {
		if end, _, closed, hit := cfg.SkipRegion(ddl, i); hit {
			if !closed {
				return ""
			}
			i = end
			continue
		}
		ch := ddl[i]
		if ch == '(' {
			depth++
			i++
			continue
		}
		if ch == ')' {
			if depth > 0 {
				depth--
			}
			i++
			continue
		}
		if depth == 0 && tokenizer.IsWordStart(i, ddl) {
			j := i
			for j < len(ddl) && tokenizer.IsWordByte(j, ddl) {
				_, size := utf8.DecodeRuneInString(ddl[j:])
				if size == 0 {
					size = 1
				}
				j += size
			}
			if strings.EqualFold(ddl[i:j], "AS") {
				candidate := skipLeadingSQLTrivia(ddl[j:], cfg)
				if startsSQLKeyword(candidate, "SELECT") || startsSQLKeyword(candidate, "WITH") {
					return candidate
				}
			}
			i = j
			continue
		}
		_, size := utf8.DecodeRuneInString(ddl[i:])
		if size == 0 {
			size = 1
		}
		i += size
	}
	return ""
}

// startsSQLKeyword 判断 text 是否以完整 SQL 关键字开头（区分单词边界）。
func startsSQLKeyword(text, keyword string) bool {
	if len(text) < len(keyword) || !strings.EqualFold(text[:len(keyword)], keyword) {
		return false
	}
	return len(text) == len(keyword) || !tokenizer.IsWordByte(len(keyword), text)
}

// skipLeadingSQLTrivia 跳过空白与注释，返回首个有效 SQL 字符起的子串。
func skipLeadingSQLTrivia(sql string, cfg tokenizer.DialectConfig) string {
	for i := 0; i < len(sql); {
		r, size := utf8.DecodeRuneInString(sql[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		if end, kind, closed, hit := cfg.SkipRegion(sql, i); hit &&
			(kind == tokenizer.RegionLineComment || kind == tokenizer.RegionBlockComment) && closed {
			i = end
			continue
		}
		return sql[i:]
	}
	return ""
}
