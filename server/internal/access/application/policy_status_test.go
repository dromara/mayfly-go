package application

// 启用/禁用状态：一条规则的状态必须整组一致，且「禁用」= 完全不参与裁决但配置原样留着。
//
// 用例全部走真仓储（sqlite）+ 真策略来源 + 真判定门面，而不是替身自证：状态语义最容易出问题的
// 三处正好都在链路上，替身里都会绿——
//   - 整组写入（只改代表行会让同组其它行继续拦）；
//   - 候选集剔除（数据面还有按 ScopeCovers 自筛的集合路径，不经 MatchReason）；
//   - 写后失效缓存（不失效就是「点了禁用还在拦」，最长一个 TTL 后才自己好）。

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/require"
)

// statusChain 装配「配置面 + 判定面」同一条链：把策略来源接成配置面的缓存失效目标。
//
// 生产里两者是同一组 IOC 单例；测试若不接这根线，写状态后判定仍读旧候选集，
// 「刚停用还继续拦」这类缺陷就永远测不到。
func statusChain(t *testing.T) (*accessAppImpl, *policyAppImpl) {
	t.Helper()
	policyApp := setupRuleApp(t)
	source := &policySourceImpl{policyRepo: policyApp.policyRepo}
	policyApp.policyCache = source
	return &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: source}, policyApp
}

func rowsByGroup(t *testing.T, app *policyAppImpl, group string) []*entity.PolicyRecord {
	t.Helper()
	records, err := app.policyRepo.SelectByCond(context.Background(), model.NewCond().Eq("scope_group", group).OrderByAsc("id"))
	require.NoError(t, err)
	return records
}

// TestSaveRuleStoresExplicitEnabledStatus 新建规则落库的状态是显式启用，不是零值。
//
// 判定侧把 0 读成启用（见 PolicyRecord.Enabled），但状态列与「只看启用」筛选都按显式取值匹配；
// 库里留着 0 会让一条实际生效的规则在界面上显示成空白。
func TestSaveRuleStoresExplicitEnabledStatus(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, policyApp)
	require.Len(t, records, 2)
	for _, record := range records {
		require.Equal(t, entity.PolicyStatusEnabled, record.Status, "整组每行都要写显式取值")
		require.True(t, record.Enabled())
	}
}

// TestChangeRuleStatusWritesWholeGroup 禁用/启用整组生效：用户关的是「这条规则」，不是它挂的某个节点。
func TestChangeRuleStatusWritesWholeGroup(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m1/5|c1/", "default/1|m2/")))
	records := dumpGroup(t, policyApp)
	group := records[0].ScopeGroup

	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusDisabled))
	for _, record := range rowsByGroup(t, policyApp, group) {
		require.Equal(t, entity.PolicyStatusDisabled, record.Status, "只改代表行会让同组其它行继续拦")
	}

	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusEnabled))
	for _, record := range rowsByGroup(t, policyApp, group) {
		require.Equal(t, entity.PolicyStatusEnabled, record.Status, "再启用要整组回到启用")
	}
}

// TestDisabledRuleStopsBlocking 禁用的 deny 完全不参与裁决，再启用立刻恢复拦截。
func TestDisabledRuleStopsBlocking(t *testing.T) {
	app, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, dbTableRule(entity.EffectDeny, "db.table", "*", "default/2|inst1/")))
	head := dumpGroup(t, policyApp)[0]
	scope := dbScope("db1code", "default/2|inst1/22|db1code/")

	require.False(t, app.Decide(loginCtx(7), dbTable(scope, "users")).Allowed, "启用中的 deny 必须拦住")

	require.NoError(t, policyApp.ChangeRuleStatus(ctx, head.Id, entity.PolicyStatusDisabled))
	verdict := app.Decide(loginCtx(7), dbTable(scope, "users"))
	require.True(t, verdict.Allowed, "禁用后仍在拦 = 候选集没剔停用策略，或写状态后没失效缓存")

	// 再启用必须在同一次判定里生效（缓存按写入失效，而不是等 TTL 过期）
	require.NoError(t, policyApp.ChangeRuleStatus(ctx, head.Id, entity.PolicyStatusEnabled))
	require.False(t, app.Decide(loginCtx(7), dbTable(scope, "users")).Allowed, "重新启用后必须立刻恢复保护")
}

// TestDisabledRuleLeavesCandidateSet 判定路径的候选集必须整条剔掉停用策略。
//
// 只在 MatchReason 里加停用守卫是不够的：数据面还有几条集合/存在性路径（白名单、行过滤）按
// ScopeCovers/SubjectCovers 自筛，不经 MatchReason，看到停用策略就会当它生效。
func TestDisabledRuleLeavesCandidateSet(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, policyApp)
	require.Len(t, activePolicies(records), 2, "启用中的规则每行都是一个候选")

	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusDisabled))
	require.Empty(t, activePolicies(rowsByGroup(t, policyApp, records[0].ScopeGroup)), "整组停用后候选集必须为空")
}

