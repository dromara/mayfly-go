package sqlexec

// 列级访问控制的判定与结果裁剪。
//
// 两类场景的处置不同，这是本文件最重要的约定：
//
//	交互查询：显式写出无权列 → 拒绝；`*` → 由结果集裁剪掉无权列（用户没点名要那一列）；
//	产物级（整表导出 / 复制表 / 整列采样）：只要表上存在无权列 → 整条拒绝。
//		产物少一列比报错更危险：导出的文件会看起来「完整」，恢复或交出去才暴露缺列。
//
// 为什么显式列引用要拒绝而不是裁剪：列被静默拿掉后，`SELECT phone AS p` 这类别名会让
// 名字对不上，用户以为拿到了数据其实是空的——不如直接说清楚没有权限。
//
// 规则统一存放在 t_resource_policy 的 db.column 策略上，结构化模式为 {table, column}。

import (
	"context"
	"errors"
	"sort"
	"strings"

	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/sqlutil"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/imsg"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
)

// ColumnRef 语句里显式写出的一处列引用。
//
// 类型定义在 sqlutil：列级访问控制与 SQL 草稿校验必须基于同一份 AST 抽取，
// 否则同一句 SQL 在两处的「引用了什么」会漂移。此处的别名只是保持本包接口
// 签名可读（`[]ColumnRef` 而非 `[]sqlutil.ColumnRef`），不是第二份定义。
type ColumnRef = sqlutil.ColumnRef

// ColumnAclAdmin 列级规则的管理面（配置入口依赖的最小接口）。
//
// 与 TableAclAdmin 平级拆开是为了接口隔离：配置入口只拿到列级能力，不会误用表级入口。
type ColumnAclAdmin interface {
	// ListColumns 某库的列级规则（界面展示）
	ListColumns(ctx context.Context, dbId uint64) ([]*dto.ColumnAclVO, error)

	// GetColumnById 按 id 取一条列级规则（归属库取自本行，供 api 层做越权校验）
	GetColumnById(ctx context.Context, id uint64) (*dto.ColumnAclVO, error)

	// SaveColumn 保存列级规则（同一库同一张表同一列只保留一条）
	SaveColumn(ctx context.Context, acl *dto.ColumnAclVO) error

	// DeleteColumn 删除列级规则
	DeleteColumn(ctx context.Context, id uint64) error
}

// DeniedColumns 当前账号在这些表上无权看到的列名集合（小写）。
//
// tables 为空表示不限定表（整库遮盖）：调用的出口拿不到表归属，只能按该库全部
// 受保护列名撞名遮盖——宁过遮不漏。拒绝判定不走这条路径。
//
// 白名单作用域或存在通配/正则等不可枚举模式时无法完整枚举，本方法返回
// accessapp.ErrNamesNotEnumerable；调用方必须按拒绝处理，不得当成「没有受保护列」。
func (a *tableAclAppImpl) DeniedColumns(ctx context.Context, dbId uint64, tables []string) (map[string]struct{}, error) {
	if dbId == 0 {
		return map[string]struct{}{}, nil
	}
	if a.accessApp == nil {
		return nil, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return nil, err
	}
	return a.accessApp.DeniedNames(ctx, scope, AccessKindDbColumn, accessentity.ActionAccess, aclTableKeys(tables), nil)
}

