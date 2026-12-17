package sqlexec

// db 表/列访问控制（表级权限、列级权限）。
//
// 存储已统一：规则不再有独立表，全部落在 t_resource_policy 的 db.table / db.column
// 两类对象策略上。本文件是「配置视图 + 数据面闸门」的薄适配层：
//   - 配置面：按库列出/保存/删除策略（字段与既有前端契约一致）；
//   - 数据面：把表名/列名构造成策略对象，交给 access 门面裁决。
//
// 判定口径：
//   - 表名忽略大小写、去 schema 前缀与引号（方言差异不能变成绕过手法）；
//   - 主体为角色或全员（RoleIds 为空 = 所有账号，统一为 all 主体）；
//   - 某库出现任一条 allow 策略 = 该库进入白名单模式（由裁决引擎的 allow-list 语义实现）；
//   - 策略读取失败一律 fail-closed：判不出来就当作无权。

import (
	"context"
	"strings"
	"sync"

	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/imsg"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/logx"
)

// TableAclAdmin 表级规则的配置面（配置入口依赖的最小接口）。
//
// 与数据面闸门分开是为了接口隔离：配置入口拿到它就只能增删查改表级规则，
// 拿不到「判定谁能不能看」的能力——配置入口一旦能调闸门，权限边界就多一条自证的路。
type TableAclAdmin interface {
	// ListByDb 某库的全部表级规则（界面展示）
	ListByDb(ctx context.Context, dbId uint64) ([]*dto.TableAclVO, error)

	// GetTableAcl 按 id 取一条表级规则（归属校验用），不是表级规则时返回 nil
	GetTableAcl(ctx context.Context, id uint64) (*dto.TableAclVO, error)

	// SaveAcl 保存表级规则（同一库同一张表只保留一条）
	SaveAcl(ctx context.Context, acl *dto.TableAclVO) error

	// DeleteAcl 删除表级规则
	DeleteAcl(ctx context.Context, id uint64) error
}

// TableAclGate 表/列/行访问控制的数据面闸门（执行链与产物出口依赖的最小接口）。
//
// 只含「判定与裁剪」，不含任何写入口：执行链注入它，就不可能在链路中间改规则。
type TableAclGate interface {
	// AssertColumnsAllowed 判定语句显式引用的列是否可访问，命中保护名单返回业务错误
	AssertColumnsAllowed(ctx context.Context, dbId uint64, tables []string, refs []ColumnRef) error

	// AssertExportAllowed 导出场景：显式列按列判；星号（会带上全部列）要求整表可读。
	// cfg 为目标方言词法能力表，用于列引用文本兜底扫描的引号/注释边界判定。
	AssertExportAllowed(ctx context.Context, dbId uint64, tables []string, stmt sqlstmt.Stmt, cfg tokenizer.DialectConfig) error

	// AssertWholeTableAllowed 产物级场景（整表导出/复制/整列采样）：
	// 表上存在当前账号无权的列即拒绝——这类产物不能静默裁剪，少一列比报错更危险
	AssertWholeTableAllowed(ctx context.Context, dbId uint64, tables []string) error

	// DeniedColumns 当前账号在这些表上无权看到的列名集合（小写），供结果集裁剪使用。
	// 无列清单时仅在可完整枚举时返回集合；白名单/通配/正则等不可枚举情形返回 ErrNamesNotEnumerable。
	DeniedColumns(ctx context.Context, dbId uint64, tables []string) (map[string]struct{}, error)
	// DeniedColumnNames 带列清单的列级拒绝集合（精确到「表.列」，支持通配模式）。
	// 已知列名的出口（数据字典/敏感扫描/列元数据/审计脱敏）必须用它：
	// DeniedColumns 枚举不出通配模式的列名。
	DeniedColumnNames(ctx context.Context, dbId uint64, tables, columns []string) (map[string]struct{}, error)

	// TrimDeniedColumns 从结果集裁掉无权列（`SELECT *` 的兜底）
	TrimDeniedColumns(ctx context.Context, dbId uint64, tables []string, cols []*dbi.QueryColumn, rows []map[string]any) ([]*dbi.QueryColumn, []map[string]any, error)

	// HasRules 该库是否配置了任一保护面（db.table / db.column 对象策略）。
	// 调用方据此决定要不要为这一步付解析/视图展开开销。
	HasRules(ctx context.Context, dbId uint64) (bool, error)

	// AssertTablesAllowed 判定这些表当前账号是否可访问，命中保护名单返回业务错误
	AssertTablesAllowed(ctx context.Context, dbId uint64, tables []string) error

	// VisibleTables 过滤出当前账号「可见」的表（表清单 / 资源树 / SQL 补全）
	VisibleTables(ctx context.Context, dbId uint64, tables []string) ([]string, error)

	// AssertStatementAllowed 语句级入口：表判定 + 不可解析语句的盲区处理
	AssertStatementAllowed(ctx context.Context, dbId uint64, tables []string, resolvable bool, refs []ColumnRef) error

	// RowFilters 这些表命中的行级谓词（db.row）；无法安全改写的调用方必须拒绝执行
	RowFilters(ctx context.Context, dbId uint64, tables []string) (map[string][]string, error)
	// HasRowRules 该库是否配置了任一行级谓词（不可解析语句的 fail-closed 依据）
	HasRowRules(ctx context.Context, dbId uint64) (bool, error)
}

