package mask

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mayfly-go/internal/db/config"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	sqlbase "mayfly-go/internal/db/dbm/sqlparser/base"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/domain/entity"
	masksvc "mayfly-go/internal/db/domain/mask"
	"mayfly-go/internal/db/domain/repository"
	sysapp "mayfly-go/internal/sys/application"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/jsonx"
	"mayfly-go/pkg/utils/stringx"
)

// MaskEngine 通用脱敏引擎：提供脱敏能力供任意模块使用（不局限于数据库查询场景）。
// 其他模块只需注入 MaskEngine 即可复用脱敏规则与脱敏逻辑。
type MaskEngine interface {
	// MaskValue 对单个值执行脱敏，返回脱敏后的值。
	// nil值原样返回nil；字符串值按命中算法脱敏后返回string；
	// 数值/布尔等非字符串输入会先转为字符串再脱敏，返回类型为string。
	// instanceCode: 数据库实例 code；dbCode: 数据库资源稳定 code；db/table/column: 列的上下文定位。
	// 未启用脱敏/账号豁免/无规则命中时返回原值(nil error)。
	MaskValue(ctx context.Context, instanceCode string, dbCode, db, table, column string, value any) (any, error)

	// MaskRowMap 对map结构的一行数据执行脱敏（就地修改map中的值）。
	// instanceCode: 数据库实例 code；dbCode: 数据库资源稳定 code；db/table: 表级上下文。
	// 未启用脱敏/账号豁免时不做任何修改。
	MaskRowMap(ctx context.Context, instanceCode string, dbCode, db, table string, row map[string]any) error

	// BuildStmtRowMasker 根据解析后的stmt与查询结果列构建行脱敏器
	// 未启用脱敏/账号豁免/无规则命中时返回(nil, nil)；
	// 脱敏计划构建失败时按MaskFailClosed配置：阻断查询返回错误（fail-close）或降级为不脱敏（fail-open）
	BuildStmtRowMasker(ctx context.Context, dbConn *dbi.DbConn, stmt sqlstmt.Stmt, columns []*dbi.QueryColumn) (*masksvc.RowMasker, error)

	// BuildQueryRowMasker 根据sql与查询结果列构建行脱敏器（内部解析sql），供AI工具等未预解析场景使用
	// 错误语义同BuildStmtRowMasker
	BuildQueryRowMasker(ctx context.Context, dbConn *dbi.DbConn, sql string, columns []*dbi.QueryColumn) (*masksvc.RowMasker, error)

	// BuildTableColumnMasker 为「已知单表与列清单」的整表读取场景构建行脱敏器（如数据库 dump/导出）。
	//
	// 该场景没有 SELECT 语句可解析（导出侧是 SELECT * FROM table 逐表遍历），因此不能复用依赖语句血缘的
	// BuildStmtRowMasker，而是直接以 (db, table, column) 三元组解析规则；启用开关/豁免角色/fail-close
	// 与另外两个入口走同一条链路，禁止在本方法里重写一遍判定。
	// 未启用脱敏/账号豁免/无规则命中时返回 (nil, nil)
	BuildTableColumnMasker(ctx context.Context, dbConn *dbi.DbConn, db, table string, columns []string) (*masksvc.RowMasker, error)
}

// MaskRuleApp 脱敏规则与列标签的管理（CRUD），供API层调用。
type MaskRuleApp interface {
	base.App[*entity.DbMaskRule]

	// GetRulePageList 分页获取脱敏规则
	GetRulePageList(ctx context.Context, condition *entity.DbMaskRuleQuery, orderBy ...string) (*model.PageResult[*entity.DbMaskRule], error)

	// SaveRule 保存脱敏规则
	SaveRule(ctx context.Context, rule *entity.DbMaskRule) error

	// DeleteRule 删除脱敏规则
	DeleteRule(ctx context.Context, id uint64) error

	// GetTagPageList 分页获取列标签
	GetTagPageList(ctx context.Context, condition *entity.DbMaskColumnQuery, orderBy ...string) (*model.PageResult[*entity.DbMaskColumn], error)

	// GetTagById 根据id获取列标签
	GetTagById(ctx context.Context, id uint64) (*entity.DbMaskColumn, error)

	// SaveTag 保存列标签
	SaveTag(ctx context.Context, tag *entity.DbMaskColumn) error

	// DeleteTag 删除列标签
	DeleteTag(ctx context.Context, id uint64) error
}

// MaskApp 脱敏应用门面：组合通用脱敏引擎 + 规则管理，保持向后兼容。
// 新代码推荐按职责注入 MaskEngine 或 MaskRuleApp，而非 MaskApp。
type MaskApp interface {
	MaskEngine
	MaskRuleApp
}

var _ MaskApp = (*MaskAppImpl)(nil)

type MaskAppImpl struct {
	base.AppImpl[*entity.DbMaskRule, repository.MaskRule]

	maskRuleRepo   repository.MaskRule   `inject:"T"`
	maskColumnRepo repository.MaskColumn `inject:"T"`
	roleApp        sysapp.Role           `inject:"T"`

	planCache planCache
}

// planCache 脱敏计划缓存：规则全局生效 + 列标签按实例生效
// 任一规则/列标签变更时主动失效，并设置TTL兜底（防直接改库绕过失效逻辑）
type planCache struct {
	mu         sync.RWMutex
	plans      map[string]*planCacheEntry
	exempts    map[uint64]time.Time // 豁免账号正结果缓存
	notExempts map[uint64]time.Time // 非豁免账号负结果缓存（避免反复查角色）
	version    int64                // 变更版本号
	ttl        time.Duration
}