// AssertColumnsAllowed 语句里显式引用了无权列即拒绝。
//
// 列归属能确定到具体表时按「所属表.列」精确判定：多表 JOIN 下同名列只在所属表上判，
// 别的表上配了同名列保护不会把本表可读列一并拦掉。
// 归属未知（未限定的裸列名、派生表别名、越出作用域的相关列等，ref.Table 为空）时
// 按整条语句的表清单保守判定——只可能多拦，不会漏放。
//
// 表清单为空时不拒：与 TrimDeniedColumns 同一口径。空清单有两种来源，两者都不该在这里拦：
//   - 语句确实不引用任何表（`SELECT 1 AS phone`）：输出是常量，与受保护表无关；
//   - 表引用不可静态确定（resolvable=false）：机密性由出口按列名遮盖兜住，
//     这里若拿「整库受保护列名」做拒绝，等于把撞名的常量列一并挡死。
func (a *tableAclAppImpl) AssertColumnsAllowed(ctx context.Context, dbId uint64, tables []string, refs []ColumnRef) error {
	if dbId == 0 || len(refs) == 0 || len(tables) == 0 {
		return nil
	}
	if a.accessApp == nil {
		return errAclNotReady()
	}
	tableKeys := aclTableKeys(tables)
	if len(tableKeys) == 0 {
		return nil
	}
	// 按判定表清单分组：已知归属按所属表判，归属未知按整条语句表清单保守判。
	// 同组内列名去重，避免同名列重复触发策略判定。
	type columnRefGroup struct {
		tables  []string
		columns []string
		seen    map[string]struct{}
	}
	groups := make(map[string]*columnRefGroup)
	groupOrder := make([]string, 0, 4)
	groupRefs := make(map[string][]int)
	for i, ref := range refs {
		column := aclColumnKey(ref.Column)
		if column == "" {
			continue
		}
		key := "all"
		groupTables := tableKeys
		if table := aclTableKey(ref.Table); table != "" {
			key = "table:" + table
			groupTables = []string{table}
		}
		group, ok := groups[key]
		if !ok {
			group = &columnRefGroup{tables: groupTables, seen: make(map[string]struct{})}
			groups[key] = group
			groupOrder = append(groupOrder, key)
		}
		if _, dup := group.seen[column]; !dup {
			group.seen[column] = struct{}{}
			group.columns = append(group.columns, column)
		}
		groupRefs[key] = append(groupRefs[key], i)
	}
	deniedByRef := make([]bool, len(refs))
	for _, key := range groupOrder {
		group := groups[key]
		denied, err := a.deniedColumnNames(ctx, dbId, group.tables, group.columns)
		if err != nil {
			return err
		}
		if len(denied) == 0 {
			continue
		}
		for _, idx := range groupRefs[key] {
			if _, ok := denied[aclColumnKey(refs[idx].Column)]; ok {
				deniedByRef[idx] = true
			}
		}
	}
	for idx, ref := range refs {
		if deniedByRef[idx] {
			return errorx.NewBizI(ctx, imsg.ErrColumnAccessDenied, "column", ref.Column)
		}
	}
	return nil
}

// wholeTableRestriction 整表只读口径（导出/复制/视图作用域）下命中的规则面。
// 单一结构收口三处判定，避免整表断言与视图断言各写一套而在通配规则等分支上漂移。
type wholeTableRestriction struct {
	rowFiltered  bool
	columns      []string
	wildcardRule bool
}

// checkWholeTableRestriction 检查这些表在整表只读口径下是否命中行/列规则。
func (a *tableAclAppImpl) checkWholeTableRestriction(ctx context.Context, dbId uint64, tables []string) (wholeTableRestriction, error) {
	var restriction wholeTableRestriction
	// 行级策略的产物出口：整表导出/复制会带走所有行，无法按谓词裁剪，必须整条拒绝
	rowFilters, err := a.RowFilters(ctx, dbId, tables)
	if err != nil {
		return restriction, err
	}
	if len(rowFilters) > 0 {
		restriction.rowFiltered = true
		return restriction, nil
	}
	denied, err := a.DeniedColumns(ctx, dbId, tables)
	if err != nil {
		// 白名单作用域枚举不出「未显式允许的列」：与通配规则同一处置——
		// 整表产物无法裁剪，必须整条拒绝。
		if errors.Is(err, accessapp.ErrNamesNotEnumerable) {
			restriction.wildcardRule = true
			return restriction, nil
		}
		return restriction, err
	}
	if len(denied) > 0 {
		restriction.columns = make([]string, 0, len(denied))
		for column := range denied {
			restriction.columns = append(restriction.columns, column)
		}
		sort.Strings(restriction.columns)
		return restriction, nil
	}
	// 通配模式枚举不出具体列名，但能判断限定符是否命中这些表：
	// 按名字枚举会把它当「没有列规则」而放行整表导出——泄露不可逆，必须在这里拦住。
	restricted, err := a.hasColumnRules(ctx, dbId, tables)
	if err != nil {
		return restriction, err
	}
	restriction.wildcardRule = restricted
	return restriction, nil
}