// 同一份实现同时满足三个窄接口：数据面与配置面共用一份作用域缓存，
// 分成三个组件注册会让容器里出现三份实例，缓存失效口径从此各走各的。
var (
	_ TableAclGate      = (*tableAclAppImpl)(nil)
	_ TableAclAdmin     = (*tableAclAppImpl)(nil)
	_ ColumnAclAdmin    = (*tableAclAppImpl)(nil)
	_ ViewScopeExpander = (*tableAclAppImpl)(nil)
)

type tableAclAppImpl struct {
	accessApp accessapp.Access          `inject:"T"`
	policyApp accessapp.PolicyRecordApp `inject:"T"`
	dbRepo    dbCodeReader              `inject:"T"`
	tagApp    tagPathReader             `inject:"T"`

	scopeMu    sync.RWMutex
	scopeCache map[uint64]cachedPolicyScope

	// viewCache 每库视图名清单的短 TTL 缓存（展开依赖时复用，见 view_scope.go）
	viewCacheMu sync.Mutex
	viewCache   map[string]viewNamesEntry
}

// NewTableAclApp 装配入口：依赖由 IOC 按窄接口注入。
//
// 返回 any 而非某个接口：IOC 按**动态类型**注册组件，消费者按各自需要的窄接口注入，
// 这样才能只有一个实例同时充当闸门与两个配置面。
func NewTableAclApp() any {
	return new(tableAclAppImpl)
}

// GetTableAclGate 取已装配的数据面闸门。
//
// 未装配时 ioc.Get 直接 panic：装配是启动期硬前置，返回 nil 等于让调用方按
// 「没有保护配置」放行——那正是保护被静默摘掉的路径，宁可启动就炸。
func GetTableAclGate() TableAclGate {
	return ioc.Get[TableAclGate]()
}

// GetTableAclAdmin 取已装配的表级配置面。
func GetTableAclAdmin() TableAclAdmin {
	return ioc.Get[TableAclAdmin]()
}

// GetColumnAclAdmin 取已装配的列级配置面。
func GetColumnAclAdmin() ColumnAclAdmin {
	return ioc.Get[ColumnAclAdmin]()
}

// errAclNotReady 判定依赖未装配时的统一错误：宁可报错也不能按「无规则」放行。
func errAclNotReady() error {
	return errorx.NewBiz("acl policy dependency is not initialized")
}

// AssertDumpTablesAllowed 导出前的表/列权限判定（**唯一入口**）。
//
// 抽成显式函数而不是在调用点直接调 AssertWholeTableAllowed：它是「任何导出形态
// （含仅结构）都必须先过」的硬边界，写成单点后源码顺序守卫才有明确锚点。
func AssertDumpTablesAllowed(ctx context.Context, acl TableAclGate, dbId uint64, tables []string) error {
	if acl == nil {
		return errAclNotReady()
	}
	if err := acl.AssertTablesAllowed(ctx, dbId, tables); err != nil {
		return err
	}
	return acl.AssertWholeTableAllowed(ctx, dbId, tables)
}

// aclIdentifierTrim 标识符两侧可剥离的空白与引用符集合。
// 单引号也纳入：部分方言/历史配置会把标识符写成单引号形式，不剥掉就会配了匹配不上。
const aclIdentifierTrim = " \t\r\n`\"'[]"

// aclTableKey 表名归一化：去空白、去引号/中括号、去 schema 前缀、转小写。
//
// 判定与配置写入必须共用这一个函数：保存时按原文去重、判定按另一种归一口径，
// 就会出现「同名两条规则」或「配了却匹配不上」。
func aclTableKey(table string) string {
	table = strings.Trim(table, aclIdentifierTrim)
	if idx := strings.LastIndex(table, "."); idx >= 0 {
		table = table[idx+1:]
	}
	table = strings.Trim(table, aclIdentifierTrim)
	return strings.ToLower(table)
}