type planCacheEntry struct {
	plan     *masksvc.Plan
	version  int64
	expireAt time.Time
}

const (
	planCacheTtl   = time.Minute
	exemptCacheTtl = 5 * time.Minute
)

var errInvalidColumnTagIdentity = errors.New("invalid mask column tag identity")

// getPlan 获取指定实例的脱敏计划，优先读缓存。
// 构建失败时按MaskFailClosed配置：fail-close上抛错误阻断本次查询，
// fail-open（默认）降级为不脱敏，避免系统库抖动阻断正常查询
func (m *MaskAppImpl) getPlan(ctx context.Context, instanceCode string) (*masksvc.Plan, error) {
	m.planCache.mu.RLock()
	entry, ok := m.planCache.plans[instanceCode]
	version := m.planCache.version
	m.planCache.mu.RUnlock()

	if ok && entry.version == version && time.Now().Before(entry.expireAt) {
		return entry.plan, nil
	}

	plan, err := m.buildPlan(ctx, instanceCode)
	if err != nil {
		// 残缺的数据库级标签无法证明归属，任何配置下都必须阻断，不能降级为明文。
		if errors.Is(err, errInvalidColumnTagIdentity) {
			return nil, errorx.NewBizf("invalid mask column tag identity, query blocked: %s", err.Error())
		}
		if config.GetDbms(ctx).MaskFailClosed {
			return nil, errorx.NewBizf("mask plan build failed, query blocked by maskFailClosed: %s", err.Error())
		}
		logx.ErrorfContext(ctx, "build mask plan failed, masking disabled for instance %s: %s", instanceCode, err.Error())
		return nil, nil
	}

	m.planCache.mu.Lock()
	// IOC以new()创建实例，planCache为零值，懒初始化防nil map写入panic
	if m.planCache.plans == nil {
		m.planCache.plans = make(map[string]*planCacheEntry)
	}
	// 零值 ttl 会让 expireAt 恒为当前时刻（缓存永不命中），此处惰性补上默认值
	if m.planCache.ttl <= 0 {
		m.planCache.ttl = planCacheTtl
	}
	m.planCache.plans[instanceCode] = &planCacheEntry{plan: plan, version: version, expireAt: time.Now().Add(m.planCache.ttl)}
	m.planCache.mu.Unlock()
	return plan, nil
}

// invalidate 规则/列标签变更时使缓存失效
func (m *MaskAppImpl) invalidate() {
	m.planCache.mu.Lock()
	defer m.planCache.mu.Unlock()
	m.planCache.version++
	m.planCache.plans = make(map[string]*planCacheEntry)
	m.planCache.exempts = make(map[uint64]time.Time)
	m.planCache.notExempts = make(map[uint64]time.Time)
}

// buildPlan 加载规则与列标签并构建脱敏计划
func (m *MaskAppImpl) buildPlan(ctx context.Context, instanceCode string) (*masksvc.Plan, error) {
	ruleEntities, err := m.maskRuleRepo.ListEnabled(ctx)
	if err != nil {
		return nil, err
	}
	tags, err := m.maskColumnRepo.ListByInstance(ctx, instanceCode)
	if err != nil {
		return nil, err
	}

	// 权重降序排列，权重相同时按id升序保证稳定
	sortMaskRules(ruleEntities)

	rules := make([]*masksvc.Rule, 0, len(ruleEntities))
	for _, re := range ruleEntities {
		alg, err := masksvc.Get(re.Algorithm)
		if err != nil {
			// 算法未注册的规则跳过，不影响其他规则
			logx.ErrorfContext(ctx, "skip mask rule %s: %s", re.Name, err.Error())
			continue
		}
		params, err := parseMaskParams(re.Params)
		if err != nil {
			logx.ErrorfContext(ctx, "skip mask rule %s: %s", re.Name, err.Error())
			continue
		}
		rules = append(rules, &masksvc.Rule{
			Name:      re.Name,
			MatchType: masksvc.MatchType(re.MatchType),
			Pattern:   re.Pattern,
			Algorithm: alg,
			Params:    params,
		})
	}

	tagRules := make(map[uint64]*masksvc.Rule, 0)
	columnTags := make([]*masksvc.ColumnTag, 0, len(tags))
	for _, te := range tags {
		if te.DbName != "" && te.DbCode == "" {
			return nil, fmt.Errorf("%w: tag %d has dbName %q but no dbCode", errInvalidColumnTagIdentity, te.Id, te.DbName)
		}
		tag, err := m.toMaskColumnTag(ctx, te, tagRules)
		if err != nil {
			logx.ErrorfContext(ctx, "skip mask column tag %d: %s", te.Id, err.Error())
			continue
		}
		columnTags = append(columnTags, tag)
	}
	return masksvc.NewPlan(rules, columnTags)
}

// sortMaskRules 权重降序
func sortMaskRules(rules []*entity.DbMaskRule) {
	for i := 0; i < len(rules); i++ {
		for j := i + 1; j < len(rules); j++ {
			if rules[j].Weight > rules[i].Weight || (rules[j].Weight == rules[i].Weight && rules[j].Id < rules[i].Id) {
				rules[i], rules[j] = rules[j], rules[i]
			}
		}
	}
}

