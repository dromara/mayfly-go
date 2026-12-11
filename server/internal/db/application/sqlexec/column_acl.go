package sqlexec

// 列级访问控制的判定与结果裁剪。
//
// 两类场景的处置不同，这是本文件最重要的约定：
//
//	交互查询：显式写出无权列 → 拒绝；`*` → 由结果集裁剪掉无权列（用户没点名要那一列）；
//	产物级（整表导出 / 复制表 / 整列采样）：只要表上存在无权列 → 整条拒绝。
//	        产物少一列比报错更危险：导出的文件会看起来「完整」，恢复或交出去才暴露缺列。
//
// 为什么显式列引用要拒绝而不是裁剪：列被静默拿掉后，`SELECT phone AS p` 这类别名会让
// 名字对不上，用户以为拿到了数据其实是空的——不如直接说清楚没有权限。

import (
	"context"
	"strings"

	"mayfly-go/internal/db/application/sqlutil"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
)

// ColumnRef 语句里显式写出的一处列引用。
//
// 类型定义在 sqlutil：列级访问控制与 SQL 草稿校验必须基于同一份 AST 抽取，
// 否则同一句 SQL 在两处的「引用了什么」会漂移。此处的别名只是保持本包接口
// 签名可读（`[]ColumnRef` 而非 `[]sqlutil.ColumnRef`），不是第二份定义。
type ColumnRef = sqlutil.ColumnRef

// ColumnAclAdmin 列级规则的管理面（配置入口依赖的最小接口）。
//
// 从 TableAcl 拆出来是因为接口隔离：TableAcl 嵌的 base.App[*entity.DbTableAcl] 带着
// 表级 GetById，列级配置入口若依赖宽接口，拿它取列规则就会查错表（真机复现过：
// 列规则删不掉、同号表级行存在时越权校验打在别的库上）。窄接口让这类误用在
// 编译期就不可能发生；数据面仍通过 TableAcl 嵌入拿到全部能力，既有调用方零改动。
type ColumnAclAdmin interface {
	// ListColumns 某库的列级规则（界面展示）
	ListColumns(dbId uint64) ([]*entity.DbColumnAcl, error)

	// GetColumnById 按 id 取一条列级规则（归属库取自本行，供 api 层做越权校验）。
	// 列级的存在性与归属校验必须经此方法回到列表本身，不得用表级嵌入口的 GetById。
	GetColumnById(id uint64) (*entity.DbColumnAcl, error)

	// SaveColumn 保存列级规则（同一库同一张表同一列只保留一条）
	SaveColumn(ctx context.Context, acl *entity.DbColumnAcl) error

	// DeleteColumn 删除列级规则
	DeleteColumn(ctx context.Context, id uint64) error
}

// columnsFor 返回这些表上「当前账号无权」的列（列名小写）。
//
// tables 为空表示不限定表（整库判定）：调用方必须明确意图，别拿空表清单当「全部放行」。
func (s *tableAclSnapshot) columnsFor(accountRoles []uint64, rolesUnresolved bool, tables []string) map[string]struct{} {
	denied := make(map[string]struct{})
	if s == nil || len(s.columns) == 0 {
		return denied
	}
	matched := func(roleIds []uint64) bool {
		if len(roleIds) == 0 || rolesUnresolved {
			return true
		}
		for _, roleId := range roleIds {
			for _, owned := range accountRoles {
				if roleId == owned {
					return true
				}
			}
		}
		return false
	}

	collect := func(tableKey string) {
		for column, roleIds := range s.columns[tableKey] {
			if matched(roleIds) {
				denied[column] = struct{}{}
			}
		}
	}

	if len(tables) == 0 {
		for tableKey := range s.columns {
			collect(tableKey)
		}
		return denied
	}
	for _, table := range tables {
		if tableKey := aclTableKey(table); tableKey != "" {
			collect(tableKey)
		}
	}
	return denied
}

// accountRoles 当前账号角色；accountId 为 0 时 resolved=false（身份未知）
func (a *tableAclAppImpl) accountRoles(ctx context.Context) (roleIds []uint64, resolved bool, err error) {
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == 0 {
		return nil, false, nil
	}
	roleIds, err = a.accountRoleIds(la.Id)
	if err != nil {
		logx.ErrorfContext(ctx, "column acl: failed to load account roles, denying by default: %s", err.Error())
		return nil, true, errorx.NewBizI(ctx, imsg.ErrTableAclRolesUnavailable)
	}
	return roleIds, true, nil
}