// aclColumnKey 列名归一化（只做大小写与空白/引号剥离，列名本身不剥点）
func aclColumnKey(column string) string {
	return strings.ToLower(strings.Trim(column, aclIdentifierTrim))
}

// aclColumnPattern 列策略的结构化模式：表名 + 列名（JSON 字段表）
func aclColumnPattern(table, column string) accessentity.PatternFields {
	return accessentity.PatternFields{"table": table, "column": column}
}

// aclTableKeys 批量归一化表名并去重。
//
// 数据面拿到的表名可能来自 AST（带 schema/引号）或调用方手工输入；策略侧的模式统一是
// 裸表名。两者必须在进入策略引擎前收敛到同一口径，否则 schema 前缀会成为
// 「配了列/行规则却匹配不上」的绕过面。
func aclTableKeys(tables []string) []string {
	keys := make([]string, 0, len(tables))
	seen := make(map[string]struct{}, len(tables))
	for _, table := range tables {
		key := aclTableKey(table)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	return keys
}

// NormalizeTableName 表名归一化入口（对象种类注册与数据面共用）。
func NormalizeTableName(table string) string {
	return aclTableKey(table)
}

// NormalizeColumnName 列名归一化入口。
func NormalizeColumnName(column string) string {
	return aclColumnKey(column)
}

// NormalizeColumnObject 列对象名归一化：支持「表名.列名」与无表归属的裸列名。
//
// 两侧分别按表/列口径处理（表侧去 schema 与引号），使通用策略页输入的
// schema 限定模式与 ACL 配置面保存的模式落到同一个键上。
func NormalizeColumnObject(name string) string {
	name = strings.TrimSpace(name)
	idx := strings.LastIndex(name, ".")
	if idx < 0 {
		return aclColumnKey(name)
	}
	return aclTableKey(name[:idx]) + "." + aclColumnKey(name[idx+1:])
}

// ListByDb 某库的表级规则
func (a *tableAclAppImpl) ListByDb(ctx context.Context, dbId uint64) ([]*dto.TableAclVO, error) {
	db, err := a.dbRepo.GetById(dbId, "code")
	if err != nil {
		return nil, err
	}
	if db == nil || db.Code == "" {
		return []*dto.TableAclVO{}, nil
	}
	records, err := a.policyApp.ListByScope(ctx, int8(tagentity.TagTypeDb), db.Code, AccessKindDbTable)
	if err != nil {
		return nil, err
	}
	res := make([]*dto.TableAclVO, 0, len(records))
	for _, record := range records {
		res = append(res, toTableAclVO(dbId, record))
	}
	return res, nil
}

// GetTableAcl 按 id 取一条表级规则
func (a *tableAclAppImpl) GetTableAcl(ctx context.Context, id uint64) (*dto.TableAclVO, error) {
	record, err := a.policyApp.GetById(id)
	if err != nil {
		return nil, err
	}
	if record == nil || record.ObjectKind != AccessKindDbTable {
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
	return toTableAclVO(dbId, record), nil
}

// SaveAcl 保存表级规则：同一库同一张表只保留一条（旧的 ACL 语义）
func (a *tableAclAppImpl) SaveAcl(ctx context.Context, acl *dto.TableAclVO) error {
	if acl == nil {
		return errorx.NewBiz("acl cannot be empty")
	}
	// 表单契约：effect 0 缺省按 deny 处理（历史前端只传 1/2 时也兼容）；其余未知值拒绝。
	effect := accessentity.EffectDeny
	switch acl.Effect {
	case 0, dto.AclEffectDeny:
	case dto.AclEffectAllow:
		effect = accessentity.EffectAllow
	default:
		return errorx.NewBiz("effect must be 1 (deny) or 2 (allow)")
	}
	table := aclTableKey(acl.Table)
	if table == "" {
		return errorx.NewBiz("table name cannot be empty")
	}
	db, err := a.dbRepo.GetById(acl.DbId, "code")
	if err != nil {
		return err
	}
	if db == nil || db.Code == "" {
		return errorx.NewBiz("db not found")
	}
	// 更新时先校验归属：策略表现在同时承载 mongo/es 等其它种类，
	// 只凭 id 直接写会把别的资源/别的库的规则改掉。
	if acl.Id != 0 {
		existing, err := a.policyApp.GetById(acl.Id)
		if err != nil {
			return err
		}
		if existing == nil || existing.ObjectKind != AccessKindDbTable || existing.ScopeRef != db.Code {
			return errorx.NewBiz("table acl rule does not belong to this db")
		}
	}
	// 同一库同一张表只保留一条。顺序必须是「先保存新规则，再清理冲突旧规则」：
	// 先删后写会在校验或写库失败时把已有保护静默摘掉；写成功后再清理，最多短暂并存，
	// 且 deny-overrides 语义下并存不会造成漏放。
	// 更新分支同样要清冲突记录，否则改表名会留下两条等价规则。
	records, err := a.policyApp.ListByScope(ctx, int8(tagentity.TagTypeDb), db.Code, AccessKindDbTable)
	if err != nil {
		return err
	}
	if err := a.policyApp.Save(ctx, aclPolicyRecord(acl.Id, db.Code, AccessKindDbTable, accessentity.PatternFields{"table": table}, effect, acl.RoleIds, acl.Remark)); err != nil {
		return err
	}
	for _, record := range records {
		if record.Id == acl.Id || !tablePatternMatches(record, table) {
			continue
		}
		if err := a.policyApp.Delete(ctx, record.Id); err != nil {
			return err
		}
	}
	return nil
}

// tablePatternMatches 旧模式是否与已归一化的表名指向同一张表。
// 通用策略页写入的规则可能带 schema/引号/大小写，必须按 ACL 归一化口径判等，
// 否则会留下两条命中同一张表的等价规则。
func tablePatternMatches(record *accessentity.PolicyRecord, table string) bool {
	if record == nil {
		return false
	}
	return aclTableKey(record.Pattern.Get("table")) == table
}

// DeleteAcl 删除表级规则
func (a *tableAclAppImpl) DeleteAcl(ctx context.Context, id uint64) error {
	record, err := a.policyApp.GetById(id)
	if err != nil {
		return err
	}
	if record == nil || record.ObjectKind != AccessKindDbTable {
		return nil
	}
	return a.policyApp.Delete(ctx, id)
}

// HasRules 该库是否配置了任一保护面
func (a *tableAclAppImpl) HasRules(ctx context.Context, dbId uint64) (bool, error) {
	if dbId == 0 {
		return false, nil
	}
	if a.accessApp == nil || a.dbRepo == nil {
		return false, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return false, err
	}
	return a.accessApp.HasObjectPolicies(ctx, scope, AccessKindDbTable, AccessKindDbColumn, AccessKindDbRow)
}

// RowFilters 行级谓词：表名 → 谓词列表（db.row 策略）
func (a *tableAclAppImpl) RowFilters(ctx context.Context, dbId uint64, tables []string) (map[string][]string, error) {
	if dbId == 0 || len(tables) == 0 {
		return nil, nil
	}
	if a.accessApp == nil {
		return nil, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return nil, err
	}
	// 行策略的模式是裸表名：先与列/表规则收敛到同一归一化口径，
	// 否则 `SELECT * FROM public.t_order` 会因 schema 前缀匹配不上而绕过行过滤。
	return a.accessApp.RowFilters(ctx, scope, AccessKindDbRow, accessentity.ActionAccess, aclTableKeys(tables))
}

// HasRowRules 该库是否存在行级谓词
func (a *tableAclAppImpl) HasRowRules(ctx context.Context, dbId uint64) (bool, error) {
	if dbId == 0 {
		return false, nil
	}
	if a.accessApp == nil {
		return false, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return false, err
	}
	return a.accessApp.HasObjectPolicies(ctx, scope, AccessKindDbRow)
}

// AssertTablesAllowed 表级判定：任一表被拒绝即整体拒绝
func (a *tableAclAppImpl) AssertTablesAllowed(ctx context.Context, dbId uint64, tables []string) error {
	if dbId == 0 || len(tables) == 0 {
		return nil
	}
	if a.accessApp == nil {
		return errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return err
	}
	objects := policyTableObjects(scope, tables)
	if len(objects) == 0 {
		return nil
	}
	verdicts := a.accessApp.DecideAll(ctx, objects)
	for i := range verdicts {
		verdict := verdicts[i]
		if verdict.Allowed {
			continue
		}
		switch verdict.Reason {
		case accessentity.ReasonPolicyDeny, accessentity.ReasonDefaultDeny:
			return errorx.NewBizI(ctx, imsg.ErrTableAccessDenied, "table", objects[i].Name)
		default:
			return accessapp.VerdictError(ctx, verdict)
		}
	}
	return nil
}

// VisibleTables 过滤不可见的表（拒绝的表继续出现在清单里会让人写出必然被拒的语句）
func (a *tableAclAppImpl) VisibleTables(ctx context.Context, dbId uint64, tables []string) ([]string, error) {
	if dbId == 0 || len(tables) == 0 {
		return tables, nil
	}
	if a.accessApp == nil {
		return nil, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbId)
	if err != nil {
		return nil, err
	}
	objects := policyTableObjects(scope, tables)
	if len(objects) == 0 {
		return tables, nil
	}
	verdicts := a.accessApp.DecideAll(ctx, objects)
	kept := make([]string, 0, len(tables))
	objectIdx := 0
	for _, table := range tables {
		if aclTableKey(table) == "" {
			kept = append(kept, table)
			continue
		}
		verdict := verdicts[objectIdx]
		objectIdx++
		switch verdict.Reason {
		case accessentity.ReasonPolicyDeny, accessentity.ReasonDefaultDeny:
			continue
		case accessentity.ReasonIndeterminate, accessentity.ReasonScopeDeny:
			return nil, accessapp.VerdictError(ctx, verdict)
		}
		kept = append(kept, table)
	}
	return kept, nil
}

// AssertStatementAllowed 语句级判定：先看表引用可信度，再走表级与列级判定。
//
// 表引用不可静态确定（resolvable=false）时放行执行：否则 PL/SQL 块、CTE、表函数等
// 日常形态会被整库挡死。但判定不放空——清单里看得见的部分照常判，盲区里的被保护列
// 由出口侧按列名兜底遮盖（DeniedPolicyColumns / DeniedColumns）。
func (a *tableAclAppImpl) AssertStatementAllowed(ctx context.Context, dbId uint64, tables []string, resolvable bool, refs []ColumnRef) error {
	if dbId == 0 {
		return nil
	}
	protected, err := a.HasRules(ctx, dbId)
	if err != nil {
		// 规则读不出来不能当成「没有规则」：那正是保护被摘掉的路径
		return err
	}
	if !resolvable && protected {
		logx.WarnfContext(ctx, "table acl: table references cannot be statically determined; allowing with name-based column masking (dbId=%d)", dbId)
	}
	if err := a.AssertTablesAllowed(ctx, dbId, tables); err != nil {
		return err
	}
	return a.AssertColumnsAllowed(ctx, dbId, tables, refs)
}

// aclPolicyRecord 构造策略记录：编码作用域 + exact 匹配 + 角色/全员主体。
// pattern 是结构化字段表（db.table = {table}；db.column = {table, column}），
// JSON 序列化由 PolicyRecord.Pattern 的 serializer 完成。
func aclPolicyRecord(id uint64, dbCode, kind string, pattern accessentity.PatternFields, effect accessentity.Effect, roleIds []uint64, remark string) *accessentity.PolicyRecord {
	record := &accessentity.PolicyRecord{
		ScopeType:  int8(tagentity.TagTypeDb),
		ScopeRef:   dbCode,
		ObjectKind: kind,
		Pattern:    pattern,
		Matcher:    accessentity.MatchExact,
		Effect:     effect,
		Remark:     remark,
	}
	record.Id = id
	if len(roleIds) == 0 {
		// 空角色 = 所有账号：统一为 all 主体，不用空集表达（空集在策略语义里是不命中）
		record.SubjectType = string(accessentity.SubjectAll)
	} else {
		record.SubjectType = string(accessentity.SubjectRole)
		record.SubjectIds = roleIds
	}
	return record
}

// aclSubjectRoles 从策略记录反解角色 id（all 主体返回空列表，与既有前端契约一致）
func aclSubjectRoles(record *accessentity.PolicyRecord) []uint64 {
	if accessentity.SubjectType(record.SubjectType) != accessentity.SubjectRole {
		return nil
	}
	roleIds := make([]uint64, 0, len(record.SubjectIds))
	roleIds = append(roleIds, record.SubjectIds...)
	return roleIds
}

func toTableAclVO(dbId uint64, record *accessentity.PolicyRecord) *dto.TableAclVO {
	effect := dto.AclEffectDeny
	if record.Effect == accessentity.EffectAllow {
		effect = dto.AclEffectAllow
	}
	return &dto.TableAclVO{
		Id:      record.Id,
		DbId:    dbId,
		Table:   record.Pattern.Get("table"),
		Effect:  effect,
		RoleIds: aclSubjectRoles(record),
		Remark:  record.Remark,
	}
}

func toColumnAclVO(dbId uint64, record *accessentity.PolicyRecord) *dto.ColumnAclVO {
	return &dto.ColumnAclVO{
		Id:      record.Id,
		DbId:    dbId,
		Table:   record.Pattern.Get("table"),
		Column:  record.Pattern.Get("column"),
		RoleIds: aclSubjectRoles(record),
		Remark:  record.Remark,
	}
}