// toMaskColumnTag 实体转领域列标签，解析绑定的规则或直接指定的算法
func (m *MaskAppImpl) toMaskColumnTag(ctx context.Context, te *entity.DbMaskColumn, tagRules map[uint64]*masksvc.Rule) (*masksvc.ColumnTag, error) {
	tag := &masksvc.ColumnTag{
		DbCode:     te.DbCode,
		DbName:     te.DbName,
		TableName:  te.MatchTable,
		ColumnName: te.ColumnName,
		Action:     masksvc.TagAction(te.Action),
	}
	if te.Action == entity.MaskColumnActionExempt {
		return tag, nil
	}

	// 解析算法：直接指定的算法优先，其次绑定规则
	params, err := parseMaskParams(te.Params)
	if err != nil {
		return nil, err
	}
	if te.Algorithm != "" {
		alg, err := masksvc.Get(te.Algorithm)
		if err != nil {
			return nil, err
		}
		tag.Algorithm = alg
		tag.Params = params
		return tag, nil
	}

	if te.RuleId > 0 {
		rule, ok := tagRules[te.RuleId]
		if !ok {
			re, err := m.maskRuleRepo.GetById(ctx, te.RuleId)
			if err != nil {
				return nil, err
			}
			alg, err := masksvc.Get(re.Algorithm)
			if err != nil {
				return nil, err
			}
			ruleParams, err := parseMaskParams(re.Params)
			if err != nil {
				return nil, err
			}
			rule = &masksvc.Rule{Name: re.Name, MatchType: masksvc.MatchType(re.MatchType), Pattern: re.Pattern, Algorithm: alg, Params: ruleParams}
			tagRules[te.RuleId] = rule
		}
		tag.Algorithm = rule.Algorithm
		// 标签自身参数优先于规则参数
		if len(params) > 0 {
			tag.Params = params
		} else {
			tag.Params = rule.Params
		}
		return tag, nil
	}

	return nil, errorx.NewBizf("mask column tag has neither algorithm nor rule")
}

// parseMaskParams 解析算法参数json
func parseMaskParams(paramsJson string) (masksvc.Params, error) {
	paramsJson = stringx.Trim(paramsJson)
	if paramsJson == "" {
		return masksvc.Params{}, nil
	}
	m, err := jsonx.ToMapByStr(paramsJson)
	if err != nil {
		return nil, errorx.NewBizf("invalid mask params json: %s", err.Error())
	}
	params := make(masksvc.Params, len(m))
	for k, v := range m {
		params[k] = v
	}
	return params, nil
}

// isExemptAccount 判断当前登录账号是否命中脱敏豁免角色（正/负结果均缓存，避免高频查询反复查角色）
func (m *MaskAppImpl) isExemptAccount(ctx context.Context, accountId uint64) bool {
	exemptRoleIds := config.GetDbms(ctx).MaskExemptRoleIds
	if len(exemptRoleIds) == 0 || accountId == 0 {
		return false
	}

	m.planCache.mu.RLock()
	if exp, ok := m.planCache.exempts[accountId]; ok && time.Now().Before(exp) {
		m.planCache.mu.RUnlock()
		return true
	}
	if exp, ok := m.planCache.notExempts[accountId]; ok && time.Now().Before(exp) {
		m.planCache.mu.RUnlock()
		return false
	}
	m.planCache.mu.RUnlock()

	accountRoles, err := m.roleApp.GetAccountRoles(ctx, accountId)
	if err != nil {
		logx.ErrorfContext(ctx, "get account roles for mask exempt failed: %s", err.Error())
		return false
	}
	exempt := false
	for _, ar := range accountRoles {
		if collx.ArrayContains(exemptRoleIds, ar.RoleId) {
			exempt = true
			break
		}
	}
	expireAt := time.Now().Add(exemptCacheTtl)
	m.planCache.mu.Lock()
	if m.planCache.exempts == nil {
		m.planCache.exempts = make(map[uint64]time.Time)
	}
	if m.planCache.notExempts == nil {
		m.planCache.notExempts = make(map[uint64]time.Time)
	}
	if exempt {
		m.planCache.exempts[accountId] = expireAt
	} else {
		m.planCache.notExempts[accountId] = expireAt
	}
	m.planCache.mu.Unlock()
	return exempt
}

// BuildStmtRowMasker 根据解析后的stmt与查询结果列构建行脱敏器
func (m *MaskAppImpl) BuildStmtRowMasker(ctx context.Context, dbConn *dbi.DbConn, stmt sqlstmt.Stmt, columns []*dbi.QueryColumn) (*masksvc.RowMasker, error) {
	if dbConn == nil || dbConn.Info == nil || len(columns) == 0 {
		return nil, nil
	}
	return m.buildRowMasker(ctx, dbConn, stmt, columns)
}

// BuildQueryRowMasker 根据sql与查询结果列构建行脱敏器（内部解析sql）
func (m *MaskAppImpl) BuildQueryRowMasker(ctx context.Context, dbConn *dbi.DbConn, sql string, columns []*dbi.QueryColumn) (*masksvc.RowMasker, error) {
	if dbConn == nil || dbConn.Info == nil || len(columns) == 0 {
		return nil, nil
	}
	stmt, _ := dbConn.GetDialect().GetSQLParser().Parse(sql)
	return m.buildRowMasker(ctx, dbConn, stmt, columns)
}

// buildRowMasker 构建行脱敏器核心逻辑
func (m *MaskAppImpl) buildRowMasker(ctx context.Context, dbConn *dbi.DbConn, stmt sqlstmt.Stmt, columns []*dbi.QueryColumn) (*masksvc.RowMasker, error) {
	plan, err := m.maskPlanForQuery(ctx, dbConn)
	if err != nil || plan == nil || plan.Empty() {
		return nil, err
	}

	config := dbConn.LexConfig()
	resolver := newMaskViewResolver(ctx, dbConn, dbConn.GetDialect().GetSQLParser(), config)
	return buildRowMaskerFromPlan(plan, dbConn.Info.DbCode, dbConn.Info.Database, stmt, columns, dbConn.GetDialect().GetSQLParser(), config, resolver), nil
}