// TestSaveRuleKeepsDisabledStatusOnEdit 编辑一条禁用中的规则不得把它启用：
// 规则表单不携带状态，因此状态以库里同组现值为准，新补挂的作用域行也沿用同一状态。
func TestSaveRuleKeepsDisabledStatusOnEdit(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, policyApp)
	group := records[0].ScopeGroup
	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusDisabled))

	rule, err := policyApp.GetRule(ctx, records[0].Id)
	require.NoError(t, err)
	require.Equal(t, entity.PolicyStatusDisabled, rule.Status, "规则视图要带上整组状态，界面才知道当前是禁用")
	rule.Remark = "改个备注"
	rule.ScopeRefs = append(rule.ScopeRefs, "default/1|m3/")
	require.NoError(t, policyApp.SaveRule(ctx, rule))

	after := rowsByGroup(t, policyApp, group)
	require.Len(t, after, 3)
	for _, record := range after {
		require.Equal(t, entity.PolicyStatusDisabled, record.Status, "编辑（含新挂节点）不得把禁用中的规则变成半启用")
	}
}

// TestChangeRuleStatusLegacyRowWithoutGroup 无组标识的历史行只改这一行。
//
// 这一条钉住一个静默的全表更新：Eq 遇零值（空 scope_group）会跳过整条条件，
// 若照抄「按组更新」的写法，一句 UPDATE 会把库里所有规则改成同一个状态。
func TestChangeRuleStatusLegacyRowWithoutGroup(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	grouped := dumpGroup(t, policyApp)
	group := grouped[0].ScopeGroup

	// 一行没有组标识的记录（迁移未跑完的中间态）：直接走仓储插入，绕开 Save 的「自动成组」
	legacy := *grouped[0]
	legacy.Id = 0
	legacy.ScopeGroup = ""
	legacy.ScopeHead = 1
	legacy.ScopeRef = "default/1|m9/"
	require.NoError(t, policyApp.policyRepo.Insert(ctx, &legacy))

	require.NoError(t, policyApp.ChangeRuleStatus(ctx, legacy.Id, entity.PolicyStatusDisabled))
	require.Equal(t, entity.PolicyStatusDisabled, mustRecord(t, policyApp, legacy.Id).Status)
	for _, record := range rowsByGroup(t, policyApp, group) {
		require.Equal(t, entity.PolicyStatusEnabled, record.Status, "改一条历史行不能连带整库")
	}
}

func mustRecord(t *testing.T, app *policyAppImpl, id uint64) *entity.PolicyRecord {
	t.Helper()
	record, err := app.GetById(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, record)
	return record
}

// TestChangeRuleStatusRejectsUnknownValue 只认两个显式取值：0（未指定）与 2 一律拒绝，
// 且一个字节都不改。认不出的值落库后，配置页与判定链会读出不一样的状态。
func TestChangeRuleStatusRejectsUnknownValue(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, policyApp)
	group := records[0].ScopeGroup

	for _, status := range []int8{0, 2, -2} {
		require.Error(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, status), "取值 %d 不在状态集内", status)
	}
	for _, record := range rowsByGroup(t, policyApp, group) {
		require.Equal(t, entity.PolicyStatusEnabled, record.Status, "拒绝的调用不得留下部分写入")
	}
}

// TestChangeRuleStatusIsIdempotent 重复设同一状态不是错误：MySQL 只回报真正被改的行，
// 影响 0 行既可能是「已经是这个状态」也可能是「规则被并发删了」，把前者报成「不存在」会让
// 前端重试与双击直接报错。
func TestChangeRuleStatusIsIdempotent(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/", "default/1|m2/")))
	records := dumpGroup(t, policyApp)

	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusDisabled))
	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusDisabled))
	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[0].Id, entity.PolicyStatusEnabled))
}

// TestGetByIdMissingReturnsNil 记录读取缺失返回 (nil, nil)：db ACL 等调用方按 nil 判定「不存在」；
// 写入口则由 getPolicyRecord 统一转 ErrPolicyNotFound，不把 ORM 哨兵透给接口层。
func TestGetByIdMissingReturnsNil(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	record, err := app.GetById(ctx, 99999)
	require.NoError(t, err)
	require.Nil(t, record)

	err = app.DeleteRule(ctx, 99999)
	require.Error(t, err)
	require.False(t, errors.Is(err, model.ErrNotFound), "写入口应输出业务错误而不是 ORM 哨兵")
}

