package sqlexec

// 表/列访问控制的适配层测试：规则统一存放在 t_resource_policy 后，
// 这里钉两件事：
//  1. 配置视图写入/读出的策略字段正确（作用域编码、种类、模式、主体、效果）；
//  2. 数据面闸门把归一化后的对象名交给 access 门面，并按结论映射为业务错误。

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/ioc"

	"github.com/stretchr/testify/require"
)

// ---- 测试替身 ----

type stubDbRepo struct {
	db     *entity.Db
	byCode map[string]*entity.Db
	err    error
}

func (s *stubDbRepo) GetById(id uint64, _ ...string) (*entity.Db, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.db, nil
}

func (s *stubDbRepo) GetByCode(ctx context.Context, code string) (*entity.Db, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.byCode != nil {
		return s.byCode[code], nil
	}
	if s.db != nil && s.db.Code == code {
		return s.db, nil
	}
	return nil, nil
}

type fakePolicyApp struct {
	records map[uint64]*accessentity.PolicyRecord
	nextId  uint64
	saveErr error
}

func newFakePolicyApp() *fakePolicyApp {
	return &fakePolicyApp{records: map[uint64]*accessentity.PolicyRecord{}, nextId: 1}
}

func (f *fakePolicyApp) Save(_ context.Context, record *accessentity.PolicyRecord) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	if record.Id == 0 {
		record.Id = f.nextId
		f.nextId++
	}
	f.records[record.Id] = record
	return nil
}

func (f *fakePolicyApp) Delete(_ context.Context, id uint64) error {
	delete(f.records, id)
	return nil
}

func (f *fakePolicyApp) GetById(ctx context.Context, id uint64) (*accessentity.PolicyRecord, error) {
	return f.records[id], nil
}

func (f *fakePolicyApp) ListByScope(_ context.Context, scopeType int8, scopeRef, kind string) ([]*accessentity.PolicyRecord, error) {
	res := make([]*accessentity.PolicyRecord, 0, len(f.records))
	for _, record := range f.records {
		if record.ScopeType == scopeType && record.ScopeRef == scopeRef && record.ObjectKind == kind {
			res = append(res, record)
		}
	}
	return res, nil
}

type fakeDecisionAccess struct {
	accessapp.Access
	deniedTables   map[string]struct{}
	deniedColumns  map[string]struct{}
	hasPolicies    bool
	hasColumnRules bool
	hasErr         error
	lastObjects    []accessentity.Object
	// 记录最近一次集合判定的入参：用于验证 db 适配层是否先把表名归一化
	lastDeniedTables  []string
	lastRowTables     []string
	lastPatternTables []string
	rowFilters        map[string][]string
}

func (f *fakeDecisionAccess) DecideAll(_ context.Context, objs []accessentity.Object) []accessentity.Verdict {
	f.lastObjects = objs
	verdicts := make([]accessentity.Verdict, 0, len(objs))
	for _, obj := range objs {
		if _, ok := f.deniedTables[obj.Name]; ok {
			verdicts = append(verdicts, accessentity.Verdict{Allowed: false, Reason: accessentity.ReasonPolicyDeny})
			continue
		}
		if _, ok := f.deniedColumns[obj.Name]; ok {
			verdicts = append(verdicts, accessentity.Verdict{Allowed: false, Reason: accessentity.ReasonPolicyDeny})
			continue
		}
		verdicts = append(verdicts, accessentity.Verdict{Allowed: true, Reason: accessentity.ReasonDefer})
	}
	return verdicts
}