// DeniedColumns 当前账号在这些表上无权看到的列名集合（小写）
func (a *tableAclAppImpl) DeniedColumns(ctx context.Context, dbId uint64, tables []string) (map[string]struct{}, error) {
	if dbId == 0 {
		return map[string]struct{}{}, nil
	}
	snap, err := a.snapshot(ctx, dbId)
	if err != nil {
		return nil, err
	}
	if snap == nil || len(snap.columns) == 0 {
		return map[string]struct{}{}, nil
	}
	roleIds, resolved, err := a.accountRoles(ctx)
	if err != nil {
		return nil, err
	}
	return snap.columnsFor(roleIds, !resolved, tables), nil
}

// AssertColumnsAllowed 语句里显式引用了无权列即拒绝。
//
// 表清单为空时不拒：与 TrimDeniedColumns 同一口径。空清单有两种来源，两者都不该在这里拦：
//   - 语句确实不引用任何表（`SELECT 1 AS phone`）：输出是常量，与受保护表无关，拦住它只会
//     让用户拿到一条看不懂的「管理员保护名单」报错（补位列、UNION 占位这类日常写法全被挡）；
//   - 表引用不可静态确定（resolvable=false）：机密性由出口 maskRowByDeniedNames 按列名遮盖
//     兜住，这里若拿「整库受保护列名」做拒绝，等于把撞名的常量列一并挡死。
//
// DeniedColumns(dbId, nil) 的「空表 = 整库」语义只服务于遮盖（需要宁过遮不漏），
// 不能挪到拒绝上——拒绝必须基于明确的表归属，否则就是过拦。
func (a *tableAclAppImpl) AssertColumnsAllowed(ctx context.Context, dbId uint64, tables []string, refs []ColumnRef) error {
	if dbId == 0 || len(refs) == 0 || len(tables) == 0 {
		return nil
	}
	denied, err := a.DeniedColumns(ctx, dbId, tables)
	if err != nil {
		return err
	}
	if len(denied) == 0 {
		return nil
	}
	for _, ref := range refs {
		if _, ok := denied[aclTableKey(ref.Column)]; ok {
			return errorx.NewBizI(ctx, imsg.ErrColumnAccessDenied, "column", ref.Column)
		}
	}
	return nil
}

// AssertWholeTableAllowed 产物级场景：表上存在当前账号无权的列即拒绝。
func (a *tableAclAppImpl) AssertWholeTableAllowed(ctx context.Context, dbId uint64, tables []string) error {
	if dbId == 0 || len(tables) == 0 {
		return nil
	}
	denied, err := a.DeniedColumns(ctx, dbId, tables)
	if err != nil {
		return err
	}
	if len(denied) == 0 {
		return nil
	}
	columns := make([]string, 0, len(denied))
	for column := range denied {
		columns = append(columns, column)
	}
	return errorx.NewBizI(ctx, imsg.ErrWholeTableReadDenied, "columns", strings.Join(columns, ", "))
}

// AssertExportAllowed 导出场景：显式列按列判；星号（会带上全部列）要求整表可读。
//
// 导出不能像交互查询那样「裁掉了事」：CSV/Excel 少一列时用户看不出异常，
// 等到恢复或对外提供数据才暴露，那时已经无法追溯是哪一次导出缺的。
func (a *tableAclAppImpl) AssertExportAllowed(ctx context.Context, dbId uint64, tables []string, stmt sqlstmt.Stmt) error {
	// 表级是独立闸门：列级只覆盖「列规则」，表级 deny/白名单必须单独判
	if err := a.AssertTablesAllowed(ctx, dbId, tables); err != nil {
		return err
	}
	if err := a.AssertColumnsAllowed(ctx, dbId, tables, statementColumnRefs(stmt)); err != nil {
		return err
	}
	selectStmt, ok := stmt.(*sqlstmt.SelectStmt)
	if !ok || !selectHasStar(selectStmt) {
		return nil
	}
	return a.AssertWholeTableAllowed(ctx, dbId, tables)
}

// HasColumnRules 该库是否配置了列级规则
func (a *tableAclAppImpl) HasColumnRules(ctx context.Context, dbId uint64) (bool, error) {
	if dbId == 0 {
		return false, nil
	}
	snap, err := a.snapshot(ctx, dbId)
	if err != nil {
		return false, err
	}
	return snap != nil && len(snap.columns) > 0, nil
}

// ListColumns 某库的列级规则
func (a *tableAclAppImpl) ListColumns(dbId uint64) ([]*entity.DbColumnAcl, error) {
	return a.columnAclRepo.ListByDb(dbId)
}

// GetColumnById 按 id 取列级规则（归属库取自本行，供 api 层做越权校验）
func (a *tableAclAppImpl) GetColumnById(id uint64) (*entity.DbColumnAcl, error) {
	return a.columnAclRepo.GetById(id)
}

