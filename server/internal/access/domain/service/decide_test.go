package service

import (
	"mayfly-go/internal/access/domain/entity"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func dbKind(effect entity.DefaultEffect) *entity.ObjectKind {
	return &entity.ObjectKind{
		Key:           "table",
		Parent:        []int8{22},
		Actions:       []entity.Action{"read", "write"},
		DefaultEffect: effect,
		Matcher:       entity.MatchGlob,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
	}
}

func accountSubject(id uint64) []entity.Subject {
	return []entity.Subject{{Type: entity.SubjectAccount, Id: id}}
}

// tableObject 构造一个库下某张表的判定对象
func tableObject(name string, action entity.Action) entity.Object {
	return entity.Object{
		Scope:  entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"},
		Kind:   "table",
		Name:   name,
		Action: action,
	}
}

func TestDecideIndeterminateInputs(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	obj := tableObject("users", "read")

	// 主体为空：无法确定"谁"，一律拒绝
	require.Equal(t, entity.ReasonIndeterminate, Decide(kind, nil, obj, nil).Reason)

	// 动作为空：判定输入不完整
	emptyAction := obj
	emptyAction.Action = ""
	require.Equal(t, entity.ReasonIndeterminate, Decide(kind, accountSubject(1), emptyAction, nil).Reason)

	// 声明了种类但未注册：漏注册声明不能当成"无规则就放行"
	require.Equal(t, entity.ReasonIndeterminate, Decide(nil, accountSubject(1), obj, nil).Reason)

	// 种类不受理该动作
	unsupported := obj
	unsupported.Action = "exec"
	require.Equal(t, entity.ReasonIndeterminate, Decide(kind, accountSubject(1), unsupported, nil).Reason)
}

func TestDecideFallsBackToKindDefaultEffect(t *testing.T) {
	obj := tableObject("users", "read")
	subjects := accountSubject(7)

	require.Equal(t, entity.ReasonDefer, Decide(dbKind(entity.DefaultDefer), subjects, obj, nil).Reason)
	require.Equal(t, entity.ReasonDefaultAllow, Decide(dbKind(entity.DefaultAllow), subjects, obj, nil).Reason)
	deny := Decide(dbKind(entity.DefaultDeny), subjects, obj, nil)
	require.Equal(t, entity.ReasonDefaultDeny, deny.Reason)
	require.False(t, deny.Allowed)
}

func TestDecidePolicyArbitration(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	subjects := accountSubject(7)
	obj := tableObject("order_item", "read")

	allow := entity.Policy{
		Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"},
		Kind: "table", Pattern: "order_*", Subjects: subjects,
		Actions: []entity.Action{"read"}, Effect: entity.EffectAllow,
	}
	denyShallow := entity.Policy{
		Id: 2, Scope: entity.Scope{Type: 2, Ref: "default/tag/"},
		Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny,
	}

	// 具体度更高者优先：库上的 allow 压过标签层的 deny
	verdict := Decide(kind, subjects, obj, []entity.Policy{denyShallow, allow})
	require.True(t, verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyAllow, verdict.Reason)
	require.Equal(t, uint64(1), verdict.PolicyId)

	// 同具体度上 deny-overrides：与顺序无关
	denySame := denyShallow
	denySame.Id = 3
	denySame.Scope = allow.Scope
	verdict = Decide(kind, subjects, obj, []entity.Policy{allow, denySame})
	require.False(t, verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason)
	require.Equal(t, uint64(3), verdict.PolicyId)

	// 更具体的一侧是 deny 时同样由 deny 生效
	denyDeep := denySame
	denyDeep.Pattern = "order_item"
	verdict = Decide(kind, subjects, obj, []entity.Policy{allow, denyDeep})
	require.False(t, verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyDeny, verdict.Reason)
}

func TestDecidePolicyMustMatchSubjectActionScopeAndName(t *testing.T) {
	kind := dbKind(entity.DefaultDeny)
	subjects := accountSubject(7)
	obj := tableObject("order_item", "read")

	base := entity.Policy{
		Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"},
		Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectAllow,
	}

	otherSubject := base
	otherSubject.Subjects = accountSubject(8)
	require.Equal(t, entity.ReasonDefaultDeny, Decide(kind, subjects, obj, []entity.Policy{otherSubject}).Reason,
		"主体不匹配的策略不得生效")

	emptySubjects := base
	emptySubjects.Subjects = nil
	require.Equal(t, entity.ReasonDefaultDeny, Decide(kind, subjects, obj, []entity.Policy{emptySubjects}).Reason,
		"空主体是「不命中任何人」，不能解释成命中所有人")

	otherAction := base
	otherAction.Actions = []entity.Action{"write"}
	require.Equal(t, entity.ReasonDefaultDeny, Decide(kind, subjects, obj, []entity.Policy{otherAction}).Reason)

	otherScopeType := base
	otherScopeType.Scope = entity.Scope{Type: 1, Ref: "default/tag/2|inst/22|db/"}
	require.Equal(t, entity.ReasonDefaultDeny, Decide(kind, subjects, obj, []entity.Policy{otherScopeType}).Reason)

	unrelatedScope := base
	unrelatedScope.Scope = entity.Scope{Type: 2, Ref: "other/tag/"}
	require.Equal(t, entity.ReasonDefaultDeny, Decide(kind, subjects, obj, []entity.Policy{unrelatedScope}).Reason,
		"策略作用域必须是对象作用域的前缀（子树继承），无关分支不得生效")

	unrelatedName := base
	unrelatedName.Pattern = "user_*"
	require.Equal(t, entity.ReasonDefaultDeny, Decide(kind, subjects, obj, []entity.Policy{unrelatedName}).Reason)
}

func TestDecideNormalizesObjectName(t *testing.T) {
	kind := dbKind(entity.DefaultDeny)
	subjects := accountSubject(7)
	// 对象名大写、策略模式小写：按种类声明归一化后必须命中
	obj := tableObject("Users", "read")
	policy := entity.Policy{
		Id: 9, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"},
		Kind: "table", Pattern: "users", Subjects: subjects, Effect: entity.EffectAllow,
	}
	verdict := Decide(kind, subjects, obj, []entity.Policy{policy})
	require.True(t, verdict.Allowed)
	require.Equal(t, entity.ReasonPolicyAllow, verdict.Reason)
}

func TestDecideWildcardActionCoversAllActions(t *testing.T) {
	kind := dbKind(entity.DefaultDeny)
	subjects := accountSubject(7)
	// Actions 为空表示该种类下全部动作
	policy := entity.Policy{
		Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"},
		Kind: "table", Pattern: "*", Subjects: subjects, Effect: entity.EffectAllow,
	}
	for _, action := range []entity.Action{"read", "write"} {
		require.True(t, Decide(kind, subjects, tableObject("users", action), []entity.Policy{policy}).Allowed)
	}
}

// TestDecideAllowListScope 白名单作用域：对策略主体而言，某库只要存在 allow 策略，
// 未命中的对象默认拒绝。不能靠「deny * + allow 表名」表达——同级 deny-overrides 会让 allow 永远不生效。
func TestDecideAllowListScope(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	obj := tableObject("users", "read")
	policies := []entity.Policy{
		{
			Id: 1, Kind: "table", Pattern: "orders", Matcher: entity.MatchExact,
			Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Effect: entity.EffectAllow,
			Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
		},
	}

	// 未命中的表在策略主体的白名单作用域内被拒
	verdict := Decide(kind, accountSubject(7), obj, policies)
	require.False(t, verdict.Allowed)
	require.Equal(t, entity.ReasonDefaultDeny, verdict.Reason)

	// 主体不覆盖时不得切模式：别人的 allow 策略不能把本账号的库切成默认拒绝
	// （跨主体权限干扰），而应回落资源树（defer）
	require.Equal(t, entity.ReasonDefer, Decide(kind, accountSubject(999), obj, policies).Reason)

	// 命中 allow 的表放行
	allowed := Decide(kind, accountSubject(7), tableObject("orders", "read"), policies)
	require.True(t, allowed.Allowed)
	require.Equal(t, entity.ReasonPolicyAllow, allowed.Reason)

	// 作用域不覆盖时不切模式：别的库未配规则就放行（defer）
	otherScope := tableObject("users", "read")
	otherScope.Scope = entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|other/"}
	require.Equal(t, entity.ReasonDefer, Decide(kind, accountSubject(7), otherScope, policies).Reason)
}

// TestDecideAllowListExemptKindSkipsDefaultDeny AllowListExempt 种类（如 db.row）的 allow
// 只按模式生效，未命中模式的对象不得被切成默认拒绝：数据面对应语义是
// 「命中表注入谓词，其他表不处理」，Explain/Decide 必须与之一致。
func TestDecideAllowListExemptKindSkipsDefaultDeny(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	kind.AllowListExempt = true
	obj := tableObject("users", "read")
	policies := []entity.Policy{
		{
			Id: 1, Kind: "table", Pattern: "orders", Matcher: entity.MatchExact,
			Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/22|db/"}, Effect: entity.EffectAllow,
			Subjects: []entity.Subject{{Type: entity.SubjectAccount, Id: 7}},
		},
	}

	// 未命中模式：不切换白名单，回落默认效果（defer），不是 default deny
	require.Equal(t, entity.ReasonDefer, Decide(kind, accountSubject(7), obj, policies).Reason)
	require.False(t, AllowListScope(kind, policies, accountSubject(7), obj))

	// 命中模式：allow 仍然按策略放行
	allowed := Decide(kind, accountSubject(7), tableObject("orders", "read"), policies)
	require.True(t, allowed.Allowed)
	require.Equal(t, entity.ReasonPolicyAllow, allowed.Reason)

	// 显式 deny 不受豁免影响
	deny := policies[0]
	deny.Id, deny.Effect, deny.Pattern, deny.Matcher = 2, entity.EffectDeny, "users", entity.MatchExact
	require.Equal(t, entity.ReasonPolicyDeny, Decide(kind, accountSubject(7), obj, []entity.Policy{deny}).Reason)

	// 同一声明未豁免时仍按白名单默认拒绝（行为只由声明位控制）
	normal := dbKind(entity.DefaultDefer)
	require.Equal(t, entity.ReasonDefaultDeny, Decide(normal, accountSubject(7), obj, policies).Reason)
	require.True(t, AllowListScope(normal, policies, accountSubject(7), obj))
}

// TestDecideCodeScopeBeatsWiderPathScope 库级编码规则必须压过实例级路径规则：
// 编码指向唯一资源，路径指向子树。具体度若按段数算（编码只有一段），
// 库级规则会输给实例级规则，与 scopeCovers 的精确相等语义正好矛盾。
func TestDecideCodeScopeBeatsWiderPathScope(t *testing.T) {
	kind := dbKind(entity.DefaultDefer)
	subjects := accountSubject(7)
	obj := entity.Object{
		Scope:  entity.Scope{Type: 2, Ref: "db1", Paths: []string{"default/tag/2|inst/22|db1/"}},
		Kind:   "table",
		Name:   "t_order",
		Action: "read",
	}
	instDeny := entity.Policy{
		Id: 1, Scope: entity.Scope{Type: 2, Ref: "default/tag/2|inst/"}, Kind: "table",
		Pattern: "*", Subjects: subjects, Effect: entity.EffectDeny,
	}
	dbAllow := entity.Policy{
		Id: 2, Scope: entity.Scope{Type: 2, Ref: "db1"}, Kind: "table",
		Pattern: "t_*", Subjects: subjects, Effect: entity.EffectAllow,
	}

	verdict := Decide(kind, subjects, obj, []entity.Policy{instDeny, dbAllow})
	require.True(t, verdict.Allowed, "单独给某个库配的规则不得输给它所在实例的规则")
	require.Equal(t, uint64(2), verdict.PolicyId)
}

// TestPolicyAllSubjectCoversEveryAccount 全员主体：不必枚举主体，任何有账号的判定都命中
func TestPolicyAllSubjectCoversEveryAccount(t *testing.T) {
	policy := entity.Policy{
		Id: 1, Kind: "table", Pattern: "secret", Matcher: entity.MatchExact,
		Scope:    entity.Scope{Type: 2, Ref: "db1"},
		Effect:   entity.EffectDeny,
		Subjects: []entity.Subject{{Type: entity.SubjectAll}},
	}
	obj := entity.Object{Scope: entity.Scope{Type: 2, Ref: "db1"}, Kind: "table", Name: "secret", Action: "read"}
	require.False(t, Decide(dbKind(entity.DefaultDefer), accountSubject(999), obj, []entity.Policy{policy}).Allowed)

	// 主体集为空（系统任务/未登录）不进入策略裁决：无法确定「谁」，按不可判定拒绝
	require.Equal(t, entity.ReasonIndeterminate, Decide(dbKind(entity.DefaultDefer), nil, obj, []entity.Policy{policy}).Reason)
}
