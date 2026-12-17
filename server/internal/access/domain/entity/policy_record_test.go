package entity

import (
	"context"
	"strings"
	"testing"

	"mayfly-go/internal/access/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"

	"github.com/stretchr/testify/require"
)

const testKindKey = "test.table"

func registerTestKind() *ObjectKind {
	if kind, ok := GetKind(testKindKey); ok {
		return kind
	}
	kind := &ObjectKind{
		Key:           testKindKey,
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []Action{"read", "write"},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
	}
	RegisterKind(kind)
	return kind
}

func validPolicyRecord() *PolicyRecord {
	return &PolicyRecord{
		ScopeType:   consts.ResourceTypeDbName,
		ScopeRef:    "default/tag/2|inst/22|db/",
		ObjectKind:  testKindKey,
		Pattern:     PatternFields{PatternValueKey: "order_*"},
		SubjectType: string(SubjectTeam),
		SubjectIds:  []uint64{7, 8},
		Actions:     []Action{"read"},
		Effect:      EffectDeny,
	}
}

func TestPolicyRecordValidate(t *testing.T) {
	registerTestKind()
	filterKind := registerKindForTest("test.filteroptional", &ObjectKind{
		Key:           "test.filteroptional",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []Action{"read"},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
		FilterMode:    FilterOptional,
	})

	require.NoError(t, validPolicyRecord().Validate())

	cases := []struct {
		name   string
		mutate func(r *PolicyRecord)
		want   string
	}{
		{"未声明的资源类型", func(r *PolicyRecord) { r.ScopeType = 99 }, "作用域资源类型"},
		{"空作用域", func(r *PolicyRecord) { r.ScopeRef = "" }, "作用域不能为空"},
		{"未注册的种类", func(r *PolicyRecord) { r.ObjectKind = "nope" }, "未注册"},
		{"父类型不匹配", func(r *PolicyRecord) { r.ScopeType = consts.ResourceTypeMachine }, "不支持挂在资源类型"},
		{"空模式", func(r *PolicyRecord) { r.Pattern = nil }, "对象名模式不能为空"},
		{"未注册的匹配器", func(r *PolicyRecord) { r.Matcher = "nope" }, "匹配器"},
		{"空主体类型", func(r *PolicyRecord) { r.SubjectType = "" }, "主体类型不能为空"},
		// 没有主体解析实现的类型必须拒存：存得进去但永远不命中，比报错更贵
		{"无解析实现的主体类型", func(r *PolicyRecord) { r.SubjectType = "system" }, "不受支持"},
		{"全员主体带 id 列表", func(r *PolicyRecord) { r.SubjectType = string(SubjectAll) }, "不接受 id"},
		{"空主体", func(r *PolicyRecord) { r.SubjectIds = nil }, "主体不能为空"},
		{"种类不受理的动作", func(r *PolicyRecord) { r.Actions = []Action{"exec"} }, "不接受动作"},
		{"非法效果", func(r *PolicyRecord) { r.Effect = "maybe" }, "必须是 allow 或 deny"},
		{"主体 id 为 0", func(r *PolicyRecord) { r.SubjectIds = []uint64{0} }, "主体 id 不能为 0"},
		{"不支持谓词的种类带了谓词", func(r *PolicyRecord) { r.Effect = EffectAllow; r.Filter = "tenant_id = 1" }, "不支持行级谓词"},
		{"deny 策略带谓词", func(r *PolicyRecord) {
			r.ObjectKind = filterKind.Key
			r.Actions = []Action{"read"}
			r.Filter = "tenant_id = 1"
		}, "只允许配置在 allow"},
	}
	for _, c := range cases {
		record := validPolicyRecord()
		c.mutate(record)
		err := record.Validate()
		require.Error(t, err, c.name)
		require.Contains(t, err.Error(), c.want, c.name)
	}
}

func TestPolicyRecordFilterCapability(t *testing.T) {
	registerTestKind()
	kind := registerKindForTest("test.row", &ObjectKind{
		Key:           "test.row",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []Action{"read"},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
		FilterMode:    FilterRequired,
	})

	record := validPolicyRecord()
	record.ObjectKind = kind.Key
	record.Actions = []Action{"read"}
	record.Effect = EffectAllow
	record.SubjectType = string(SubjectAll)
	record.SubjectIds = nil

	// 必需的谓词为空：不能存成一条「allow 了但没有任何行约束」的规则
	require.ErrorContains(t, record.Validate(), "行级谓词不能为空")

	record.Filter = "tenant_id = 1"
	require.NoError(t, record.Validate())

	// volatile 种类没有稳定对象名，allow 名单会在下次重建后失效
	volatile := registerKindForTest("test.volatile", &ObjectKind{
		Key:           "test.volatile",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []Action{"read"},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchGlob,
		Volatile:      true,
	})
	record.ObjectKind = volatile.Key
	require.ErrorContains(t, record.Validate(), "不允许配置 allow")
	record.Effect = EffectDeny
	record.Filter = ""
	require.NoError(t, record.Validate())
}