// TestChangeRuleStatusUnknownRule 规则不存在要报错：静默成功会让界面显示已禁用而库里什么都没变。
func TestChangeRuleStatusUnknownRule(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.Error(t, policyApp.ChangeRuleStatus(ctx, 99999, entity.PolicyStatusDisabled))
	require.Error(t, policyApp.ChangeRuleStatus(ctx, 0, entity.PolicyStatusDisabled))
}

// TestListRulesFiltersByStatus 状态筛选与判定链同判据：「启用」是不等于禁用。
//
// 零值行（迁移中间态）也在「启用」里可见：它确实在参与裁决，筛掉它就是配置面说谎。
func TestListRulesFiltersByStatus(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/")))
	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m2/")))
	records := dumpGroup(t, policyApp)
	require.NoError(t, policyApp.ChangeRuleStatus(ctx, records[1].Id, entity.PolicyStatusDisabled))

	// 造一行状态为 0 的记录（等价于列刚加上、尚未回填）
	zero := *records[0]
	zero.Id = 0
	zero.Status = 0
	zero.ScopeGroup = ""
	zero.ScopeHead = 1
	zero.ScopeRef = "default/1|m8/"
	require.NoError(t, policyApp.Save(ctx, &zero))
	// 实体形态的更新会跳过零值字段，这里用补丁把状态写成 0（模拟列刚加上、回填未跑的行）
	_, err := policyApp.policyRepo.UpdateColsByCond(ctx, base.NewPatch().Set("status", 0), model.NewCond().Eq("id", zero.Id))
	require.NoError(t, err)

	count := func(status int8) int64 {
		page, err := policyApp.ListRules(ctx, &entity.PolicyQuery{Status: status, PageParam: model.PageParam{PageNum: 1, PageSize: 20}})
		require.NoError(t, err)
		return page.Total
	}
	require.Equal(t, int64(3), count(0), "不传状态看全量")
	require.Equal(t, int64(2), count(entity.PolicyStatusEnabled))
	require.Equal(t, int64(1), count(entity.PolicyStatusDisabled))

	enabled, err := policyApp.ListRules(ctx, &entity.PolicyQuery{Status: entity.PolicyStatusEnabled, PageParam: model.PageParam{PageNum: 1, PageSize: 20}})
	require.NoError(t, err)
	for _, rule := range enabled.List {
		require.NotEqual(t, entity.PolicyStatusDisabled, rule.Status)
	}
}

// TestDataPlaneSaveKeepsStatus 数据面的单条保存（表/列 ACL 开关）不带状态字段，
// 而更新走 Select("*") 全字段写入：不继承就会把这条规则已设的状态清零再被读成启用。
func TestDataPlaneSaveKeepsStatus(t *testing.T) {
	_, policyApp := statusChain(t)
	ctx := context.Background()

	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/")))
	head := dumpGroup(t, policyApp)[0]
	require.NoError(t, policyApp.ChangeRuleStatus(ctx, head.Id, entity.PolicyStatusDisabled))

	record, err := policyApp.GetById(ctx, head.Id)
	require.NoError(t, err)
	record.Remark = "数据面改了备注"
	// 数据面的开关是自己构造记录（表/列 ACL 只有那几个字段），状态位是零值：
	// 这正是「不继承就会把已设状态清掉」的现场，不能用 GetById 带回来的状态代替
	record.Status = 0
	require.NoError(t, policyApp.Save(ctx, record))

	after, err := policyApp.GetById(ctx, head.Id)
	require.NoError(t, err)
	require.Equal(t, "数据面改了备注", after.Remark)
	require.Equal(t, entity.PolicyStatusDisabled, after.Status, "改备注不是启用：状态只由整组启停入口写")
}

// TestDisabledAllowDoesNotSwitchAllowList 停用的 allow 不得把作用域切成白名单。
//
// 白名单切换这条路径不经 MatchReason（它只看「有没有 allow 模式」），所以停用守卫必须在那儿
// 也有一道；否则关掉一条 allow 会连带收走该作用域里其他人的访问（放大成拒绝）。
func TestDisabledAllowDoesNotSwitchAllowList(t *testing.T) {
	ensurePolicyTestKind()
	scope, policies := allowListScope()
	policies[0].Disabled = true
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}

	denied, err := app.DeniedNames(loginCtx(7), scope, policyTestKind, "read", []string{"t1"}, []string{"phone"})
	require.NoError(t, err)
	require.NotContains(t, denied, "phone", "停用的 allow 不该继续把白名单外的名字判为拒绝")
}

