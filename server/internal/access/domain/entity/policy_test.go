package entity

import (
	"testing"

	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// TestScopeCoversCodeIsExact 编码型作用域必须精确相等：
// 编码是随机短串，用前缀会把 db1 的策略溢出到 db12（权限放大）。
func TestScopeCoversCodeIsExact(t *testing.T) {
	policy := Policy{Scope: Scope{Type: 22, Ref: "db1"}}

	require.True(t, policy.scopeCovers(Scope{Type: 22, Ref: "db1"}))
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: "db12"}), "编码前缀不得视为覆盖")
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: ""}))
	require.False(t, policy.scopeCovers(Scope{Type: 3, Ref: "db1"}), "类型不同不得覆盖")
}

// TestScopeCoversPathIsSubtree 路径型作用域按子树覆盖：策略挂在标签/实例节点上时，
// 子资源（库下的表）只带库编码与挂载路径，必须能被父路径覆盖。
func TestScopeCoversPathIsSubtree(t *testing.T) {
	policy := Policy{Scope: Scope{Type: 22, Ref: "default/2|inst/"}}

	require.True(t, policy.scopeCovers(Scope{Type: 22, Ref: "db1", Paths: []string{"default/2|inst/22|db1/"}}))
	require.True(t, policy.scopeCovers(Scope{Type: 22, Ref: "default/2|inst/22|db1/"}))
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: "db1", Paths: []string{"other/2|inst/22|db1/"}}))
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: "db1"}))
}

// TestScopeCoversPathRespectsSegmentBoundary 没有结尾斜杠的作用域也必须按段比较：
// `.../db` 不能覆盖 `.../db2/`，否则一条 allow 会溢出到名字以 db 开头的兄弟资源。
func TestScopeCoversPathRespectsSegmentBoundary(t *testing.T) {
	policy := Policy{Scope: Scope{Type: 22, Ref: "default/2|inst/22|db"}}

	require.True(t, policy.scopeCovers(Scope{Type: 22, Ref: "default/2|inst/22|db/"}))
	require.True(t, policy.scopeCovers(Scope{Type: 22, Ref: "db", Paths: []string{"default/2|inst/22|db/"}}))
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: "default/2|inst/22|db2/"}))
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: "db2", Paths: []string{"default/2|inst/22|db2/"}}))
}

// TestScopeCoversEmptyRefCoversNothing 空作用域不覆盖任何对象：写入侧（表单必填、Validate、
// 迁移）禁止产生空作用域，判定侧也不保留「覆盖该类型下全部资源」这条语义——
// 一条空作用域的 deny 会拒绝整个资源类型。空主体则相反（不命中任何人），两者不要混淆。
func TestScopeCoversEmptyRefCoversNothing(t *testing.T) {
	policy := Policy{Scope: Scope{Type: 22}}
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: "anything"}))
	require.False(t, policy.scopeCovers(Scope{Type: 22, Ref: ""}))

	noSubject := Policy{Scope: Scope{Type: 22, Ref: ""}, Subjects: nil}
	require.False(t, noSubject.subjectCovers([]Subject{{Type: SubjectAccount, Id: 1}}))
}

// TestScopeSpecificityOrdersByCoverage 具体度必须与 scopeCovers 的覆盖范围同向：
// 覆盖范围越小越具体。编码型指向唯一资源，必须压过任何路径子树——
// 否则「给某个库单独配的规则」会输给「给它所在实例/标签配的规则」。
func TestScopeSpecificityOrdersByCoverage(t *testing.T) {
	empty := Scope{Type: 22}
	code := Scope{Type: 22, Ref: "db1"}
	tagPath := Scope{Type: 22, Ref: "default/"}
	instPath := Scope{Type: 22, Ref: "default/2|inst/"}
	dbPath := Scope{Type: 22, Ref: "default/2|inst/22|db1/"}

	require.Equal(t, 0, empty.Specificity(), "空引用不覆盖任何对象，不进入具体度比较")
	require.Equal(t, 1, tagPath.Specificity(), "单段路径仍是路径：判别式看的是原值里有没有分隔符，不是裁剪后")
	require.Less(t, tagPath.Specificity(), instPath.Specificity())
	require.Less(t, instPath.Specificity(), dbPath.Specificity(), "路径越深覆盖范围越小")
	require.Less(t, dbPath.Specificity(), code.Specificity(), "编码精确指向唯一资源，必须比任何路径子树都具体")

	// 尾斜杠不影响段数：同一路径的两种写法具体度相同
	require.Equal(t, dbPath.Specificity(), Scope{Type: 22, Ref: "default/2|inst/22|db1"}.Specificity())
}