// TestPolicyRecordWildcardUnderLiteralMatcher 精确/前缀匹配器 + 通配符模式 = 一条永不命中的规则。
//
// 这种组合不会在运行时报错，只会让 deny 形同虚设（授权面静默放大），因此必须拒存；
// 而去掉通配符或改用会展开通配符的匹配器都仍然可存——不能把「精确管控真实对象名」这条路也堵死。
func TestPolicyRecordWildcardUnderLiteralMatcher(t *testing.T) {
	registerTestKind()

	exact := validPolicyRecord() // 模式 order_*，种类默认匹配器是 glob
	exact.Matcher = MatchExact
	policyErr := AsPolicyError(exact.Validate())
	require.NotNil(t, policyErr, "精确匹配器下的通配符模式必须拒存")
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternWildcard), policyErr.MsgId)
	require.Equal(t, "matcher", policyErr.Field)

	// 英文上下文里两个插值都要落地，否则运维只能看到 {{.pattern}} 字面量
	reason := policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En))
	require.Contains(t, reason, "order_*")
	require.Contains(t, reason, "exact")
	require.NotContains(t, reason, "{{")

	// 去掉通配符即按真实对象名精确管控，照常可存
	exact.Pattern = PatternFields{PatternValueKey: "order_2026"}
	require.NoError(t, exact.Validate())

	prefix := validPolicyRecord()
	prefix.Matcher = MatchPrefix
	require.ErrorContains(t, prefix.Validate(), "永远不会命中")

	// 通配符与正则匹配器都会展开 *，不受该约束
	prefix.Matcher = MatchGlob
	require.NoError(t, prefix.Validate())
	globQuestion := validPolicyRecord()
	globQuestion.Pattern = PatternFields{PatternValueKey: "order_?026"}
	require.NoError(t, globQuestion.Validate())

	// 未显式声明匹配器时沿用种类默认（glob），单字符 ? 同样放行
	require.NoError(t, validPolicyRecord().Validate())
}

func registerKindForTest(key string, kind *ObjectKind) *ObjectKind {
	if existing, ok := GetKind(key); ok {
		return existing
	}
	RegisterKind(kind)
	return kind
}

func TestPolicyRecordRoleAndAllSubjects(t *testing.T) {
	registerTestKind()

	// 角色主体：既有 db ACL 的主体维度，已由 sys 模块提供解析实现
	role := validPolicyRecord()
	role.SubjectType = string(SubjectRole)
	require.NoError(t, role.Validate())
	require.Equal(t, []Subject{{Type: SubjectRole, Id: 7}, {Type: SubjectRole, Id: 8}}, role.ToPolicy().Subjects)

	// 全员主体：一条语义，不展开成 id 列表
	all := validPolicyRecord()
	all.SubjectType = string(SubjectAll)
	all.SubjectIds = nil
	require.NoError(t, all.Validate())
	require.Equal(t, []Subject{{Type: SubjectAll}}, all.ToPolicy().Subjects)
}

func TestPolicyRecordToPolicyExpandsSubjects(t *testing.T) {
	registerTestKind()
	record := validPolicyRecord()
	record.Id = 42

	policy := record.ToPolicy()
	require.Equal(t, uint64(42), policy.Id)
	require.Equal(t, record.ObjectKind, policy.Kind)
	require.Equal(t, "order_*", policy.Pattern, "默认 value codec 的规范匹配串即字段原文")
	require.Equal(t, "order_*", policy.DisplayPattern())
	require.Equal(t, record.Actions, policy.Actions)
	require.Equal(t, record.Effect, policy.Effect)
	require.Equal(t, []Subject{{Type: SubjectTeam, Id: 7}, {Type: SubjectTeam, Id: 8}}, policy.Subjects)
}

// TestPolicyRecordRegexPatternPreservesRawText 带归一化的种类使用正则匹配器时，
// 保存校验与 ToPolicy 都必须保留正则原文，不能把种类归一化套到正则上。
func TestPolicyRecordRegexPatternPreservesRawText(t *testing.T) {
	kind := registerKindForTest("test.regex-preserve", &ObjectKind{
		Key:           "test.regex-preserve",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []Action{"read"},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchRegex,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
	})
	record := validPolicyRecord()
	record.ObjectKind = kind.Key
	record.SubjectType = string(SubjectAll)
	record.SubjectIds = nil
	record.Actions = []Action{"read"}
	record.ScopeRef = "db1"
	record.Pattern = PatternFields{PatternValueKey: `^\D+$`}
	require.NoError(t, record.Validate(), "正则原文不能按标识符归一化后校验")

	policy := record.ToPolicy()
	require.Equal(t, `^\D+$`, policy.Pattern, "正则判定串必须保留原文（\\D 不得被改写为 \\d）")
	subjects := []Subject{{Type: SubjectAll}}
	obj := func(name string) Object {
		return Object{Scope: Scope{Type: consts.ResourceTypeDbName, Ref: "db1"}, Kind: kind.Key, Action: "read", Name: name}
	}
	require.True(t, policy.Matches(kind, subjects, obj("abc"), kind.NormalizedName("abc")), "abc 应被 ^\\D+$ 命中")
	require.False(t, policy.Matches(kind, subjects, obj("123"), kind.NormalizedName("123")), "数字串不应命中；\\D 被改写为 \\d 时结论相反")
}

// TestPolicyRecordValidateReturnsLocalizableError 拒绝原因必须结构化且可本地化。
//
// 只比对中文文案的断言会在改文案时假失败，也证明不了英文界面下拿得到英文原因；
// 应用层按 MsgId 渲染，测试也按分类断言。
func TestPolicyRecordValidateReturnsLocalizableError(t *testing.T) {
	registerTestKind()

	record := validPolicyRecord()
	record.ObjectKind = "nope"
	policyErr := AsPolicyError(record.Validate())
	require.NotNil(t, policyErr, "拒绝原因必须可本地化")
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyKindNotRegistered), policyErr.MsgId)
	require.Equal(t, "objectKind", policyErr.Field)

	// 英文上下文：插值参数不能丢，也不能漏成 {{.kind}} 字面量
	reason := policyErr.Reason(i18n.NewCtxWithLang(context.Background(), i18n.En))
	require.Contains(t, reason, "nope")
	require.NotContains(t, reason, "{{")
	require.NotContains(t, reason, "未注册")
}