// AssertWholeTableAllowed 产物级场景：表上存在当前账号无权的列即拒绝。
func (a *tableAclAppImpl) AssertWholeTableAllowed(ctx context.Context, dbId uint64, tables []string) error {
	if dbId == 0 || len(tables) == 0 {
		return nil
	}
	restriction, err := a.checkWholeTableRestriction(ctx, dbId, tables)
	if err != nil {
		return err
	}
	switch {
	case restriction.rowFiltered:
		return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
	case len(restriction.columns) > 0:
		return errorx.NewBizI(ctx, imsg.ErrWholeTableReadDenied, "columns", strings.Join(restriction.columns, ", "))
	case restriction.wildcardRule:
		return errorx.NewBizI(ctx, imsg.ErrWholeTableReadDeniedByRule)
	}
	return nil
}

// AssertViewScopeAllowed 视图作用域的保守判定：视图投影列与底层列的对应关系无法静态建立，
// 作用域内任一行/列规则都意味着视图可能暴露受保护列或绕过行级过滤，整条拒绝。
func (a *tableAclAppImpl) AssertViewScopeAllowed(ctx context.Context, dbId uint64, tables []string) error {
	if dbId == 0 || len(tables) == 0 {
		return nil
	}
	restriction, err := a.checkWholeTableRestriction(ctx, dbId, tables)
	if err != nil {
		return err
	}
	if restriction.rowFiltered || len(restriction.columns) > 0 || restriction.wildcardRule {
		return errorx.NewBizI(ctx, imsg.ErrViewReadDeniedByRule)
	}
	return nil
}

// AssertExportAllowed 导出场景：显式列按列判；星号（会带上全部列）要求整表可读。
//
// 导出不能像交互查询那样「裁掉了事」：CSV/Excel 少一列时用户看不出异常，
// 等到恢复或对外提供数据才暴露，那时已经无法追溯是哪一次导出缺的。
func (a *tableAclAppImpl) AssertExportAllowed(ctx context.Context, dbId uint64, tables []string, stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) error {
	// 表级是独立闸门：列级只覆盖「列规则」，表级 deny/白名单必须单独判
	if err := a.AssertTablesAllowed(ctx, dbId, tables); err != nil {
		return err
	}
	// 产物出口的行级约束：无论 SELECT * 还是显式列，导出都会把整张表的行带走，
	// 无法按谓词裁剪，必须整条拒绝（不能只在星号分支里查）。
	rowFilters, err := a.RowFilters(ctx, dbId, tables)
	if err != nil {
		return err
	}
	if len(rowFilters) > 0 {
		return errorx.NewBizI(ctx, imsg.ErrRowFilterUnsupported)
	}
	if err := a.AssertColumnsAllowed(ctx, dbId, tables, statementColumnRefs(stmt, cfg)); err != nil {
		return err
	}
	selectStmt, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok || !selectHasStar(selectStmt) {
		return nil
	}
	return a.AssertWholeTableAllowed(ctx, dbId, tables)
}

// ListColumns 某库的列级规则
func (a *tableAclAppImpl) ListColumns(ctx context.Context, dbId uint64) ([]*dto.ColumnAclVO, error) {
	db, err := a.dbRepo.GetById(dbId, "code")
	if err != nil {
		return nil, err
	}
	if db == nil || db.Code == "" {
		return []*dto.ColumnAclVO{}, nil
	}
	records, err := a.policyApp.ListByScope(ctx, int8(tagentity.TagTypeDb), db.Code, AccessKindDbColumn)
	if err != nil {
		return nil, err
	}
	res := make([]*dto.ColumnAclVO, 0, len(records))
	for _, record := range records {
		res = append(res, toColumnAclVO(dbId, record))
	}
	return res, nil
}

// GetColumnById 按 id 取一条列级规则
func (a *tableAclAppImpl) GetColumnById(ctx context.Context, id uint64) (*dto.ColumnAclVO, error) {
	record, err := a.policyApp.GetById(id)
	if err != nil {
		return nil, err
	}
	if record == nil || record.ObjectKind != AccessKindDbColumn {
		return nil, nil
	}
	db, err := a.dbRepo.GetByCode(record.ScopeRef)
	if err != nil {
		return nil, err
	}
	dbId := uint64(0)
	if db != nil {
		dbId = db.Id
	}
	return toColumnAclVO(dbId, record), nil
}