// BuildTableColumnMasker 为整表导出场景构建行脱敏器（无 SELECT 语句可解析，按 库/表/列 直接解析规则）
func (m *MaskAppImpl) BuildTableColumnMasker(ctx context.Context, dbConn *dbi.DbConn, db, table string, columns []string) (*masksvc.RowMasker, error) {
	plan, err := m.maskPlanForQuery(ctx, dbConn)
	if err != nil || plan == nil || len(columns) == 0 {
		return nil, err
	}

	// tableOf 传 nil、tables 只给当前一张表：列归属未锁定，按表名列表逐个尝试，
	// 这正是「整表导出」应有的口径（一列只可能属于这一张表）；markMasked 不需要，
	// 因为导出产物没有前端列头可标记。导出入参可能是库位 locator，统一还原为物理库名。
	database, _ := dbi.ParseLocator(dbConn.Info.Type, db)
	if database == "" {
		database = dbConn.Info.Database
	}
	return masksvc.NewRowMasker(plan, dbConn.Info.DbCode, database, []string{table}, nil, columns, nil, nil), nil
}

// maskPlanForQuery 单点收敛「本次请求要不要脱敏」的三道前置判定：未启用、账号豁免、无规则。
//
// 返回 (nil, nil) 表示本次无需脱敏（不是错误）；返回 error 表示脱敏计划不可用，
// 调用方必须阻断当次操作（fail-close 口径与 config.MaskFailClosed 一致，由 getPlan 统一给出）。
// 三个入口（stmt/query/table）共用此函数，避免任一入口漏掉豁免角色或降级判定
func (m *MaskAppImpl) maskPlanForQuery(ctx context.Context, dbConn *dbi.DbConn) (*masksvc.Plan, error) {
	if dbConn == nil || dbConn.Info == nil || !config.GetDbms(ctx).MaskEnabled {
		return nil, nil
	}

	// 账号命中豁免角色则不脱敏
	if account := contextx.GetLoginAccount(ctx); account != nil && m.isExemptAccount(ctx, account.Id) {
		return nil, nil
	}

	plan, err := m.getPlan(ctx, dbConn.Info.InstanceCode)
	if err != nil {
		return nil, err
	}
	if plan.Empty() {
		return nil, nil
	}
	return plan, nil
}

// MaskValue 对单个值执行脱敏（通用能力，任意模块可调用）。
// 未启用脱敏/账号豁免/无规则命中时返回原值。
func (m *MaskAppImpl) MaskValue(ctx context.Context, instanceCode string, dbCode, db, table, column string, value any) (any, error) {
	if !config.GetDbms(ctx).MaskEnabled {
		return value, nil
	}
	if account := contextx.GetLoginAccount(ctx); account != nil && m.isExemptAccount(ctx, account.Id) {
		return value, nil
	}
	plan, err := m.getPlan(ctx, instanceCode)
	if err != nil {
		return nil, err
	}
	if plan == nil || plan.Empty() {
		return value, nil
	}
	return plan.MaskValue(dbCode, db, table, column, value), nil
}

// MaskRowMap 对map结构的一行数据执行脱敏（就地修改map中的值）。
// 未启用脱敏/账号豁免时不做任何修改。
func (m *MaskAppImpl) MaskRowMap(ctx context.Context, instanceCode string, dbCode, db, table string, row map[string]any) error {
	if !config.GetDbms(ctx).MaskEnabled || len(row) == 0 {
		return nil
	}
	if account := contextx.GetLoginAccount(ctx); account != nil && m.isExemptAccount(ctx, account.Id) {
		return nil
	}
	plan, err := m.getPlan(ctx, instanceCode)
	if err != nil {
		return err
	}
	if plan == nil || plan.Empty() {
		return nil
	}
	for column, value := range row {
		row[column] = plan.MaskValue(dbCode, db, table, column, value)
	}
	return nil
}

// maxMaskLineageDepth 派生表血缘递归解析的最大深度限制，防恶意深嵌套SQL过度解析
const maxMaskLineageDepth = 5

// queryLineage 一条SELECT语句的列级血缘：描述各结果列到源表/源列的映射关系
// （含派生表别名到其输出列血缘的映射，支持外层限定列跨层归属）
type queryLineage struct {
	refs          map[string]exprColRef            // 血缘条目：结果列key -> 源引用
	tables        []string                         // FROM/JOIN解析出的真实表名（含星号展开的通配来源表）
	aliasToTable  map[string]string                // 表别名/表名(小写) -> 真实表名
	derivedOf     map[string]map[string]exprColRef // 派生表别名(小写) -> 该表输出列血缘
	derivedStar   map[string][]string              // 派生表/CTE别名(小写) -> 星号展开的来源表列表
	starTables    []string                         // 本层星号展开的来源表列表（本层作为派生表被引用时供外层建立通配血缘）
	outputColumns []string                         // 已知输出列顺序，用于 CTE 列清单重命名
	ctes          map[string]*queryLineage         // 当前作用域可见的 CTE
	config        tokenizer.DialectConfig          // 词法配置，供 CTE 文本切分使用
	unknown       bool                             // 存在无法解析的血缘来源，结果列需保守完整遮盖
	recursive     bool                             // 递归 CTE 占位，自引用不视为未知来源
	viewResolver  *maskViewResolver                // 视图定义展开器，普通表按需探测
}