// TestExplainEchoesDisabledPolicy 诊断面必须回显停用策略：禁用与「配了但没命中」是两回事，
// 前者是管理员主动关掉的保护，后者是配置写错了。
func TestExplainEchoesDisabledPolicy(t *testing.T) {
	ensurePolicyTestKind()
	obj := tableObj("order_item")
	policies := []entity.Policy{{
		Id: 1, Scope: obj.Scope, Kind: policyTestKind, Pattern: "order_item",
		Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
		Effect:   entity.EffectDeny, Disabled: true,
	}}
	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}

	res, err := app.Explain(loginCtx(7), 7, obj)
	require.NoError(t, err)
	require.True(t, res.Verdict.Allowed, "停用的 deny 不参与裁决")
	require.Len(t, res.Hits, 1, "候选里看得见停用策略，运维才知道保护是被关掉的而不是根本没配")
	require.False(t, res.Hits[0].Matched)
	require.True(t, res.Hits[0].Disabled)
	require.Equal(t, "policy is disabled", res.Hits[0].Why)
}

// TestRecordValidateRejectsUnknownStatus 保存侧拒绝未知状态：未知取值在判定链里被读成启用，
// 而配置页会显示成空白，两者不一致就是「界面与库里不同步」的固定来源。
func TestRecordValidateRejectsUnknownStatus(t *testing.T) {
	record := &entity.PolicyRecord{
		ScopeType:   consts.ResourceTypeMachine,
		ScopeRef:    "default/1|m1/",
		ObjectKind:  "machine.command",
		Pattern:     entity.PatternFields{entity.PatternValueKey: "rm"},
		SubjectType: string(entity.SubjectAll),
		Effect:      entity.EffectDeny,
		Status:      3,
	}
	require.Error(t, record.Validate())

	record.Status = entity.PolicyStatusDisabled
	require.NoError(t, record.Validate())
	require.False(t, record.Enabled())
}

// TestVerdictErrorMapsDefaultDenyToAccessDenied 白名单默认拒绝与显式拒绝一样是明确的「无权访问」，
// 不能报成不可判定（那会把权限拒绝报成系统故障，调用方也无法按业务错误码处理）。
func TestVerdictErrorMapsDefaultDenyToAccessDenied(t *testing.T) {
	ctx := context.Background()
	policyDeny := VerdictError(ctx, entity.Verdict{Reason: entity.ReasonPolicyDeny})
	defaultDeny := VerdictError(ctx, entity.Verdict{Reason: entity.ReasonDefaultDeny})
	indeterminate := VerdictError(ctx, entity.Verdict{Reason: entity.ReasonIndeterminate})
	require.Error(t, policyDeny)
	require.Error(t, defaultDeny)
	require.Error(t, indeterminate)
	require.Equal(t, policyDeny.Error(), defaultDeny.Error(), "白名单默认拒绝与显式拒绝同码同文案")
	require.NotEqual(t, policyDeny.Error(), indeterminate.Error(), "无权访问不得映射为不可判定")
}

// TestDisabledPoliciesInvisibleToCollectionGates 停用策略不得影响任何集合/存在性路径：
// 这些路径按 ScopeCovers/SubjectCovers 自筛，不经 MatchReason，不显式跳过就会出现
// 「单对象判定不命中、集合过滤却当它生效」的分叉。
func TestDisabledPoliciesInvisibleToCollectionGates(t *testing.T) {
	ensurePolicyTestKind()
	scope := entity.Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}
	obj := entity.Object{Scope: scope, Kind: policyTestKind, Action: "read"}
	subjects := []entity.Subject{{Type: entity.SubjectAccount, Id: 7}}
	policies := []entity.Policy{
		{Id: 1, Scope: scope, Kind: policyTestKind, Pattern: "secret", Subjects: subjects, Effect: entity.EffectDeny, Disabled: true},
		{Id: 2, Scope: scope, Kind: policyTestKind, Pattern: "secret", Subjects: subjects, Effect: entity.EffectAllow, Filter: "tenant_id = 1", Disabled: true},
	}
	require.Empty(t, baseCandidates(policies, subjects, obj), "停用策略不进入集合判定候选")

	app := &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: &fakePolicySource{policies: policies}}
	covered, err := app.HasObjectPolicies(context.Background(), scope, policyTestKind)
	require.NoError(t, err)
	require.False(t, covered, "停用策略不能算对象受保护")

	filters, err := app.RowFilters(loginCtx(7), scope, policyTestKind, "read", []string{"t1"})
	require.NoError(t, err)
	require.Empty(t, filters, "停用策略不能下发行级谓词")

	has, err := app.HasPatternRules(loginCtx(7), scope, policyTestKind, "read", []string{"t1"})
	require.NoError(t, err)
	require.False(t, has, "停用策略不能触发产物级保护")
}