func (f *fakeDecisionAccess) DeniedNames(_ context.Context, _ accessentity.Scope, _ string, _ accessentity.Action, tables, names []string) (map[string]struct{}, error) {
	f.lastDeniedTables = tables
	denied := map[string]struct{}{}
	if len(names) == 0 {
		// 无列清单：枚举精确模式的尾段名（与真实实现同口径：只算给定表上的规则）
		for pattern := range f.deniedColumns {
			qualifier, tail := "", pattern
			if idx := strings.LastIndex(pattern, "."); idx >= 0 {
				qualifier, tail = pattern[:idx], pattern[idx+1:]
			}
			if len(tables) > 0 && qualifier != "" {
				matched := false
				for _, table := range tables {
					if qualifier == table {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
			denied[tail] = struct{}{}
		}
		return denied, nil
	}
	for _, name := range names {
		if _, ok := f.deniedColumns[name]; ok {
			denied[name] = struct{}{}
			continue
		}
		for _, table := range tables {
			if _, ok := f.deniedColumns[table+"."+name]; ok {
				denied[name] = struct{}{}
			}
		}
	}
	return denied, nil
}

func (f *fakeDecisionAccess) HasObjectPolicies(context.Context, accessentity.Scope, ...string) (bool, error) {
	return f.hasPolicies, f.hasErr
}

func (f *fakeDecisionAccess) HasPatternRules(_ context.Context, _ accessentity.Scope, _ string, _ accessentity.Action, tables []string) (bool, error) {
	f.lastPatternTables = tables
	return f.hasColumnRules, f.hasErr
}

func (f *fakeDecisionAccess) RowFilters(_ context.Context, _ accessentity.Scope, _ string, _ accessentity.Action, tables []string) (map[string][]string, error) {
	f.lastRowTables = tables
	return f.rowFilters, f.hasErr
}

func (f *fakeDecisionAccess) HasRowRules(context.Context, accessentity.Scope, ...string) (bool, error) {
	return false, f.hasErr
}

func newTestAcl(access accessapp.Access, store accessapp.PolicyRecordApp, db *entity.Db) *tableAclAppImpl {
	return &tableAclAppImpl{
		accessApp: access,
		policyApp: store,
		dbRepo:    &stubDbRepo{db: db},
	}
}

func testDb() *entity.Db {
	db := &entity.Db{Code: "dbCode"}
	db.Id = 1
	return db
}

// ---- 配置视图 ----

func TestSaveTableAclWritesPolicyRecord(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())

	err := acl.SaveAcl(context.Background(), &dto.TableAclVO{
		DbCode: "dbCode", Table: "`PUBLIC`.`T_ORDER`", Effect: dto.AclEffectAllow, RoleIds: []uint64{7}, Remark: "sensitive",
	})
	require.NoError(t, err)
	require.Len(t, store.records, 1)
	var record *accessentity.PolicyRecord
	for _, r := range store.records {
		record = r
	}
	require.Equal(t, int8(tagentity.TagTypeDb), record.ScopeType)
	require.Equal(t, "dbCode", record.ScopeRef)
	require.Equal(t, AccessKindDbTable, record.ObjectKind)
	require.Equal(t, accessentity.PatternFields{"table": "t_order"}, record.Pattern)
	require.Equal(t, accessentity.MatchExact, record.Matcher)
	require.Equal(t, accessentity.EffectAllow, record.Effect)
	require.Equal(t, string(accessentity.SubjectRole), record.SubjectType)
	require.Equal(t, []uint64{7}, record.SubjectIds)
	require.Equal(t, "sensitive", record.Remark)
}

func TestSaveTableAclEveryoneUsesAllSubject(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())

	require.NoError(t, acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "t_account", Effect: dto.AclEffectDeny}))
	require.Len(t, store.records, 1)
	for _, record := range store.records {
		require.Equal(t, string(accessentity.SubjectAll), record.SubjectType)
		require.Empty(t, record.SubjectIds)
		require.Equal(t, accessentity.EffectDeny, record.Effect)
	}
}

func TestSaveTableAclDefaultsZeroEffectToDeny(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())
	require.NoError(t, acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "t_account", Effect: 0}))
	require.Len(t, store.records, 1, "effect 缺省（0）必须按 deny 落库，与表单契约一致")
	for _, record := range store.records {
		require.Equal(t, accessentity.EffectDeny, record.Effect)
	}
}

func TestSaveTableAclRejectsUnknownEffect(t *testing.T) {
	acl := newTestAcl(&fakeDecisionAccess{}, newFakePolicyApp(), testDb())
	err := acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "t_account", Effect: 9})
	require.Error(t, err)
}

