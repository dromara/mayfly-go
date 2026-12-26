package sqlexec

// 行级谓词查询改写接缝。
//
// 安全边界：
//   - 只改写「单表 SELECT」：把策略谓词以 AND 注入原查询的 WHERE（原 WHERE 整体括起），
//     不改投影、排序与分页；因此 SELECT 列表、COUNT 等聚合、WHERE、ORDER BY、LIMIT/OFFSET
//     都能原样保留，谓词先过滤再排序/分页（先分页后过滤会漏行/错页，表格分页查询正是 LIMIT 形态）。
//   - 多表 FROM/JOIN、UNION/CTE/子查询、GROUP BY/HAVING 等形态无法证明谓词只作用于
//     受保护表，一律拒绝（fail-closed），包括 UPDATE/DELETE。
//   - 谓词由管理员配置（db.row 策略），引擎不解析其内部语法；这里只负责确认「注入点安全」
//     并用括号隔离原 WHERE，避免 OR 优先级逃逸。

import (
	"context"
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/errorx"
)

// rewriteRowFilteredSelect 行级谓词改写：成功返回可执行 SQL；无法安全改写返回 false。
// cfg 为连接所属方言的词法能力表，词法层按方言精确跳过字符串/引用标识符/注释边界。
func rewriteRowFilteredSelect(sql string, stmt sqlstmt.Stmt, filters []string, cfg tokenizer.DialectConfig) (string, bool) {
	selectStmt, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok || selectStmt == nil {
		return "", false
	}
	// 单表 SELECT 才能把谓词直接注入 WHERE：投影/聚合任意（与注入点无关），
	// 但多表/集合/分组语句的谓词归属无法证明，必须拒绝
	if selectStmt.Into || len(selectStmt.Items) == 0 ||
		len(selectStmt.From) != 1 || len(selectStmt.Joins) != 0 || len(selectStmt.Unions) != 0 ||
		len(selectStmt.GroupBy) != 0 || selectStmt.Having != nil {
		return "", false
	}
	from := selectStmt.From[0]
	if from.Name == "" || strings.HasPrefix(strings.TrimSpace(from.Name), "(") {
		return "", false
	}
	if len(filters) == 0 {
		return "", false
	}

	trimmed := strings.TrimSpace(sql)
	trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, ";"))
	// 解析器对未建模结构可能静默截断（CTE/子查询/集合操作），词法层再兜一道：
	// 只在字符串/引用标识符之外识别关键字；注释、多语句分号、未闭合字面量或
	// 第二个 SELECT/关联/集合/分组形态一律判不可改写。
	if !rowFilterSQLSafe(trimmed, cfg) {
		return "", false
	}

	// 从尾部按原文剥离行限制与排序子句：注入点在它们之前，剥离后按原文回放，
	// 保证各方言分页写法（LIMIT o,c / LIMIT n OFFSET o / OFFSET FETCH 等）不被改写。
	rest, orderText, limitText := trimmed, "", ""
	if selectStmt.Limit != nil {
		limitText = selectStmt.Limit.Text
		if limitText == "" || !strings.HasSuffix(rest, limitText) {
			return "", false // TOP n 等非尾部行限制无法按尾部子句回放
		}
		rest = strings.TrimRight(rest[:len(rest)-len(limitText)], " \t\r\n")
	}
	if len(selectStmt.OrderBy) > 0 {
		orderText = selectStmt.OrderByText
		if orderText == "" || !strings.HasSuffix(rest, orderText) {
			return "", false
		}
		rest = strings.TrimRight(rest[:len(rest)-len(orderText)], " \t\r\n")
	}

	filtersExpr := "(" + strings.Join(filters, ") AND (") + ")"
	var core string
	if selectStmt.Where != nil && selectStmt.Where.Text != "" {
		whereText := selectStmt.Where.Text
		if !strings.HasSuffix(rest, whereText) {
			return "", false
		}
		prefix := strings.TrimRight(rest[:len(rest)-len(whereText)], " \t\r\n")
		if !hasTrailingKeyword(prefix, "WHERE") {
			return "", false
		}
		core = prefix + " (" + whereText + ") AND " + filtersExpr
	} else {
		core = rest + " WHERE " + filtersExpr
	}

	tail := ""
	if orderText != "" {
		tail += " " + orderText
	}
	if limitText != "" {
		tail += " " + limitText
	}
	return core + tail, true
}

