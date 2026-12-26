package application

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/repository"
	"mayfly-go/internal/access/infra/persistence"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var registerAccessPolicyRepoOnce sync.Once

// registerRuleTestKinds 注册本组用例需要的对象种类：Validate 会按注册表判种类是否存在，
// 而 kind 声明由各资源模块的 init 注入，单测里不跑模块 init。
func registerRuleTestKinds() {
	entity.EnsureKind(&entity.ObjectKind{
		Key:           "machine.command",
		Parent:        []int8{consts.ResourceTypeMachine},
		Actions:       []entity.Action{entity.ActionExec},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchRegex,
		FilterMode:    entity.FilterNone,
	})
	entity.EnsureKind(&entity.ObjectKind{
		Key:           "db.table",
		Parent:        []int8{consts.ResourceTypeDbName},
		DefaultEffect: entity.DefaultDefer,
		FilterMode:    entity.FilterNone,
	})
	entity.EnsureKind(&entity.ObjectKind{
		Key:           "rule.trim",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchGlob,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
		Pattern: entity.PatternSpec{
			Fields:   []entity.PatternField{{Key: "table"}},
			Codec:    ruleTrimCodec{},
			CodecKey: "rule.trim",
		},
	})
}

// ruleTrimCodec 归一化测试 codec：table 字段去空白并转小写；解码次数用于验证规则层只校验一次。
var ruleTrimDecodeCalls atomic.Int64

type ruleTrimCodec struct{}

func (ruleTrimCodec) Decode(fields entity.PatternFields) (entity.PatternValue, error) {
	ruleTrimDecodeCalls.Add(1)
	cleaned, err := entity.DecodePatternFields(fields, "table")
	if err != nil {
		return nil, err
	}
	table := strings.ToLower(strings.TrimSpace(cleaned["table"]))
	if table == "" {
		return nil, entity.PatternFieldRequiredError("table")
	}
	return table, nil
}

func (ruleTrimCodec) Encode(value entity.PatternValue) entity.PatternFields {
	table, ok := value.(string)
	if !ok || table == "" {
		return entity.PatternFields{}
	}
	return entity.PatternFields{"table": table}
}

func (ruleTrimCodec) Compile(_ *entity.ObjectKind, value entity.PatternValue) entity.CompiledPattern {
	table, _ := value.(string)
	return entity.CompiledPattern{Display: table, Normalized: table, Tail: table}
}

func (ruleTrimCodec) Legacy(raw string) entity.PatternFields {
	table := strings.ToLower(strings.TrimSpace(raw))
	if table == "" {
		return entity.PatternFields{}
	}
	return entity.PatternFields{"table": table}
}

// setupRuleApp 打开 sqlite 内存库并装配一个绑定真实仓储的策略应用。
//
// 用真仓储而不是替身：分组语义的缺陷正好落在 SQL 侧（代表行过滤、按组分页、IN 取整组），
// 替身里手写的返回值测不到这些。
func setupRuleApp(t *testing.T) *policyAppImpl {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger:               logger.Default.LogMode(logger.Silent),
		NamingStrategy:       gormx.MetaNamingStrategy(),
		DisableAutomaticPing: true,
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	// sqlite 内存库随最后一个连接关闭而消失，钉住单连接让全测试共用同一份数据
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	require.NoError(t, db.AutoMigrate(&entity.PolicyRecord{}))

	prev := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = prev })

	registerRuleTestKinds()
	registerAccessPolicyRepoOnce.Do(persistence.InitIoc)
	return &policyAppImpl{policyRepo: ioc.Get[repository.Policy]()}
}

func newRule(scopeRefs ...string) *entity.PolicyRule {
	return newRuleWithPatterns(scopeRefs, entity.PatternFields{entity.PatternValueKey: `rm`})
}

func newRuleWithPatterns(scopeRefs []string, patterns ...entity.PatternFields) *entity.PolicyRule {
	return &entity.PolicyRule{
		ScopeType:   consts.ResourceTypeMachine,
		ScopeRefs:   scopeRefs,
		ObjectKind:  "machine.command",
		Patterns:    patterns,
		Matcher:     entity.MatchRegex,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionExec},
		Effect:      entity.EffectDeny,
		Remark:      "禁用 rm",
	}
}

func dumpGroup(t *testing.T, app *policyAppImpl) []*entity.PolicyRecord {
	t.Helper()
	all, err := app.policyRepo.SelectByCond(context.Background(), model.NewCond().OrderByAsc("id"))
	require.NoError(t, err)
	return all
}