func TestListByDbMapsPoliciesToViews(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())
	require.NoError(t, acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "T_ORDER", Effect: dto.AclEffectDeny, RoleIds: []uint64{3}}))
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "Phone", RoleIds: []uint64{9}}))

	tables, err := acl.ListByDb(context.Background(), "dbCode")
	require.NoError(t, err)
	require.Len(t, tables, 1)
	require.Equal(t, "t_order", tables[0].Table)
	require.Equal(t, "dbCode", tables[0].DbCode)
	require.Equal(t, []uint64{3}, tables[0].RoleIds)

	columns, err := acl.ListColumns(context.Background(), "dbCode")
	require.NoError(t, err)
	require.Len(t, columns, 1)
	require.Equal(t, "t_order", columns[0].Table)
	require.Equal(t, "phone", columns[0].Column)

	// 按 id 取规则时用编码反查 dbId（越权校验依赖它）
	for _, record := range store.records {
		vo, err := acl.GetTableAcl(context.Background(), record.Id)
		require.NoError(t, err)
		if record.ObjectKind == AccessKindDbTable {
			require.NotNil(t, vo)
			require.Equal(t, "dbCode", vo.DbCode)
		}
	}
}

func TestSaveColumnRejectsMissingTableOrColumn(t *testing.T) {
	acl := newTestAcl(&fakeDecisionAccess{}, newFakePolicyApp(), testDb())

	require.Error(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Column: "phone"}),
		"空表名会造出一条永远匹配不上的规则，必须在入口拒绝")
	require.Error(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: " "}),
		"空列名同理")
}

// TestSaveColumnUpdateDedupesTargetPattern 更新改表/列名时也要清掉目标模式上的旧规则，
// 否则同一模式会存在两条规则，命中结果取决于 id 顺序。
func TestSaveColumnUpdateDedupesTargetPattern(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "phone", RoleIds: []uint64{1}}))
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_user", Column: "phone", RoleIds: []uint64{2}}))
	require.Len(t, store.records, 2)

	var orderId uint64
	for id, record := range store.records {
		if record.Pattern.Get("table") == "t_order" && record.Pattern.Get("column") == "phone" {
			orderId = id
		}
	}
	require.NotZero(t, orderId)
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{Id: orderId, DbCode: "dbCode", Table: "t_user", Column: "phone", RoleIds: []uint64{3}}))

	require.Len(t, store.records, 1, "目标模式上的旧规则必须被清掉")
	for _, record := range store.records {
		require.Equal(t, accessentity.PatternFields{"table": "t_user", "column": "phone"}, record.Pattern)
		require.Equal(t, []uint64{3}, record.SubjectIds)
	}
}

func TestSaveColumnKeepsOneRulePerTableColumn(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "phone", RoleIds: []uint64{1}}))
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "phone", RoleIds: []uint64{2}}))
	require.Len(t, store.records, 1)
	for _, record := range store.records {
		require.Equal(t, accessentity.PatternFields{"table": "t_order", "column": "phone"}, record.Pattern)
		require.Equal(t, []uint64{2}, record.SubjectIds)
	}
}

// TestSaveAclKeepsOldRuleWhenSaveFails 保存失败（校验/写库）时旧规则必须保留：
// 先删后写会把已有保护静默抹掉。
func TestSaveAclKeepsOldRuleWhenSaveFails(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())
	require.NoError(t, acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "t_order", Effect: dto.AclEffectDeny}))
	require.Len(t, store.records, 1)

	store.saveErr = errors.New("validation failed")
	require.Error(t, acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "t_order", Effect: dto.AclEffectAllow}))
	require.Len(t, store.records, 1, "保存失败不得删掉旧规则")
	for _, record := range store.records {
		require.Equal(t, accessentity.EffectDeny, record.Effect)
	}
}

// TestSaveColumnKeepsOldRuleWhenSaveFails 列级规则同理：保存失败不能把旧列保护清掉。
func TestSaveColumnKeepsOldRuleWhenSaveFails(t *testing.T) {
	store := newFakePolicyApp()
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())
	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "phone", RoleIds: []uint64{1}}))
	require.Len(t, store.records, 1)

	store.saveErr = errors.New("validation failed")
	require.Error(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "phone", RoleIds: []uint64{2}}))
	require.Len(t, store.records, 1, "保存失败不得删掉旧规则")
	for _, record := range store.records {
		require.Equal(t, []uint64{1}, record.SubjectIds)
	}
}