// buildRowMaskerFromPlan 基于给定脱敏计划构建行脱敏器（纯函数，不依赖配置/账号/规则库，便于跨方言运行时验证）
func buildRowMaskerFromPlan(plan *masksvc.Plan, dbCode, database string, stmt sqlstmt.Stmt, columns []*dbi.QueryColumn, parser sqlparser.SQLParser, config tokenizer.DialectConfig, viewResolver *maskViewResolver) *masksvc.RowMasker {
	resultKeys := make([]string, 0, len(columns))
	for _, col := range columns {
		resultKeys = append(resultKeys, col.Key)
	}
	lin := buildStmtLineage(stmt, resultKeys, plan, dbCode, database, parser, config, 0, nil, viewResolver)
	if lin == nil {
		lin = &queryLineage{refs: map[string]exprColRef{}, aliasToTable: map[string]string{}, derivedOf: map[string]map[string]exprColRef{}, derivedStar: map[string][]string{}, unknown: true}
	}
	// 血缘条目转换为NewRowMasker所需映射
	srcColumnOf := make(map[string]string, len(lin.refs))
	tableOf := make(map[string]string)
	forceFullColumns := make(map[string]bool)
	if lin.unknown {
		for _, key := range resultKeys {
			forceFullColumns[key] = true
		}
	}
	for key, ref := range lin.refs {
		if ref.forceFull {
			forceFullColumns[key] = true
			continue
		}
		ref = chooseSensitiveExprRef(ref, plan, dbCode, database)
		srcColumnOf[key] = ref.colName
		if ref.locked {
			tableOf[key] = ref.table
		}
	}
	// 仅按名字兜底的模式下，重名列场景（行数据key是col.Key，连接查询重名列会被改名）别名映射补充按Name查找；
	// 位置对应模式下Key已直接映射，不做补充（避免表达式项被邻近同名列的错误归属）
	if selectStmt, ok := stmt.(*sqlstmt.SelectStmt); ok && len(selectStmt.Items) != len(columns) {
		for _, col := range columns {
			if src, ok := srcColumnOf[col.Name]; ok {
				if _, exists := srcColumnOf[col.Key]; !exists {
					srcColumnOf[col.Key] = src
				}
			}
		}
	}

	return masksvc.NewRowMasker(plan, dbCode, database, lin.tables, tableOf, resultKeys, srcColumnOf, func(colName string) {
		for _, col := range columns {
			if col.Key == colName || col.Name == colName {
				col.Masked = true
				return
			}
		}
	}, forceFullColumns)
}

// chooseSensitiveExprRef 在 UNION 等分支血缘中选择第一个能命中脱敏计划的来源；都未命中时保留首分支。
func chooseSensitiveExprRef(ref exprColRef, plan *masksvc.Plan, dbCode, database string) exprColRef {
	candidates := flattenExprRefAlternatives(ref)
	for _, candidate := range candidates {
		if candidate.forceFull {
			candidate.alternatives = nil
			return candidate
		}
	}
	for _, candidate := range candidates {
		if alg, _ := plan.Resolve(dbCode, database, candidate.table, candidate.colName); alg != nil {
			candidate.alternatives = nil
			return candidate
		}
	}
	ref.alternatives = nil
	return ref
}