// SaveColumn 保存列级规则：同一库同一张表同一列只保留一条
func (a *tableAclAppImpl) SaveColumn(ctx context.Context, acl *dto.ColumnAclVO) error {
	if acl == nil {
		return errorx.NewBiz("acl cannot be empty")
	}
	table := aclTableKey(acl.Table)
	column := aclColumnKey(acl.Column)
	if table == "" || column == "" {
		return errorx.NewBiz("table and column cannot be empty")
	}
	pattern := aclColumnPattern(table, column)
	db, err := a.dbRepo.GetById(acl.DbId, "code")
	if err != nil {
		return err
	}
	if db == nil || db.Code == "" {
		return errorx.NewBiz("db not found")
	}
	// 更新时先校验归属：策略表同时承载其它对象种类与其它库的规则，不能只凭 id 改写。
	if acl.Id != 0 {
		existing, err := a.policyApp.GetById(acl.Id)
		if err != nil {
			return err
		}
		if existing == nil || existing.ObjectKind != AccessKindDbColumn || existing.ScopeRef != db.Code {
			return errorx.NewBiz("column acl rule does not belong to this db")
		}
	}
	// 同库同表同列只保留一条。先保存新规则再清理冲突旧规则：
	// 先删后写会在保存失败时丢掉已有列保护；写成功后再清理最多短暂并存，
	// 且重复 deny 不会改变裁决结论。更新改列名时同样要清，避免留下两条等价规则。
	records, err := a.policyApp.ListByScope(ctx, int8(tagentity.TagTypeDb), db.Code, AccessKindDbColumn)
	if err != nil {
		return err
	}
	if err := a.policyApp.Save(ctx, aclPolicyRecord(acl.Id, db.Code, AccessKindDbColumn, pattern, accessentity.EffectDeny, acl.RoleIds, acl.Remark)); err != nil {
		return err
	}
	for _, record := range records {
		if record.Id == acl.Id || !columnPatternMatches(record, table, column) {
			continue
		}
		if err := a.policyApp.Delete(ctx, record.Id); err != nil {
			return err
		}
	}
	return nil
}

// columnPatternMatches 旧模式是否与已归一化的表.列指向同一列。
// 通用策略页写入的规则可能带 schema/引号/大小写，必须按 ACL 归一化口径判等。
func columnPatternMatches(record *accessentity.PolicyRecord, table, column string) bool {
	if record == nil {
		return false
	}
	return aclTableKey(record.Pattern.Get("table")) == table && aclColumnKey(record.Pattern.Get("column")) == column
}

// DeleteColumn 删除列级规则
func (a *tableAclAppImpl) DeleteColumn(ctx context.Context, id uint64) error {
	record, err := a.policyApp.GetById(id)
	if err != nil {
		return err
	}
	if record == nil || record.ObjectKind != AccessKindDbColumn {
		return nil
	}
	return a.policyApp.Delete(ctx, id)
}

// deniedColumnNames 带列清单的列级拒绝集合（按「表.列」精确判定，列名归一后返回）
func (a *tableAclAppImpl) deniedColumnNames(ctx context.Context, dbId uint64, tables, columns []string) (map[string]struct{}, error) {
	if dbId == 0 || len(columns) == 0 {
		return map[string]struct{}{}, nil
	}
	if a.accessApp == nil {
		return nil, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return nil, err
	}
	normalized := make([]string, 0, len(columns))
	for _, column := range columns {
		normalized = append(normalized, aclColumnKey(column))
	}
	return a.accessApp.DeniedNames(ctx, scope, AccessKindDbColumn, accessentity.ActionAccess, aclTableKeys(tables), normalized)
}

// DeniedColumnNames 已导出列名的拒绝集合（供元数据/扫描等已知列清单的出口使用）
func (a *tableAclAppImpl) DeniedColumnNames(ctx context.Context, dbId uint64, tables, columns []string) (map[string]struct{}, error) {
	return a.deniedColumnNames(ctx, dbId, tables, columns)
}

// hasColumnRules 这些表上是否存在可能命中的列规则（无需列清单，通配模式也能判）
func (a *tableAclAppImpl) hasColumnRules(ctx context.Context, dbId uint64, tables []string) (bool, error) {
	if dbId == 0 || len(tables) == 0 {
		return false, nil
	}
	if a.accessApp == nil {
		return false, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return false, err
	}
	return a.accessApp.HasPatternRules(ctx, scope, AccessKindDbColumn, accessentity.ActionAccess, aclTableKeys(tables))
}