// 一条规则勾选多个资源节点：库里按节点各存一行并共享分组，且恰好一个代表行。
func TestSaveRuleExpandsScopesIntoOneGroup(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))

	records := dumpGroup(t, app)
	require.Len(t, records, 3, "三个节点应展开成三行")
	require.NotEmpty(t, records[0].ScopeGroup)
	for _, record := range records[1:] {
		require.Equal(t, records[0].ScopeGroup, record.ScopeGroup, "同一次勾选必须共享分组")
	}
	var heads int
	for _, record := range records {
		heads += int(record.ScopeHead)
	}
	require.Equal(t, 1, heads, "一个组必须恰好一个代表行，否则规则会在列表里出现多次或一次都不出现")
}

// 编辑规则时重新勾选节点：取消的必须删掉（留着就是一条仍在生效但界面上已不存在的规则），
// 新增的补上，其余保留同一分组。
func TestSaveRuleDiffsScopesOnEdit(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))
	records := dumpGroup(t, app)
	rule, err := app.GetRule(ctx, records[0].Id)
	require.NoError(t, err)
	require.Len(t, rule.ScopeRefs, 3)

	// 去掉代表行对应的节点，换成一个新节点
	rule.ScopeRefs = []string{"default/1|m1/5|c1/", "default/1|m2/", "default/1|m3/"}
	require.NoError(t, app.SaveRule(ctx, rule))

	after := dumpGroup(t, app)
	require.Len(t, after, 3, "取消勾选的节点必须被删除")
	refs := make(map[string]bool)
	for _, record := range after {
		refs[record.ScopeRef] = true
	}
	require.False(t, refs["default/1|m1/"], "被取消的节点不应残留")
	require.True(t, refs["default/1|m3/"], "新勾选的节点必须写入")
	require.Equal(t, rule.ScopeGroup, after[0].ScopeGroup, "整组仍是一条规则")

	var heads int
	var headId uint64
	for _, record := range after {
		heads += int(record.ScopeHead)
		if record.ScopeHead == 1 {
			headId = record.Id
		}
	}
	require.Equal(t, 1, heads, "删掉代表行后必须把代表位转给同组下一行")
	require.Equal(t, headId, rule.Id, "代表行切换后必须回写 rule.Id，失败重试才不会拿着已删除的旧 id")
	require.Equal(t, after[0].ScopeGroup, rule.ScopeGroup)
}

// 无组标识的历史行（迁移中间态）必须能正常出现在列表、按节点搜索、回显并编辑迁移：
// 读路径丢规则或编辑时新插一行留下旧行，都会让「看不见的旧规则」继续生效。
func TestLegacyRowWithoutScopeGroupSurvivesListSearchAndSave(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	legacy := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeMachine,
		ScopeRef:    "default/1|legacy/",
		ObjectKind:  "machine.command",
		Pattern:     entity.PatternFields{entity.PatternValueKey: `rm`},
		Matcher:     entity.MatchRegex,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionExec},
		Effect:      entity.EffectDeny,
		Remark:      "legacy",
		// 历史行没有组标识，代表位也可能尚未回填（零值）
	}
	require.NoError(t, app.policyRepo.Insert(ctx, legacy))
	require.NotZero(t, legacy.Id)

	// 列表按代表行分页且要回灌整组：无组标识的行不能被丢掉
	page, err := app.ListRules(ctx, &entity.PolicyQuery{PageParam: model.PageParam{PageNum: 1, PageSize: 10}})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total, "无组标识的历史行不能从列表丢失")
	require.Len(t, page.List, 1)
	require.Equal(t, []string{"default/1|legacy/"}, page.List[0].ScopeRefs)

	// 按节点搜索：命中非代表行/无组行的 id 也必须能被查询条件覆盖
	found, err := app.ListRules(ctx, &entity.PolicyQuery{
		PageParam: model.PageParam{PageNum: 1, PageSize: 10},
		ScopeRef:  "default/1|legacy/",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, found.Total, "按节点搜索必须命中无组标识的历史行")
	require.Len(t, found.List, 1)

	rule, err := app.GetRule(ctx, legacy.Id)
	require.NoError(t, err)
	require.Equal(t, legacyGroup(legacy.Id), rule.ScopeGroup)
	require.Equal(t, "legacy", rule.Remark)

	// 编辑历史行：原行原地更新并迁移组标识，新节点新插，不能重复插入留下旧行
	rule.ScopeRefs = []string{"default/1|legacy/", "default/1|legacy2/"}
	rule.Remark = "edited"
	require.NoError(t, app.SaveRule(ctx, rule))

	all := dumpGroup(t, app)
	require.Len(t, all, 2, "编辑历史行必须更新原行并新增节点，不能重复插入留下旧行")
	require.Equal(t, legacyGroup(legacy.Id), rule.ScopeGroup)
	require.Equal(t, legacy.Id, rule.Id, "原代表行保留并回写到 rule.Id")
	var migrated *entity.PolicyRecord
	var heads int
	for _, record := range all {
		require.Equal(t, legacyGroup(legacy.Id), record.ScopeGroup, "历史行必须迁移到组标识")
		heads += int(record.ScopeHead)
		if record.Id == legacy.Id {
			migrated = record
		}
	}
	require.NotNil(t, migrated)
	require.Equal(t, "edited", migrated.Remark)
	require.Equal(t, 1, heads)
}