// TestSaveAclDedupesNormalizedEquivalentPatterns 通用策略页写入的模式可能带大小写/schema，
// ACL 配置面保存同一张表时必须按归一化口径清掉等价旧规则，不能留下两条命中同一表的规则。
func TestSaveAclDedupesNormalizedEquivalentPatterns(t *testing.T) {
	store := newFakePolicyApp()
	stale := aclPolicyRecord(0, "dbCode", AccessKindDbTable, accessentity.PatternFields{"table": "PUBLIC.T_ORDER"}, accessentity.EffectDeny, []uint64{1}, "")
	require.NoError(t, store.Save(context.Background(), stale))
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())

	require.NoError(t, acl.SaveAcl(context.Background(), &dto.TableAclVO{DbCode: "dbCode", Table: "t_order", Effect: dto.AclEffectAllow, RoleIds: []uint64{2}}))
	require.Len(t, store.records, 1, "归一化后等价的旧规则必须被清掉")
	for _, record := range store.records {
		require.Equal(t, accessentity.PatternFields{"table": "t_order"}, record.Pattern)
		require.Equal(t, accessentity.EffectAllow, record.Effect)
	}
}

// TestSaveColumnDedupesNormalizedEquivalentPatterns 列级同理：大小写/schema 等价的旧规则必须清掉。
func TestSaveColumnDedupesNormalizedEquivalentPatterns(t *testing.T) {
	store := newFakePolicyApp()
	stale := aclPolicyRecord(0, "dbCode", AccessKindDbColumn, accessentity.PatternFields{"table": "PUBLIC.T_ORDER", "column": "Phone"}, accessentity.EffectDeny, []uint64{1}, "")
	require.NoError(t, store.Save(context.Background(), stale))
	acl := newTestAcl(&fakeDecisionAccess{}, store, testDb())

	require.NoError(t, acl.SaveColumn(context.Background(), &dto.ColumnAclVO{DbCode: "dbCode", Table: "t_order", Column: "phone", RoleIds: []uint64{2}}))
	require.Len(t, store.records, 1, "归一化后等价的旧规则必须被清掉")
	for _, record := range store.records {
		require.Equal(t, accessentity.PatternFields{"table": "t_order", "column": "phone"}, record.Pattern)
		require.Equal(t, []uint64{2}, record.SubjectIds)
	}
}

// ---- 数据面闸门 ----