// TestScopeCoversResourceTreeLevels 三层资源树（目录 → 机器 → 授权凭证）上的勾选语义：
// 勾父节点即适用其下子/孙节点；只勾某个凭证则只对该账号生效，不外溢到同机兄弟账号，
// 也不反向管机器节点自身的对象。
//
// 判定对象的形状与执行入口一致（见 machine.application.machineCmdScope）：Ref 是机器编码，
// Paths 是本次使用的凭证挂载路径——所以「父节点覆盖子孙」只能靠 Paths 的前缀关系成立。
func TestScopeCoversResourceTreeLevels(t *testing.T) {
	const machineType = consts.ResourceTypeMachine
	aliyunCert := Scope{Type: machineType, Ref: "mAliyun", Paths: []string{"default/1|mAliyun/5|root/"}}
	vpnCert := Scope{Type: machineType, Ref: "mVpn", Paths: []string{"default/1|mVpn/5|root/"}}
	siblingCert := Scope{Type: machineType, Ref: "mAliyun", Paths: []string{"default/1|mAliyun/5|deploy/"}}
	machineNode := Scope{Type: machineType, Ref: "mAliyun", Paths: []string{"default/1|mAliyun/"}}

	dir := Policy{Scope: Scope{Type: machineType, Ref: "default/"}}
	require.True(t, dir.scopeCovers(aliyunCert), "勾目录 = 其下所有机器所有账号都适用")
	require.True(t, dir.scopeCovers(vpnCert), "隔了几层也要覆盖到孙节点")
	require.True(t, dir.scopeCovers(machineNode))
	// 目录下的节点是前缀关系，因此将来新加的机器/账号无需重新配置即自动适用
	require.True(t, dir.scopeCovers(Scope{Type: machineType, Ref: "mNew", Paths: []string{"default/1|mNew/5|any/"}}))

	machine := Policy{Scope: Scope{Type: machineType, Ref: "default/1|mAliyun/"}}
	require.True(t, machine.scopeCovers(aliyunCert), "勾机器 = 覆盖其下全部凭证")
	require.True(t, machine.scopeCovers(siblingCert))
	require.False(t, machine.scopeCovers(vpnCert), "不得溢出到兄弟机器")

	cert := Policy{Scope: Scope{Type: machineType, Ref: "default/1|mAliyun/5|root/"}}
	require.True(t, cert.scopeCovers(aliyunCert), "只勾某个凭证 = 只对该账号生效")
	require.False(t, cert.scopeCovers(siblingCert), "同机器其它账号不受影响")
	require.False(t, cert.scopeCovers(machineNode), "凭证级规则不得反向管机器节点自身")
	require.False(t, cert.scopeCovers(vpnCert), "另一台机器上的同名账号也不受影响")

	// 段边界：挂在 5|root 上的规则不能覆盖 5|root2（否则一个账号的规则外溢到同名前缀账号）
	near := Policy{Scope: Scope{Type: machineType, Ref: "default/1|mAliyun/5|root/"}}
	require.False(t, near.scopeCovers(Scope{Type: machineType, Ref: "mAliyun", Paths: []string{"default/1|mAliyun/5|root2/"}}))
}

// TestPolicyRequiredExtendedSubjects 诊断面按需解析扩展主体的判据与裁决链同源：
// deny 仅模式命中才需要主体，allow 不看模式也要判白名单归属；主体已含全员/本人时不解析。
func TestPolicyRequiredExtendedSubjects(t *testing.T) {
	kind := &ObjectKind{Key: "t.kind", Matcher: MatchGlob}
	obj := Object{Scope: Scope{Type: 22, Ref: "db1"}, Kind: "t.kind", Name: "T_USER", Action: "read"}
	name := kind.NormalizedName(obj.Name)
	teamOnly := []Subject{{Type: SubjectTeam, Id: 9}}

	denyMiss := Policy{Id: 1, Scope: obj.Scope, Kind: obj.Kind, Pattern: "other", Subjects: teamOnly, Effect: EffectDeny}
	teams, roles := denyMiss.RequiredExtendedSubjects(kind, obj, name, 7)
	require.False(t, teams)
	require.False(t, roles)

	allowMiss := denyMiss
	allowMiss.Effect = EffectAllow
	teams, roles = allowMiss.RequiredExtendedSubjects(kind, obj, name, 7)
	require.True(t, teams, "allow 即使模式不命中也要切白名单，必须解析主体")
	require.False(t, roles)

	matchedByAccount := Policy{
		Id: 2, Scope: obj.Scope, Kind: obj.Kind, Pattern: "*", Effect: EffectDeny,
		Subjects: []Subject{{Type: SubjectAccount, Id: 7}, {Type: SubjectTeam, Id: 9}},
	}
	teams, roles = matchedByAccount.RequiredExtendedSubjects(kind, obj, name, 7)
	require.False(t, teams, "主体已含当前账号时无需解析团队")
	require.False(t, roles)

	roleOnly := Policy{
		Id: 3, Scope: obj.Scope, Kind: obj.Kind, Pattern: "*", Effect: EffectDeny,
		Subjects: []Subject{{Type: SubjectRole, Id: 3}},
	}
	teams, roles = roleOnly.RequiredExtendedSubjects(kind, obj, name, 7)
	require.False(t, teams)
	require.True(t, roles)
}