// 同组同引用出现重复行（并发旁路写入的历史遗留）：保存必须把它收掉。
//
// 留着不只是多一行数据：规则视图不去重，列表会把同一条规则显示成挂了两个相同节点；
// 而 diff 只比对到保留的那一行，用户无论怎么保存都去不掉它。
func TestSaveRuleRemovesDuplicatedScopeRow(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, app)
	group := records[0].ScopeGroup

	// 再插一行与 m1 同引用的记录（等价于两次并发保存各插了一行）
	dup := *records[0]
	dup.Id = 0
	dup.ScopeHead = 0
	require.NoError(t, app.policyRepo.Insert(ctx, &dup))

	rule, err := app.GetRule(ctx, records[0].Id)
	require.NoError(t, err)
	require.NoError(t, app.SaveRule(ctx, rule))

	after, err := app.policyRepo.SelectByCond(ctx, model.NewCond().Eq("scope_group", group).OrderByAsc("id"))
	require.NoError(t, err)
	require.Len(t, after, 2, "重复的作用域行应被保存收掉")
	seen := make(map[string]bool, len(after))
	for _, record := range after {
		require.False(t, seen[record.ScopeRef], "同组内同一作用域引用只能有一行：%s", record.ScopeRef)
		seen[record.ScopeRef] = true
	}
	var heads int
	for _, record := range after {
		heads += int(record.ScopeHead)
	}
	require.Equal(t, 1, heads, "清掉重复行后仍要恰好一个代表行")
}

// 删除按规则删：删的是「这条命令禁用规则」，不是它挂的某一个节点。
func TestDeleteRuleRemovesWholeGroup(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))
	head := dumpGroup(t, app)[0]

	require.NoError(t, app.DeleteRule(ctx, head.Id))
	require.Empty(t, dumpGroup(t, app), "整组都要删掉，留下任意一行都意味着界面上已不存在的规则仍在拦截")
}

// 列表按规则分页：一条挂 3 个节点的规则算 1 条而不是 3 条。
func TestListRulesPaginatesByRule(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))
	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m9/")))

	page, err := app.ListRules(ctx, &entity.PolicyQuery{PageParam: model.PageParam{PageNum: 1, PageSize: 10}})
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total, "总数按规则计，不是按记录行计")
	require.Len(t, page.List, 2)
	require.Len(t, page.List[0].ScopeRefs, 3, "整组作用域要一起回灌，否则一条规则在列表里显示成三条")
	require.Len(t, page.List[1].ScopeRefs, 1)
}