// buildQueryLineage 构建SELECT语句的列级血缘。
//   - resultKeys为期望结果列列表：其长度与select项数一致且无星号展开时按位置精确对应
//     （覆盖别名/无别名/限定名/重名列全部场景）；否则退化为按结果列名/别名映射兜底
//   - resultKeys为nil表示派生表内层血缘：按输出列名记录（含别名与纯列引用），
//     星号展开时内层输出列未知，整体放弃
//   - plan/dbCode/database用于校验表达式项token引用是否命中脱敏计划（内层血缘传nil）
//   - parser用于递归解析派生表内层SQL以建立表级血缘，depth限制递归深度
func buildQueryLineage(sel *sqlstmt.SelectStmt, resultKeys []string, plan *masksvc.Plan, dbCode, database string, parser sqlparser.SQLParser, config tokenizer.DialectConfig, depth int, ctes map[string]*queryLineage, viewResolver *maskViewResolver) *queryLineage {
	if sel == nil || depth > maxMaskLineageDepth {
		return nil
	}
	lin := &queryLineage{
		refs:         make(map[string]exprColRef),
		aliasToTable: make(map[string]string),
		derivedOf:    make(map[string]map[string]exprColRef),
		derivedStar:  make(map[string][]string),
		ctes:         ctes,
		config:       config,
		viewResolver: viewResolver,
	}
	// 数据源引用按出现顺序收集（纯*展开即按此顺序）
	sourceRefs := make([]sqlstmt.TableRef, 0, len(sel.From)+len(sel.Joins))
	addTableRef := func(ref sqlstmt.TableRef) {
		if ref.Name == "" {
			// 表值函数/未建模数据源无法证明列来源，结果列保守完整遮盖。
			lin.unknown = true
			return
		}
		// 派生表（括号子查询文本）：递归解析内层SQL建立输出列血缘
		if strings.Contains(ref.Name, "(") {
			lin.addDerived(ref.Alias, ref.Name, parser, depth)
			return
		}
		table := stripTableName(ref.Name)
		if cte, ok := lin.ctes[strings.ToLower(table)]; ok {
			if cte.unknown && !cte.recursive {
				lin.unknown = true
			}
			alias := strings.ToLower(stripTableName(ref.Alias))
			if alias == "" {
				alias = strings.ToLower(table)
			}
			lin.derivedOf[alias] = normalizeExprRefs(cte.refs)
			lin.derivedStar[alias] = append([]string(nil), cte.tables...)
			for _, source := range cte.tables {
				if !collx.ArrayContains(lin.tables, source) {
					lin.tables = append(lin.tables, source)
				}
			}
			return
		}
		if lin.viewResolver != nil {
			if !lin.viewResolver.schemaMatches(ref.Schema) {
				lin.unknown = true
				return
			}
			viewLineage, isView, err := lin.viewResolver.resolve(ref.Schema, table)
			if err != nil {
				lin.unknown = true
				return
			}
			if isView {
				if viewLineage.unknown {
					lin.unknown = true
				}
				alias := strings.ToLower(stripTableName(ref.Alias))
				if alias == "" {
					alias = strings.ToLower(table)
				}
				lin.derivedOf[alias] = normalizeExprRefs(viewLineage.refs)
				lin.derivedStar[alias] = append([]string(nil), viewLineage.tables...)
				for _, source := range viewLineage.tables {
					if !collx.ArrayContains(lin.tables, source) {
						lin.tables = append(lin.tables, source)
					}
				}
				return
			}
		}
		lin.aliasToTable[strings.ToLower(table)] = table
		if ref.Alias != "" {
			lin.aliasToTable[strings.ToLower(stripTableName(ref.Alias))] = table
		}
		lin.tables = append(lin.tables, table)
	}
	for _, ref := range sel.From {
		sourceRefs = append(sourceRefs, ref)
		addTableRef(ref)
	}
	for _, join := range sel.Joins {
		sourceRefs = append(sourceRefs, join.Table)
		addTableRef(join.Table)
	}
	// 星号展开的来源表即输出列的潜在来源：记录为通配血缘（本层作为派生表时供外层归属），
	// 并入tables供无归属列按表顺序兜底（与直接JOIN多表同名列兜底语义一致）
	starTables := lin.collectStarSources(sel, sourceRefs)
	for _, t := range starTables {
		if !collx.ArrayContains(lin.tables, t) {
			lin.tables = append(lin.tables, t)
		}
	}
	if len(starTables) > 0 {
		lin.starTables = starTables
	}
	positional := resultKeys != nil && len(resultKeys) == len(sel.Items)
	for _, item := range sel.Items {
		if item.IsStar() {
			positional = false
			break
		}
	}
	if positional {
		lin.outputColumns = append([]string(nil), resultKeys...)
		// 先收集查询内已知列（列名 -> 源引用），供表达式项token匹配
		colRefs := make(map[string]exprColRef, len(sel.Items))
		for _, item := range sel.Items {
			if item.IsStar() || isExprItem(item) || item.ColumnName == "" {
				continue
			}
			ref := exprColRef{colName: item.ColumnName}
			if q := item.TableAlias; q != "" {
				lin.qualifyRef(&ref, q, item.ColumnName)
			}
			colRefs[strings.ToLower(item.ColumnName)] = ref
		}
		for i, item := range sel.Items {
			key := resultKeys[i]
			// 表达式/函数项（MAX(u.phone)/CONCAT(phone,..)/"PHONE"||'-x'等）：
			// 先提取限定名对(qualifier.col)精确定位来源（真实表或派生表血缘），
			// 再退化为裸标识符token匹配；仅当以(表,列)命中脱敏计划时才记录，
			// 函数名/关键字无命中不会误设；token提取复用base词法能力，字符串字面量/注释自动跳过
			if isExprItem(item) {
				lin.resolveExprItem(key, stripExprAliasSuffix(item.Text), colRefs, plan, dbCode, database)
				continue
			}
			if item.ColumnName == "" {
				continue
			}
			ref := exprColRef{colName: item.ColumnName}
			// 限定名（u.phone/u.phone AS p）的表限定符确定唯一来源；单一数据源时无限定列也锁定归属。
			if q := item.TableAlias; q != "" {
				lin.qualifyRef(&ref, q, item.ColumnName)
			} else if len(sourceRefs) == 1 {
				qualifier := sourceRefs[0].Alias
				if qualifier == "" {
					qualifier = sourceRefs[0].Name
				}
				lin.qualifyRef(&ref, qualifier, item.ColumnName)
			}
			lin.refs[key] = ref
		}
	} else if resultKeys == nil {
		// 派生表内层血缘（按输出列名记录）：带别名/纯列引用的项可建立血缘；
		// 星号展开项由collectStarSources记录的通配血缘覆盖（输出列=来源表同名列），不在此处理
		for _, item := range sel.Items {
			if item.IsStar() {
				continue
			}
			outCol, srcCol := "", ""
			switch {
			case item.Alias != "":
				outCol = stripTableName(item.Alias)
				if item.ColumnName != "" && !strings.ContainsAny(item.ColumnName, "( ") {
					srcCol = stripTableAlias(item.ColumnName)
				}
			case !isExprItem(item) && item.ColumnName != "" && !strings.ContainsAny(item.ColumnName, "( "):
				outCol, srcCol = item.ColumnName, item.ColumnName
			default:
				continue
			}
			if outCol == "" {
				continue
			}
			lin.outputColumns = append(lin.outputColumns, outCol)
			if srcCol == "" {
				// 单参数函数（MAX(amount)/UPPER(phone) 等）且数据源唯一时，可安全建立内层列血缘。
				if column, ok := singleParenthesizedIdentifier(stripExprAliasSuffix(item.Text), config); ok {
					if table := lin.singleSourceTable(sel); table != "" {
						lin.refs[outCol] = exprColRef{colName: column, table: table, locked: true}
						continue
					}
				}
				// 别名的表达式项：从表达式文本解析源引用（内层无计划，仅接受可解析的限定名对）
				lin.resolveExprItem(outCol, stripExprAliasSuffix(item.Text), nil, nil, "", "")
				continue
			}
			ref := exprColRef{colName: srcCol, locked: true}
			if q := item.TableAlias; q != "" {
				lin.qualifyRef(&ref, q, srcCol)
			} else if len(sourceRefs) == 1 {
				qualifier := sourceRefs[0].Alias
				if qualifier == "" {
					qualifier = sourceRefs[0].Name
				}
				lin.qualifyRef(&ref, qualifier, srcCol)
			}
			// 数据源唯一（单一真实表或唯一单表星号通配的派生表）且无UNION时，无限定列也可精确归属
			if ref.table == "" {
				if t := lin.singleSourceTable(sel); t != "" {
					ref.table = t
				}
			}
			lin.refs[outCol] = ref
		}
	} else {
		// 外层按名字兜底：仅带别名的普通列按结果列名映射（星号展开等场景）
		for _, item := range sel.Items {
			if item.Alias == "" || item.ColumnName == "" || strings.ContainsAny(item.ColumnName, "( ") {
				continue
			}
			// 方言解析器输出的alias可能带引用符（如 "p"、`p`），需去除后才能与结果列名匹配
			lin.refs[stripTableName(item.Alias)] = exprColRef{colName: stripTableAlias(item.ColumnName)}
		}
	}
	return lin
}