func TestAssertTablesAllowedUsesNormalizedNames(t *testing.T) {
	access := &fakeDecisionAccess{deniedTables: map[string]struct{}{"t_order": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	err := acl.AssertTablesAllowed(context.Background(), "dbCode", []string{"`PUBLIC`.`T_ORDER`"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "t_order")
	require.Equal(t, "t_order", access.lastObjects[0].Name)
	require.Equal(t, AccessKindDbTable, access.lastObjects[0].Kind)
	require.Equal(t, accessentity.ActionAccess, access.lastObjects[0].Action)
	require.Equal(t, "dbCode", access.lastObjects[0].Scope.Ref)

	// 未命中的表必须放行（证明不是「配了规则就全拒」）
	require.NoError(t, acl.AssertTablesAllowed(context.Background(), "dbCode", []string{"t_user"}))
}

func TestAssertTablesAllowedFailsClosedOnIndeterminate(t *testing.T) {
	acl := newTestAcl(&verdictAccess{verdicts: []accessentity.Verdict{{
		Allowed: false, Reason: accessentity.ReasonIndeterminate, Detail: "policy read failed",
	}}}, newFakePolicyApp(), testDb())
	err := acl.AssertTablesAllowed(context.Background(), "dbCode", []string{"t_order"})
	require.Error(t, err)
	require.NotNil(t, err)
}

func TestVisibleTablesFiltersDenied(t *testing.T) {
	access := &fakeDecisionAccess{deniedTables: map[string]struct{}{"t_order": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	kept, err := acl.VisibleTables(context.Background(), "dbCode", []string{"t_order", "t_user"})
	require.NoError(t, err)
	require.Equal(t, []string{"t_user"}, kept)
}

// TestSchemaQualifiedTablesAreNormalizedBeforePolicy 表名来自 AST 时可能带 schema/引号，
// 列与行策略的模式是裸表名；适配层必须先把表名归一化再交给引擎，否则 schema 前缀
// 会让「配了列/行规则」的库在 `SELECT ... FROM public.t_order` 上静默绕过。
func TestSchemaQualifiedTablesAreNormalizedBeforePolicy(t *testing.T) {
	access := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"orders.phone": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	err := acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"public.orders"},
		[]ColumnRef{{Table: "public.orders", Column: "phone"}})
	require.Error(t, err, "schema 限定表名必须仍能命中列规则")
	require.Equal(t, []string{"orders"}, access.lastDeniedTables)

	rowAccess := &fakeDecisionAccess{rowFilters: map[string][]string{"orders": {"tenant_id = 1"}}}
	rowAcl := newTestAcl(rowAccess, newFakePolicyApp(), testDb())
	filters, err := rowAcl.RowFilters(context.Background(), "dbCode", []string{"`PUBLIC`.`ORDERS`"})
	require.NoError(t, err)
	require.Len(t, filters, 1)
	require.Equal(t, []string{"orders"}, rowAccess.lastRowTables)

	patternAccess := &fakeDecisionAccess{hasColumnRules: true}
	patternAcl := newTestAcl(patternAccess, newFakePolicyApp(), testDb())
	ok, err := patternAcl.hasColumnRules(context.Background(), "dbCode", []string{"public.orders"})
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, []string{"orders"}, patternAccess.lastPatternTables)
}

// TestAssertExportAllowedRejectsRowFiltersForExplicitColumns 导出是产物级动作：
// 显式列同样会把整表行带走，行级谓词无法在产物里裁剪，必须拒绝（不能只拦 SELECT *）。
func TestAssertExportAllowedRejectsRowFiltersForExplicitColumns(t *testing.T) {
	access := &fakeDecisionAccess{rowFilters: map[string][]string{"orders": {"tenant_id = 1"}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())
	stmt := &sqlstmt.SelectStmt{Items: []sqlstmt.SelectItem{{}}}

	require.Error(t, acl.AssertExportAllowed(context.Background(), "dbCode", []string{"orders"}, stmt, tokenizer.StdConfig))

	access.rowFilters = nil
	require.NoError(t, acl.AssertExportAllowed(context.Background(), "dbCode", []string{"orders"}, stmt, tokenizer.StdConfig))
}

func TestAssertColumnsAllowedUsesQualifiedNames(t *testing.T) {
	access := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"orders.phone": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	err := acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"orders"},
		[]ColumnRef{{Table: "orders", Column: "phone"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "phone")

	// 同名但不同表：不得误伤
	require.NoError(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users"},
		[]ColumnRef{{Table: "users", Column: "phone"}}))

	// 表清单为空（解析盲区）不做拒绝判定：机密性由出口遮盖兜住
	require.NoError(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", nil,
		[]ColumnRef{{Table: "orders", Column: "phone"}}))
}

// TestAssertColumnsAllowedNarrowsSameNameByOwningTable 多表 JOIN 下同名列按归属表判定：
// orders.phone 的规则不应牵连 users.phone；归属未知的裸列名与父无关规则仍保持保守拒绝。
func TestAssertColumnsAllowedNarrowsSameNameByOwningTable(t *testing.T) {
	access := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"orders.phone": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	require.NoError(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users", "orders"},
		[]ColumnRef{{Table: "users", Column: "phone"}}), "users.phone 不得被 orders.phone 规则误伤")
	require.Error(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users", "orders"},
		[]ColumnRef{{Table: "orders", Column: "phone"}}), "所属表命中规则必须拒绝")
	require.Error(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users", "orders"},
		[]ColumnRef{{Column: "phone"}}), "归属未知的裸列名必须全表保守判定")

	// 父无关规则（未限定表名）对所有表仍生效
	globalAccess := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"phone": {}}}
	globalAcl := newTestAcl(globalAccess, newFakePolicyApp(), testDb())
	require.Error(t, globalAcl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users"},
		[]ColumnRef{{Table: "users", Column: "phone"}}))
}