// 按作用域搜索时，命中的可能不是代表行：必须先回查分组再按组分页，
// 否则用户会遇到「规则确实挂着这个节点，搜这个节点却搜不到」。
func TestListRulesSearchByNonHeadScopeRef(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))

	page, err := app.ListRules(ctx, &entity.PolicyQuery{
		PageParam: model.PageParam{PageNum: 1, PageSize: 10},
		ScopeRef:  "default/1|m2/",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Len(t, page.List, 1)
	require.ElementsMatch(t, []string{"default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/"}, page.List[0].ScopeRefs)
}

// 拆行不能改变判定语义：对象命中组内任意一个节点都应算这条规则命中。
func TestRuleScopesAreEachMatchable(t *testing.T) {
	records := []*entity.PolicyRecord{
		{ScopeType: 1, ScopeRef: "default/1|m1/", ScopeHead: 1},
		{ScopeType: 1, ScopeRef: "default/1|m1/5|c1/"},
	}
	rule := entity.NewPolicyRule(records)
	require.Len(t, rule.ScopeRefs, 2, "聚合视图必须同时看到两个节点")

	policies := make([]entity.Policy, 0, len(records))
	for _, record := range records {
		policies = append(policies, entity.Policy{Scope: entity.Scope{Type: record.ScopeType, Ref: record.ScopeRef}})
	}
	// 机器节点与其下凭证节点各自覆盖对应对象：凭证对象只拿得到自己的路径时，挂在机器上的规则仍要覆盖它
	require.True(t, policies[0].ScopeCovers(entity.Scope{Type: consts.ResourceTypeMachine, Ref: "m1code", Paths: []string{"default/1|m1/", "default/1|m1/5|c1/"}}))
	require.True(t, policies[1].ScopeCovers(entity.Scope{Type: consts.ResourceTypeMachine, Ref: "c1code", Paths: []string{"default/1|m1/5|c1/"}}))
	require.False(t, policies[1].ScopeCovers(entity.Scope{Type: consts.ResourceTypeMachine, Ref: "other", Paths: []string{"default/1|m2/"}}), "未勾选的节点不能被覆盖")
}

// 数据面单条入口（表/列 ACL 开关）也必须满足组不变式，否则它写的规则在策略页看不见。
func TestSaveSingleRecordFormsOwnGroup(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	record := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeDbName,
		ScopeRef:    "default/2|inst/22|db1/",
		ObjectKind:  "db.table",
		Pattern:     entity.PatternFields{entity.PatternValueKey: "t_order"},
		SubjectType: string(entity.SubjectAll),
		Effect:      entity.EffectAllow,
	}
	require.NoError(t, app.Save(ctx, record))
	require.NotEmpty(t, record.ScopeGroup, "单条写入也要有分组标识")
	require.EqualValues(t, 1, record.ScopeHead)

	page, err := app.ListRules(ctx, &entity.PolicyQuery{PageParam: model.PageParam{PageNum: 1, PageSize: 10}, ScopeType: consts.ResourceTypeDbName})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total, "数据面写的策略应出现在规则列表里")
	require.Equal(t, []string{"default/2|inst/22|db1/"}, page.List[0].ScopeRefs)
}

// 空作用域集合必须报错而不是静默落一条永不生效的记录。
func TestSaveRuleRejectsEmptyScopes(t *testing.T) {
	app := setupRuleApp(t)

	require.Error(t, app.SaveRule(context.Background(), newRule()))
	require.Error(t, app.SaveRule(context.Background(), newRule("")))
	require.Empty(t, dumpGroup(t, app), "校验失败不得留下半截写入")
}

// 重复勾选同一节点只应落一行。
func TestSaveRuleDedupesScopes(t *testing.T) {
	app := setupRuleApp(t)

	require.NoError(t, app.SaveRule(context.Background(), newRule("default/1|m1/", "default/1|m1/", "default/1|m2/")))
	require.Len(t, dumpGroup(t, app), 2)
}

// 组里残留一个「本次没碰到的行」且它带着代表位时，下一次保存必须把它清扫掉。
//
// 逐行改「本次处理到的记录」做不到这件事：并发写入造成组内同一个作用域引用重复时，
// 按引用建索引只会记住后写入的那一行，早先那一行既不在保留行也不在删除行里（它的引用仍被wanted），
// 于是它库里的 scope_head=1 永远没人去改——列表按代表行分页，同一条规则就此显示两次。
// 保留行的整行更新盖不到它，所以必须按组清扫（只靠 Select("*") 会漏进未覆盖行）。
func TestSaveRuleSweepsStaleGroupHead(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))
	records := dumpGroup(t, app)
	require.Len(t, records, 3)

	// 先给「稍后会被同引用后写入行顶替」的那一行打上代表位，再插入同引用的重复行：
	// 按引用建索引只记住后写入的行，于是前面这行既不进保留行也不进删除行（它的引用仍被 wanted），
	// 正好构成「本次 diff 没碰到的残留代表行」
	stale := records[1]
	stale.ScopeHead = 1
	require.NoError(t, app.policyRepo.UpdateById(ctx, stale, "scope_head"))
	dup := *records[1]
	dup.Id = 0
	dup.ScopeHead = 0
	require.NoError(t, app.policyRepo.Insert(ctx, &dup))
	require.Equal(t, 2, countHeads(t, app), "植入后组内应有两个代表行（用例前提，也说明库里没有唯一约束兜底）")

	rule, err := app.GetRule(ctx, records[0].Id)
	require.NoError(t, err)
	require.NoError(t, app.SaveRule(ctx, rule))

	after := dumpGroup(t, app)
	heads := make([]uint64, 0, len(after))
	for _, record := range after {
		if record.ScopeHead == 1 {
			heads = append(heads, record.Id)
		}
	}
	require.Len(t, heads, 1, "每次保存都必须把组代表位收敛到唯一一行")
	require.Equal(t, after[0].Id, heads[0], "代表行取组内最小 id")
}