// addDerived 递归解析派生表SQL，建立其别名到"输出列 -> 内层源表/源列"血缘的映射
func (l *queryLineage) addDerived(alias, rawText string, parser sqlparser.SQLParser, depth int) {
	if alias == "" || parser == nil {
		return
	}
	innerSQL := extractParenInner(rawText)
	if innerSQL == "" {
		l.unknown = true
		return
	}
	stmt, err := parser.Parse(innerSQL)
	if err != nil {
		l.unknown = true
		return
	}
	inner := buildStmtLineage(stmt, nil, nil, "", "", parser, l.config, depth+1, l.ctes, l.viewResolver)
	if inner == nil {
		l.unknown = true
		return
	}
	if inner.unknown {
		l.unknown = true
	}
	aliasKey := strings.ToLower(stripTableName(alias))
	if len(inner.refs) > 0 {
		l.derivedOf[aliasKey] = normalizeExprRefs(inner.refs)
	}
	// 内层星号展开：输出列即来源表同名列，记录通配血缘供外层限定列/结果列归属
	if len(inner.starTables) > 0 {
		l.derivedStar[aliasKey] = inner.starTables
	}
}

// collectStarSources 收集select项星号展开涉及的来源表（去重、保持出现顺序）。
// 星号展开语义为"输出列=来源表同名列"，故来源表可作为通配血缘；
// t.*取该表别名归属（真实表或派生表通配来源），纯*展开全部数据源（含UNION各分支与派生表通配来源）
func (l *queryLineage) collectStarSources(sel *sqlstmt.SelectStmt, sourceRefs []sqlstmt.TableRef) []string {
	hasStar := false
	for _, item := range sel.Items {
		if item.IsStar() {
			hasStar = true
			break
		}
	}
	if !hasStar {
		return nil
	}
	tables := make([]string, 0)
	add := func(t string) {
		if t == "" || collx.ArrayContains(tables, t) {
			return
		}
		tables = append(tables, t)
	}
	addRefSources := func(refs []sqlstmt.TableRef) {
		for _, ref := range refs {
			if ref.Name == "" {
				continue
			}
			alias := stripTableName(ref.Alias)
			if alias == "" {
				alias = stripTableName(ref.Name)
			}
			if sources, ok := l.derivedStar[strings.ToLower(alias)]; ok {
				// CTE/视图已解析出真实来源表时，星号必须展开到真实表，不能把逻辑对象名当成表。
				if len(sources) == 0 {
					l.unknown = true
				}
				for _, t := range sources {
					add(t)
				}
				continue
			}
			if strings.Contains(ref.Name, "(") {
				// 派生表数据源：展开其通配来源
				for _, t := range l.derivedStar[strings.ToLower(stripTableName(ref.Alias))] {
					add(t)
				}
				continue
			}
			add(stripTableName(ref.Name))
		}
	}
	for _, item := range sel.Items {
		if !item.IsStar() {
			continue
		}
		if ta := item.TableAlias; ta != "" {
			q := strings.ToLower(ta)
			if t, ok := l.aliasToTable[q]; ok {
				add(t)
				continue
			}
			for _, t := range l.derivedStar[q] {
				add(t)
			}
			continue
		}
		addRefSources(sourceRefs)
		for _, u := range sel.Unions {
			if u.Select == nil {
				continue
			}
			refs := make([]sqlstmt.TableRef, 0, len(u.Select.From)+len(u.Select.Joins))
			refs = append(refs, u.Select.From...)
			for _, j := range u.Select.Joins {
				refs = append(refs, j.Table)
			}
			addRefSources(refs)
		}
	}
	return tables
}

// singleSourceTable 若本层数据源唯一（单一真实表，或唯一且单表星号通配的派生表）且无UNION，返回该真实表名
func (l *queryLineage) singleSourceTable(sel *sqlstmt.SelectStmt) string {
	if len(sel.Unions) > 0 {
		return ""
	}
	if len(l.tables)+len(l.derivedOf)+len(l.derivedStar) != 1 {
		return ""
	}
	if len(l.tables) == 1 {
		return l.tables[0]
	}
	for _, ws := range l.derivedStar {
		if len(ws) == 1 {
			return ws[0]
		}
	}
	return ""
}