// TestAssertColumnsAllowedJoinSameNameEndToEnd 从 SQL 解析到列归属再到拒绝判定：
// 只读 users.phone 的 JOIN 语句不被 orders.phone 规则拦截，真正读 orders.phone 必须被拦。
func TestAssertColumnsAllowedJoinSameNameEndToEnd(t *testing.T) {
	parser := &mysql.MysqlParser{}
	access := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"orders.phone": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())
	safeStmt, err := parser.Parse("SELECT u.phone, u.id FROM users u JOIN orders o ON o.user_id = u.id")
	require.NoError(t, err)
	require.NotNil(t, safeStmt)
	require.NoError(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users", "orders"}, statementColumnRefs(safeStmt, mysql.Config)),
		"只引用 users.phone 时不得因 orders.phone 上方有规则而误拦")

	deniedStmt, err := parser.Parse("SELECT o.phone FROM users u JOIN orders o ON o.user_id = u.id")
	require.NoError(t, err)
	require.NotNil(t, deniedStmt)
	require.Error(t, acl.AssertColumnsAllowed(context.Background(), "dbCode", []string{"users", "orders"}, statementColumnRefs(deniedStmt, mysql.Config)))
}

// TestTrimTablesOnlyForStarOrNonSelect 显式列投影不参与结果集按表清单裁剪：
// 列归属已在 AssertColumnsAllowed 按所属表判定，再按整语句表清单裁同名列会把合法列静默删掉。
func TestTrimTablesOnlyForStarOrNonSelect(t *testing.T) {
	parser := &mysql.MysqlParser{}
	explicit, err := parser.Parse("SELECT u.phone, u.id FROM users u JOIN orders o ON o.user_id = u.id")
	require.NoError(t, err)
	require.Nil(t, trimTablesFor(explicit, []string{"users", "orders"}), "显式列投影已由断言逐列判过，不再按表清单裁结果列")

	star, err := parser.Parse("SELECT * FROM users u JOIN orders o ON o.user_id = u.id")
	require.NoError(t, err)
	require.Equal(t, []string{"users", "orders"}, trimTablesFor(star, []string{"users", "orders"}), "全星号展开后才知道列归属，必须保留裁剪兜底")

	qualifiedStar, err := parser.Parse("SELECT u.* FROM users u JOIN orders o ON o.user_id = u.id")
	require.NoError(t, err)
	require.Equal(t, []string{"users", "orders"}, trimTablesFor(qualifiedStar, []string{"users", "orders"}), "限定星号同样是星号")

	require.Equal(t, []string{"users"}, trimTablesFor(nil, []string{"users"}), "非 SELECT/未解析语句保持原兜底")
}

func TestTrimDeniedColumnsRemovesPolicyColumn(t *testing.T) {
	access := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"orders.phone": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	cols := []*dbi.QueryColumn{{Name: "id", Key: "id"}, {Name: "phone", Key: "phone"}}
	rows := []map[string]any{{"id": 1, "phone": "13800000000"}}
	kept, trimmed, err := acl.TrimDeniedColumns(context.Background(), "dbCode", []string{"orders"}, cols, rows)
	require.NoError(t, err)
	require.Len(t, kept, 1)
	require.Equal(t, "id", kept[0].Name)
	require.NotContains(t, trimmed[0], "phone")
}

func TestAssertWholeTableAllowedRejectsWildcardRule(t *testing.T) {
	// 通配列规则枚举不出列名：必须靠 HasPatternRules 兜住，否则整表导出会放行受保护列
	acl := newTestAcl(&fakeDecisionAccess{hasColumnRules: true}, newFakePolicyApp(), testDb())
	require.Error(t, acl.AssertWholeTableAllowed(context.Background(), "dbCode", []string{"t_order"}))
}