func countHeads(t *testing.T, app *policyAppImpl) int {
	t.Helper()
	heads := 0
	for _, record := range dumpGroup(t, app) {
		heads += int(record.ScopeHead)
	}
	return heads
}

// 数据面单条入口删掉组里最后一行：组已整体删空，不能因为没有代表行而报错。
func TestDeleteLastRecordInGroupSucceeds(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	record := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeDbName,
		ScopeRef:    "default/2|inst/22|db2/",
		ObjectKind:  "db.table",
		Pattern:     entity.PatternFields{entity.PatternValueKey: "t_order"},
		SubjectType: string(entity.SubjectAll),
		Effect:      entity.EffectAllow,
	}
	require.NoError(t, app.Save(ctx, record))
	require.NoError(t, app.Delete(ctx, record.Id))
	require.Empty(t, dumpGroup(t, app))
}

// 代表位落不到任何一行时必须报错而不是静默成功。
//
// 「有存活行却没有代表行」意味着规则从列表集体隐身——看不见也就改不动、删不掉，而库里它仍在
// 参与判定（授权面被静默改掉）。报错只损失这一次保存，静默成功损失的是收不回来的权限。
func TestApplyGroupHeadGuardsInvariants(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	group := dumpGroup(t, app)[0].ScopeGroup

	// 事务外读到的代表行已被别处删掉：置 1 落不到任何一行
	require.Error(t, app.applyGroupHead(ctx, group, 999999))
	// 调用方以为组已删空，但组里还有存活行且此时一个代表行都没有
	require.Error(t, app.applyGroupHead(ctx, group, 0))
	// 整体删空的组没有代表行是正常态，不能报错
	require.NoError(t, app.applyGroupHead(ctx, "g_not_exists", 0))
}

// TestSaveRecordAlwaysMintsOwnGroup 记录粒度新建永远自成一组并置唯一代表行：
// 即使调用方带入别的规则的分组与代表位，也不能误挂进已有组或制造双代表行。
func TestSaveRecordAlwaysMintsOwnGroup(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	existing := dumpGroup(t, app)
	existingGroup := existing[0].ScopeGroup

	record := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeMachine,
		ScopeRef:    "default/1|m9/",
		ScopeGroup:  existingGroup,
		ScopeHead:   0,
		ObjectKind:  "machine.command",
		Pattern:     entity.PatternFields{entity.PatternValueKey: `ls`},
		Matcher:     entity.MatchRegex,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionExec},
		Effect:      entity.EffectDeny,
	}
	require.NoError(t, app.Save(ctx, record))
	require.NotEqual(t, existingGroup, record.ScopeGroup, "记录粒度新建不得加入已有规则组")
	require.EqualValues(t, 1, record.ScopeHead, "新组必须自身唯一代表行")

	oldRows := rowsByGroup(t, app, existingGroup)
	require.Len(t, oldRows, 2, "已有规则组不得被新建记录影响")
	oldHeads := 0
	for _, row := range oldRows {
		oldHeads += int(row.ScopeHead)
	}
	require.Equal(t, 1, oldHeads, "已有组仍必须恰好一个代表行")

	newRows := rowsByGroup(t, app, record.ScopeGroup)
	require.Len(t, newRows, 1, "新记录自成单行组")
	require.EqualValues(t, 1, newRows[0].ScopeHead)
}

// TestSaveRecordRejectsSharedGroupUpdate 记录粒度不能只改多作用域规则组里的一行：
// 组字段必须整组一致，否则会造成组字段分叉或越过当前资源配置权限改到其它节点。
func TestSaveRecordRejectsSharedGroupUpdate(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, app)
	require.Len(t, records, 2)

	target := *records[0]
	target.Remark = "split-only-one-row"
	require.Error(t, app.Save(ctx, &target), "多作用域规则必须走规则粒度整体编辑")

	after := dumpGroup(t, app)
	require.Len(t, after, 2, "拒绝的调用不得留下部分写入")
	for _, record := range after {
		require.Equal(t, "禁用 rm", record.Remark, "记录粒度拒绝后组内字段必须保持原样：%d", record.Id)
	}
	require.Equal(t, 1, countHeads(t, app))
}