// statementColumnRefs 语句里显式出现的列引用（委托 sqlutil 的单一实现）。
//
// 保留本包函数名只因为它是语义别名（「用于列级拒绝的引用」），实现不在本包：
// 列级访问控制与 SQL 草稿校验必须对同一句 SQL 得出同一份引用清单。
// cfg 为目标方言词法能力表，文本兜底扫描的引号/注释边界按方言精确判定。
func statementColumnRefs(stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) []ColumnRef {
	return sqlutil.StatementColumnRefs(stmt, cfg)
}

// TrimDeniedColumns 从结果集里裁掉无权列（`SELECT *` 的兜底）。
//
// 只动返回给调用方的列与行数据，不改 SQL、不重查：裁剪发生在结果已经取回之后，
// 越权的值从未离开服务端的这一层。
func (a *tableAclAppImpl) TrimDeniedColumns(ctx context.Context, dbId uint64, tables []string, cols []*dbi.QueryColumn, rows []map[string]any) ([]*dbi.QueryColumn, []map[string]any, error) {
	// 没有表来源（如 `SELECT 1`）就没有「这张表的列」可裁。此处若沿用「空表=整库」的
	// 兜底，会按列名与任意保护表撞名而静默删列——用户看到的是一份少了列却「成功」的
	// 结果集。表引用不可解析的语句走的是另一条路：按列名遮盖值、保留列。
	if len(tables) == 0 || dbId == 0 || len(cols) == 0 {
		return cols, rows, nil
	}
	if a.accessApp == nil {
		return nil, nil, errAclNotReady()
	}
	columns := make([]string, 0, len(cols))
	for _, col := range cols {
		if col != nil {
			columns = append(columns, col.Name)
		}
	}
	denied, err := a.deniedColumnNames(ctx, dbId, tables, columns)
	if err != nil {
		return nil, nil, err
	}
	if len(denied) == 0 {
		return cols, rows, nil
	}

	kept := make([]*dbi.QueryColumn, 0, len(cols))
	for _, col := range cols {
		if col == nil {
			continue
		}
		if _, ok := denied[aclColumnKey(col.Name)]; ok {
			continue
		}
		kept = append(kept, col)
	}
	if len(kept) == len(cols) {
		return cols, rows, nil
	}

	// 行数据按列 key 存放（见 dbi.scanRowMap），直接删键：
	// 重建 map 会让「同名列去重后带后缀」的 key 映射错位
	removed := make([]string, 0, len(cols)-len(kept))
	for _, col := range cols {
		if col == nil {
			continue
		}
		if _, ok := denied[aclColumnKey(col.Name)]; !ok {
			continue
		}
		removed = append(removed, col.Key)
	}
	for _, row := range rows {
		for _, key := range removed {
			delete(row, key)
		}
	}
	return kept, rows, nil
}

// aclMaskedValue 列保护兜底遮盖时替换的值。
const aclMaskedValue = "******"

// maskRowByDeniedNames 按列名遮盖一行结果里命中保护列名的值（不查库，denied 由调用方给出）。
//
// 用于「表引用不可静态确定」的语句：语句照常放行（产品决策），但不知道某列来自哪张表时，
// 只能按该库全部受保护列名撞名遮盖。撞名的无关列会被误遮，这是有意的代价不对称：
// 过遮可由用户反馈发现，泄露不可逆。命中列保留、值置掩码——结果里「这一列被保护」是
// 看得见的，不会以「悄悄少一列」的形式呈现。
func maskRowByDeniedNames(row map[string]any, cols []*dbi.QueryColumn, denied map[string]struct{}) {
	if len(row) == 0 || len(denied) == 0 {
		return
	}
	for _, col := range cols {
		if col == nil {
			continue
		}
		if _, ok := denied[aclColumnKey(col.Name)]; !ok {
			continue
		}
		// 只遮有值的：NULL 本身不泄露内容，保留它的语义比一律置掩码更有用
		if value, ok := row[col.Key]; ok && value != nil {
			row[col.Key] = aclMaskedValue
		}
	}
}