// hasTrailingKeyword 判断 s 是否以完整单词 kw 结尾（前一个字符不能是标识符字符）。
func hasTrailingKeyword(s, kw string) bool {
	upper := strings.ToUpper(strings.TrimRight(s, " \t\r\n"))
	if !strings.HasSuffix(upper, kw) {
		return false
	}
	idx := len(upper) - len(kw)
	if idx == 0 {
		return true
	}
	prev := upper[idx-1]
	return !(prev == '_' || prev >= '0' && prev <= '9' || prev >= 'A' && prev <= 'Z' || prev >= 0x80)
}

// applyRowFilters 命中行级策略时改写语句，无法安全改写即拒绝执行。
//
// 不可解析语句（resolvable=false）的表清单可能不完整：只要该库存在任一行级策略，
// 就按 fail-closed 拒绝——不能把「清单里没有」读成「确实不涉及」。
func (d *DbSQLExecAppImpl) applyRowFilters(ctx context.Context, param *sqlExecParam, tables []string, resolvable bool) error {
	dbCode, ok := d.rowFilterDbCode(param)
	if !ok {
		return nil
	}
	if !resolvable {
		hasRules, err := d.tableAcl.HasRowRules(ctx, dbCode)
		if err != nil {
			return err
		}
		if hasRules {
			return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
		}
		return nil
	}
	filters, err := d.tableAcl.RowFilters(ctx, dbCode, tables)
	if err != nil {
		return err
	}
	if len(filters) == 0 {
		return nil
	}
	// 单表限制：一条语句只允许一张受行策略约束的表，多表无法保证谓词语义
	if len(filters) != 1 {
		return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
	}
	all := make([]string, 0, len(filters))
	for _, list := range filters {
		all = append(all, list...)
	}
	rewritten, ok := rewriteRowFilteredSelect(param.SQL, param.Stmt, all, param.DbConn.LexConfig())
	if !ok {
		return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
	}
	param.SQL = rewritten
	return nil
}

// applyRowFiltersForCheck 只回答「这条语句是否受行级谓词约束」，不改写 SQL。
//
// 供「拿到原 SQL 后自行执行、不消费改写结果」的入口使用（AI 只读查询、导入/同步预检）。
// 这些入口若按执行入口的写法返回 nil，调用方仍会执行原 SQL，等于行级谓词被静默绕过；
// 因此这里只要命中谓词就拒绝，宁可不支持该入口，也不制造假隔离。
func (d *DbSQLExecAppImpl) applyRowFiltersForCheck(ctx context.Context, param *sqlExecParam, tables []string, resolvable bool) error {
	dbCode, ok := d.rowFilterDbCode(param)
	if !ok {
		return nil
	}
	if !resolvable {
		hasRules, err := d.tableAcl.HasRowRules(ctx, dbCode)
		if err != nil {
			return err
		}
		if hasRules {
			return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
		}
		return nil
	}
	filters, err := d.tableAcl.RowFilters(ctx, dbCode, tables)
	if err != nil {
		return err
	}
	if len(filters) > 0 {
		return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
	}
	return nil
}

func (d *DbSQLExecAppImpl) rowFilterDbCode(param *sqlExecParam) (string, bool) {
	if d.tableAcl == nil || param == nil || param.DbConn == nil || param.DbConn.Info == nil {
		return "", false
	}
	return param.DbConn.Info.DbCode, true
}