// TestSaveRecordLegacyRowMigratesAndKeepsStatus 记录粒度更新历史无组行：
// 就地迁移为独立分组并置代表行；状态只由启停入口写，调用方显式带状态也不得改写。
func TestSaveRecordLegacyRowMigratesAndKeepsStatus(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	legacy := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeMachine,
		ScopeRef:    "default/1|legacy-record/",
		ObjectKind:  "machine.command",
		Pattern:     entity.PatternFields{entity.PatternValueKey: `rm`},
		Matcher:     entity.MatchRegex,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionExec},
		Effect:      entity.EffectDeny,
		Status:      entity.PolicyStatusDisabled,
	}
	require.NoError(t, app.policyRepo.Insert(ctx, legacy))

	loaded, err := app.GetById(ctx, legacy.Id)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	loaded.Remark = "record-edited"
	loaded.Status = entity.PolicyStatusEnabled // 调用方显式带状态：记录粒度保存不得改状态
	require.NoError(t, app.Save(ctx, loaded))

	after, err := app.GetById(ctx, legacy.Id)
	require.NoError(t, err)
	require.NotNil(t, after)
	require.Equal(t, "record-edited", after.Remark)
	require.Equal(t, entity.PolicyStatusDisabled, after.Status, "状态只由整组启停入口写")
	require.Equal(t, legacyGroup(legacy.Id), after.ScopeGroup, "历史无组行必须迁移到独立分组")
	require.EqualValues(t, 1, after.ScopeHead, "单行组必须恰好一个代表行")
}

// TestSaveRuleCreateIgnoresCallerScopeGroup 规则粒度新建的分组标识也由服务端签发：
// 带着调用方传入的旧组标识不能并入或改写已有规则组。
func TestSaveRuleCreateIgnoresCallerScopeGroup(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	existing := dumpGroup(t, app)
	existingGroup := existing[0].ScopeGroup

	intruder := newRule("default/1|m9/")
	intruder.ScopeGroup = existingGroup
	require.NoError(t, app.SaveRule(ctx, intruder))
	require.NotEqual(t, existingGroup, intruder.ScopeGroup, "新建规则不得沿用调用方传入的分组标识")
	require.NotZero(t, intruder.Id)

	require.Len(t, rowsByGroup(t, app, existingGroup), 2, "已有规则组不得被新建规则改写/删行")
	newRows := rowsByGroup(t, app, intruder.ScopeGroup)
	require.Len(t, newRows, 1)
	require.Equal(t, []string{"default/1|m9/"}, []string{newRows[0].ScopeRef})
}

// TestDeleteRecordFromSharedGroupKeepsHeadInvariant 记录粒度删除多作用域规则的某一行：
// 只删这一行，同组剩余行必须仍恰好有一个代表行且规则视图可见。
func TestDeleteRecordFromSharedGroupKeepsHeadInvariant(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	require.NoError(t, app.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, app)
	require.Len(t, records, 2)

	require.NoError(t, app.Delete(ctx, records[0].Id))
	after := dumpGroup(t, app)
	require.Len(t, after, 1, "记录粒度删除只删当前行，不连带同组其它节点")
	require.Equal(t, "default/1|m2/", after[0].ScopeRef)
	require.EqualValues(t, 1, after[0].ScopeHead, "删掉代表行后代表位必须转给同组剩余行")

	rule, err := app.GetRule(ctx, after[0].Id)
	require.NoError(t, err)
	require.Equal(t, []string{"default/1|m2/"}, rule.ScopeRefs)
}

// 一条规则配置多个对象名模式（如多条命令正则）：存储展开为同组多行、列表与编辑仍是一条规则。
func TestSaveRuleKeepsMultiplePatternsInOneRule(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	rule := newRuleWithPatterns(
		[]string{"default/1|m1/"},
		entity.PatternFields{entity.PatternValueKey: `rm`},
		entity.PatternFields{entity.PatternValueKey: `mkfs`},
		entity.PatternFields{entity.PatternValueKey: `^systemctl`},
	)
	require.NoError(t, app.SaveRule(ctx, rule))

	records := dumpGroup(t, app)
	require.Len(t, records, 3, "三个模式应展开成同组三行记录")
	var heads int
	for _, record := range records {
		require.Equal(t, rule.ScopeGroup, record.ScopeGroup)
		heads += int(record.ScopeHead)
	}
	require.Equal(t, 1, heads)

	loaded, err := app.GetRule(ctx, rule.Id)
	require.NoError(t, err)
	require.Equal(t, []string{"default/1|m1/"}, loaded.ScopeRefs)
	require.Len(t, loaded.Patterns, 3, "编辑回显必须带回全部模式")
	require.Equal(t, "rm", loaded.Patterns[0].Get(entity.PatternValueKey))
	require.Equal(t, "mkfs", loaded.Patterns[1].Get(entity.PatternValueKey))
	require.Equal(t, "^systemctl", loaded.Patterns[2].Get(entity.PatternValueKey))

	page, err := app.ListRules(ctx, &entity.PolicyQuery{PageParam: model.PageParam{PageNum: 1, PageSize: 10}})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total, "多个模式仍只算一条规则")
	require.Len(t, page.List, 1)
	require.Len(t, page.List[0].Patterns, 3)
}