// qualifierResolve 表限定符解析结果
type qualifierResolve struct {
	table     string                // 真实表名（来源唯一确定时）
	derived   map[string]exprColRef // 派生表列血缘
	ambiguous bool                  // 派生表星号通配多来源表：同名列归属歧义
	ok        bool
}

// resolveQualifier 解析表限定符：真实表别名返回真实表名；派生表别名返回其列血缘或星号通配来源
func (l *queryLineage) resolveQualifier(q string) qualifierResolve {
	q = strings.ToLower(q)
	if t, ok := l.aliasToTable[q]; ok {
		return qualifierResolve{table: t, ok: true}
	}
	if d, ok := l.derivedOf[q]; ok {
		return qualifierResolve{derived: d, ok: true}
	}
	// 派生表星号通配血缘：单一来源表时输出列即该表同名列，可精确归属；
	// 多来源表（JOIN/UNION展开）同名列归属歧义，标记ambiguous由调用方仅以全局规则解析
	if ws, ok := l.derivedStar[q]; ok {
		if len(ws) == 1 {
			return qualifierResolve{table: ws[0], ok: true}
		}
		return qualifierResolve{ambiguous: true, ok: true}
	}
	return qualifierResolve{}
}

// qualifyRef 对源引用应用表限定符解析：真实表别名锁定该表；派生表别名替换为该表对应列的血缘；
// 星号通配歧义时锁定为无来源表（仅全局规则解析，避免逐表猜测误归属）
func (l *queryLineage) qualifyRef(ref *exprColRef, qualifier, col string) {
	r := l.resolveQualifier(qualifier)
	if !r.ok {
		l.unknown = true
		return
	}
	if r.derived != nil {
		if dref, hit := r.derived[strings.ToLower(stripTableAlias(col))]; hit {
			*ref = dref
		} else if cte := l.ctes[strings.ToLower(stripTableName(qualifier))]; cte == nil || !cte.recursive {
			l.unknown = true
		}
		return
	}
	if r.ambiguous {
		ref.table, ref.locked = "", true
		return
	}
	ref.table, ref.locked = r.table, true
}

// singleParenthesizedIdentifier 仅识别「函数名(单个标识符)」表达式，供派生表内层在无脱敏计划时建立安全血缘。
func singleParenthesizedIdentifier(expr string, config tokenizer.DialectConfig) (string, bool) {
	tokens := tokenizer.New(expr, config).Tokens
	open := -1
	for i, tok := range tokens {
		if tok.Value == "(" {
			open = i
			break
		}
	}
	if open <= 0 {
		return "", false
	}
	// 括号前必须只有一个函数标识符；phone || UPPER(x)、CASE、CAST 等复合表达式不能当成单参数函数。
	if open != 1 || (tokens[0].Type != tokenizer.TokenIdentifier && tokens[0].Type != tokenizer.TokenKeyword) {
		return "", false
	}
	close := matchingMaskParen(tokens, open)
	if close < 0 || close != len(tokens)-2 {
		return "", false
	}
	var column string
	for _, tok := range tokens[open+1 : close] {
		if tok.Type != tokenizer.TokenIdentifier && tok.Type != tokenizer.TokenKeyword {
			return "", false
		}
		if column != "" {
			return "", false
		}
		column = unquoteMaskIdentifier(tok.Value)
	}
	return column, column != ""
}

// resolveExprItem 解析表达式/函数项的源引用并记录血缘条目：
// 先提取限定名对(qualifier.col)精确定位来源（真实表或派生表血缘），再退化为裸标识符token匹配查询内已知列；
// plan非nil时仅记录能命中脱敏计划的引用（函数名/关键字无命中不误设）；nil时保留全部可解析依赖，无法证明时显式未知
func (l *queryLineage) resolveExprItem(key, exprBody string, colRefs map[string]exprColRef, plan *masksvc.Plan, dbCode, database string) {
	refs := make([]exprColRef, 0, 2)
	for _, pair := range sqlbase.ExtractExprQualifiedPairs(exprBody) {
		r := l.resolveQualifier(pair.Qualifier)
		if !r.ok {
			l.unknown = true
			continue
		}
		colName, refTable := pair.Column, r.table
		if r.derived != nil {
			dref, hit := r.derived[strings.ToLower(pair.Column)]
			if !hit {
				if cte := l.ctes[strings.ToLower(pair.Qualifier)]; cte == nil || !cte.recursive {
					l.unknown = true
				}
				continue
			}
			colName, refTable = dref.colName, dref.table
		} else if r.ambiguous {
			// 多表星号通配歧义：锁定为无来源表，仅全局规则解析，避免逐表猜测误归属
			refTable = ""
		}
		if plan != nil {
			if alg, _ := plan.Resolve(dbCode, database, refTable, colName); alg == nil {
				continue
			}
		}
		refs = append(refs, exprColRef{colName: colName, table: refTable, locked: true})
	}
	if len(refs) == 0 && colRefs != nil {
		for _, token := range sqlbase.ExtractExprIdentifiers(exprBody) {
			colName, refTable := token, ""
			if ref, known := colRefs[strings.ToLower(token)]; known {
				colName, refTable = ref.colName, ref.table
			}
			if plan != nil {
				if alg, _ := plan.Resolve(dbCode, database, refTable, colName); alg == nil {
					continue
				}
			}
			refs = append(refs, exprColRef{colName: colName, table: refTable, locked: true})
		}
	}
	if len(refs) == 0 {
		if plan == nil {
			// 内层表达式无法证明依赖时必须显式未知，不能留下没有血缘的输出列。
			l.unknown = true
		}
		return
	}
	chosen := refs[0]
	chosen.alternatives = append([]exprColRef(nil), refs[1:]...)
	l.refs[key] = chosen
}