func TestAssertWholeTableAllowedRejectsWhenAnyColumnDenied(t *testing.T) {
	access := &fakeDecisionAccess{deniedColumns: map[string]struct{}{"orders.phone": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())

	require.Error(t, acl.AssertWholeTableAllowed(context.Background(), "dbCode", []string{"orders"}))
	require.NoError(t, acl.AssertWholeTableAllowed(context.Background(), "dbCode", []string{"users"}))
}

func TestHasRulesIncludesPolicyProtection(t *testing.T) {
	acl := newTestAcl(&fakeDecisionAccess{hasPolicies: true}, newFakePolicyApp(), testDb())
	has, err := acl.HasRules(context.Background(), "dbCode")
	require.NoError(t, err)
	require.True(t, has)

	// 读策略失败不能当成「没有规则」：那是保护被摘掉的路径
	acl = newTestAcl(&fakeDecisionAccess{hasErr: errors.New("db down")}, newFakePolicyApp(), testDb())
	has, err = acl.HasRules(context.Background(), "dbCode")
	require.Error(t, err)
	require.False(t, has)
}

func TestAssertDumpTablesAllowedCallsBothGates(t *testing.T) {
	access := &fakeDecisionAccess{deniedTables: map[string]struct{}{"t_order": {}}}
	acl := newTestAcl(access, newFakePolicyApp(), testDb())
	require.Error(t, AssertDumpTablesAllowed(context.Background(), acl, "dbCode", []string{"t_order"}))

	access = &fakeDecisionAccess{deniedColumns: map[string]struct{}{"t_order.phone": {}}}
	acl = newTestAcl(access, newFakePolicyApp(), testDb())
	require.Error(t, AssertDumpTablesAllowed(context.Background(), acl, "dbCode", []string{"t_order"}),
		"只配列规则时也必须拦住产物出口")
}

func TestAclGatesSkipWithoutDbOrTables(t *testing.T) {
	acl := newTestAcl(&fakeDecisionAccess{}, newFakePolicyApp(), testDb())
	require.NoError(t, acl.AssertTablesAllowed(context.Background(), "", []string{"t_order"}))
	require.NoError(t, acl.AssertTablesAllowed(context.Background(), "dbCode", nil))
	require.NoError(t, acl.AssertWholeTableAllowed(context.Background(), "", []string{"t_order"}))
	kept, _, err := acl.TrimDeniedColumns(context.Background(), "dbCode", nil, nil, nil)
	require.NoError(t, err)
	require.Empty(t, kept)
}

func TestTableAclKeyNormalization(t *testing.T) {
	cases := map[string]string{
		"t_order":            "t_order",
		" T_ORDER ":          "t_order",
		"public.t_order":     "t_order",
		"`t_order`":          "t_order",
		`"t_order"`:          "t_order",
		"[t_order]":          "t_order",
		"`public`.`t_order`": "t_order",
		"'t_order'":          "t_order",
		"'public'.'t_order'": "t_order",
	}
	for input, want := range cases {
		require.Equal(t, want, aclTableKey(input), "aclTableKey(%q)", input)
	}
}

// TestAclStorageIsUnified 统一存储的源码守卫：db 模块里不得再出现旧 ACL 表名。
// 防止后续改动把「第二份存储」加回来——那会让同一份规则有两个真源。
func TestAclStorageIsUnified(t *testing.T) {
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		content, err := os.ReadFile(entry.Name())
		require.NoError(t, err)
		require.NotContains(t, string(content), "t_db_table_acl", entry.Name())
		require.NotContains(t, string(content), "t_db_column_acl", entry.Name())
	}
}

// verdictAccess 返回固定裁决序列，用于构造不可判定等边界。
type verdictAccess struct {
	accessapp.Access
	verdicts []accessentity.Verdict
}

func (v *verdictAccess) DecideAll(context.Context, []accessentity.Object) []accessentity.Verdict {
	return v.verdicts
}

// TestAclSplitResolvesToOneInstance 拆成三个窄接口后，装配仍然只能有一个实例。
//
// 两个回归点：① IOC 按**动态类型**注册，窄接口字段必须仍能按类型解析到同一个实例
// （否则数据面与配置面各拿一份 scopeCache，缓存失效口径从此各走各的）；
// ② 容器里不得存在第二个能顶替窄接口的组件——按类型解析遍历的是 map，
// 真出现两个候选，解析结果会随遍历顺序漂移。
func TestAclSplitResolvesToOneInstance(t *testing.T) {
	container := ioc.NewContainer()
	container.Register(NewTableAclApp())

	types := map[string]reflect.Type{
		"gate":   reflect.TypeOf((*TableAclGate)(nil)).Elem(),
		"table":  reflect.TypeOf((*TableAclAdmin)(nil)).Elem(),
		"column": reflect.TypeOf((*ColumnAclAdmin)(nil)).Elem(),
	}
	for name, want := range types {
		comp, err := container.GetComponentByType(want)
		require.NoError(t, err, "窄接口 %s 必须能按类型解析", name)
		require.Same(t, comp.Value, container.GetComponentsByType(want)[0].Value)
		require.Len(t, container.GetComponentsByType(want), 1, "窄接口 %s 只能有一个候选组件", name)
	}
}