// 多个作用域 × 多个模式：存储展开为笛卡尔积的行，每组仍只有一个代表行。
func TestSaveRuleExpandsScopesAndPatternsCartesian(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	rule := newRuleWithPatterns(
		[]string{"default/1|m1/", "default/1|m2/"},
		entity.PatternFields{entity.PatternValueKey: `rm`},
		entity.PatternFields{entity.PatternValueKey: `mkfs`},
	)
	require.NoError(t, app.SaveRule(ctx, rule))

	records := dumpGroup(t, app)
	require.Len(t, records, 4, "2 个作用域 × 2 个模式 = 4 行")
	keys := make(map[string]bool, len(records))
	var heads int
	for _, record := range records {
		keys[record.ScopeRef+"|"+record.Pattern.Get(entity.PatternValueKey)] = true
		heads += int(record.ScopeHead)
	}
	for _, ref := range []string{"default/1|m1/", "default/1|m2/"} {
		for _, pattern := range []string{"rm", "mkfs"} {
			require.True(t, keys[ref+"|"+pattern], "缺少组合 %s × %s", ref, pattern)
		}
	}
	require.Equal(t, 1, heads)

	loaded, err := app.GetRule(ctx, rule.Id)
	require.NoError(t, err)
	require.Equal(t, []string{"default/1|m1/", "default/1|m2/"}, loaded.ScopeRefs)
	require.Len(t, loaded.Patterns, 2)

	page, err := app.ListRules(ctx, &entity.PolicyQuery{
		PageParam: model.PageParam{PageNum: 1, PageSize: 10},
		ScopeRef:  "default/1|m2/",
		Keyword:   "mkfs",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
}

// 编辑规则时增删模式：按（作用域，模式） diff，保留的模式沿用原行，删掉的模式被清掉。
func TestSaveRuleDiffsPatternsOnEdit(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	rule := newRuleWithPatterns(
		[]string{"default/1|m1/"},
		entity.PatternFields{entity.PatternValueKey: `rm`},
		entity.PatternFields{entity.PatternValueKey: `mkfs`},
	)
	require.NoError(t, app.SaveRule(ctx, rule))
	before := dumpGroup(t, app)
	keepId := before[0].Id

	loaded, err := app.GetRule(ctx, rule.Id)
	require.NoError(t, err)
	loaded.Patterns = []entity.PatternFields{
		{entity.PatternValueKey: `rm`},
		{entity.PatternValueKey: `systemctl`},
	}
	require.NoError(t, app.SaveRule(ctx, loaded))

	after := dumpGroup(t, app)
	require.Len(t, after, 2, "删掉一个模式并新增一个后仍为两行")
	patterns := make(map[string]string)
	var heads int
	for _, record := range after {
		patterns[record.Pattern.Get(entity.PatternValueKey)] = record.ScopeRef
		heads += int(record.ScopeHead)
	}
	require.Contains(t, patterns, "rm")
	require.Contains(t, patterns, "systemctl")
	require.NotContains(t, patterns, "mkfs", "被删除的模式不得残留生效")
	require.Equal(t, 1, heads, "删掉代表行后仍要恰好一个代表行")
	require.NotZero(t, keepId)

	final, err := app.GetRule(ctx, loaded.Id)
	require.NoError(t, err)
	require.Len(t, final.Patterns, 2)
}

// 重复模式只落一行，不能凭空多出一条等价记录。
func TestSaveRuleDedupesPatterns(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	rule := newRuleWithPatterns(
		[]string{"default/1|m1/"},
		entity.PatternFields{entity.PatternValueKey: `rm`},
		entity.PatternFields{entity.PatternValueKey: `rm`},
	)
	require.NoError(t, app.SaveRule(ctx, rule))
	require.Len(t, dumpGroup(t, app), 1, "重复模式应去重")
}

// 空模式集必须报错而不是静默落一条空规则；空模式项交给记录校验拒绝。
func TestSaveRuleRejectsEmptyPatterns(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	rule := newRule("default/1|m1/")
	rule.Patterns = nil
	require.Error(t, app.SaveRule(ctx, rule))

	rule.Patterns = []entity.PatternFields{{}}
	require.Error(t, app.SaveRule(ctx, rule))
	require.Empty(t, dumpGroup(t, app), "校验失败不得留下半截写入")
}

// 关键词搜索必须命中组内非代表行上的模式：多模式规则存成多行，代表行只装着其中一个模式。
func TestListRulesKeywordMatchesNonHeadPatternRow(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	rule := newRuleWithPatterns(
		[]string{"default/1|m1/"},
		entity.PatternFields{entity.PatternValueKey: `rm`},
		entity.PatternFields{entity.PatternValueKey: `mkfs`},
	)
	require.NoError(t, app.SaveRule(ctx, rule))

	for _, keyword := range []string{"rm", "mkfs"} {
		page, err := app.ListRules(ctx, &entity.PolicyQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   keyword,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total, "关键词 %q 必须命中多模式规则", keyword)
	}
	page, err := app.ListRules(ctx, &entity.PolicyQuery{
		PageParam: model.PageParam{PageNum: 1, PageSize: 10},
		Keyword:   "systemctl",
	})
	require.NoError(t, err)
	require.EqualValues(t, 0, page.Total)
}

// 多模式规则判定：任一（作用域，模式）行命中即生效，不命中的命令不受影响。
func TestMultiPatternRuleEachPatternHits(t *testing.T) {
	app, policyApp := inheritApp(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRuleWithPatterns(
		[]string{"default/1|m1/"},
		entity.PatternFields{entity.PatternValueKey: `^rm\b`},
		entity.PatternFields{entity.PatternValueKey: `^mkfs\b`},
	)))

	scope := entity.Scope{Type: consts.ResourceTypeMachine, Ref: "m1code", Paths: []string{"default/1|m1/"}}
	for _, name := range []string{"rm -rf /", "mkfs.ext4 /dev/sda"} {
		verdict := app.Decide(loginCtx(7), entity.Object{
			Scope: scope, Kind: "machine.command", Name: name, Action: entity.ActionExec,
		})
		require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason, "命令 %q 应被对应模式拦截", name)
	}
	verdict := app.Decide(loginCtx(7), entity.Object{
		Scope: scope, Kind: "machine.command", Name: "ls -l", Action: entity.ActionExec,
	})
	require.NotEqual(t, entity.ReasonPolicyDeny, verdict.Reason)
}