// SaveColumn 保存列级规则（同库同表同列只保留一条）
func (a *tableAclAppImpl) SaveColumn(ctx context.Context, acl *entity.DbColumnAcl) error {
	acl.Table = strings.TrimSpace(acl.Table)
	acl.Column = strings.TrimSpace(acl.Column)
	if acl.DbId == 0 || acl.Table == "" || acl.Column == "" {
		return errorx.NewBizI(ctx, imsg.ErrColumnAclColumnRequired)
	}
	if acl.Id > 0 {
		if err := a.columnAclRepo.UpdateById(ctx, acl, "table_name", "column_name", "role_ids", "remark"); err != nil {
			return err
		}
		a.invalidate(acl.DbId)
		return nil
	}
	rules, err := a.columnAclRepo.ListByDb(acl.DbId)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if aclTableKey(rule.Table) != aclTableKey(acl.Table) || aclTableKey(rule.Column) != aclTableKey(acl.Column) {
			continue
		}
		rule.RoleIds = acl.RoleIds
		rule.Remark = acl.Remark
		if err := a.columnAclRepo.UpdateById(ctx, rule, "role_ids", "remark"); err != nil {
			return err
		}
		a.invalidate(acl.DbId)
		return nil
	}
	if err := a.columnAclRepo.Insert(ctx, acl); err != nil {
		return err
	}
	a.invalidate(acl.DbId)
	return nil
}

// DeleteColumn 删除列级规则
func (a *tableAclAppImpl) DeleteColumn(ctx context.Context, id uint64) error {
	acl, err := a.columnAclRepo.GetById(id)
	if err != nil {
		return err
	}
	if err := a.columnAclRepo.DeleteById(ctx, id); err != nil {
		return err
	}
	a.invalidate(acl.DbId)
	return nil
}

// statementColumnRefs 语句里显式出现的列引用（委托 sqlutil 的单一实现）。
//
// 保留本包函数名只因为它是语义别名（「用于列级拒绝的引用」），实现不在本包：
// 列级访问控制与 SQL 草稿校验必须对同一句 SQL 得出同一份引用清单。
func statementColumnRefs(stmt sqlstmt.Stmt) []ColumnRef {
	return sqlutil.StatementColumnRefs(stmt)
}

// TrimDeniedColumns 从结果集里裁掉无权列（`SELECT *` 的兜底）。
//
// 只动返回给调用方的列与行数据，不改 SQL、不重查：裁剪发生在结果已经取回之后，
// 越权的值从未离开服务端的这一层。
func (a *tableAclAppImpl) TrimDeniedColumns(ctx context.Context, dbId uint64, tables []string, cols []*dbi.QueryColumn, rows []map[string]any) ([]*dbi.QueryColumn, []map[string]any, error) {
	// 没有表来源（如 `SELECT 1`）就没有「这张表的列」可裁。此处若沿用「空表=整库」的
	// 兜底，会按列名与任意保护表撞名而静默删列——用户看到的是一份少了列却「成功」的
	// 结果集。表引用不可解析的语句走的是另一条路：maskRowByDeniedNames 按列名遮盖值、
	// 保留列，不靠这里的裁剪。
	if len(tables) == 0 {
		return cols, rows, nil
	}
	if dbId == 0 || len(cols) == 0 {
		return cols, rows, nil
	}
	denied, err := a.DeniedColumns(ctx, dbId, tables)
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
		if _, ok := denied[aclTableKey(col.Name)]; ok {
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
		if _, ok := denied[aclTableKey(col.Name)]; !ok {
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
// 只能按该库全部受保护列名（DeniedColumns(dbId, nil)）撞名遮盖。撞名的无关列会被误遮，
// 这是有意的代价不对称：过遮可由用户反馈发现，泄露不可逆。命中列保留、值置掩码——
// 与裁剪不同，结果里「这一列被保护」是看得见的，不会以「悄悄少一列」的形式呈现。
func maskRowByDeniedNames(row map[string]any, cols []*dbi.QueryColumn, denied map[string]struct{}) {
	if len(row) == 0 || len(denied) == 0 {
		return
	}
	for _, col := range cols {
		if col == nil {
			continue
		}
		if _, ok := denied[aclTableKey(col.Name)]; !ok {
			continue
		}
		// 只遮有值的：NULL 本身不泄露内容，保留它的语义比一律置掩码更有用
		if value, ok := row[col.Key]; ok && value != nil {
			row[col.Key] = aclMaskedValue
		}
	}
}