// SaveRule 在规则层只校验/规范化一次：语义等价的模式归一后去重、解码次数不随作用域数放大。
func TestSaveRuleValidatesAndNormalizesPatternsOnce(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()
	ruleTrimDecodeCalls.Store(0)

	rule := newRuleWithPatterns(
		[]string{"default/1|m1/", "default/1|m2/"},
		entity.PatternFields{"table": " T_A "},
		entity.PatternFields{"table": "t_a"},
		entity.PatternFields{"table": "t_b"},
	)
	rule.ScopeType = consts.ResourceTypeDbName
	rule.ObjectKind = "rule.trim"
	rule.Actions = []entity.Action{entity.ActionAccess}
	require.NoError(t, app.SaveRule(ctx, rule))

	records := dumpGroup(t, app)
	require.Len(t, records, 4, "2 个作用域 × 规范化去重后的 2 个模式")
	for _, record := range records {
		require.Contains(t, []string{"t_a", "t_b"}, record.Pattern.Get("table"))
	}
	require.EqualValues(t, 3, ruleTrimDecodeCalls.Load(), "每个原始模式只解码一次，不按作用域×模式重复校验")
}

// 数据面单条保存同样按种类 codec 规范化模式后落库，保证保存 diff 的键稳定。
func TestSaveRecordNormalizesPatternBeforePersist(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	record := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeDbName,
		ScopeRef:    "dbCode",
		ObjectKind:  "rule.trim",
		Pattern:     entity.PatternFields{"table": " T_A "},
		Matcher:     entity.MatchExact,
		SubjectType: string(entity.SubjectAll),
		Actions:     []entity.Action{entity.ActionAccess},
		Effect:      entity.EffectDeny,
	}
	require.NoError(t, app.Save(ctx, record))

	stored, err := app.GetById(ctx, record.Id)
	require.NoError(t, err)
	require.Equal(t, entity.PatternFields{"table": "t_a"}, stored.Pattern, "落库模式必须是 codec 规范化后的形态")
}
