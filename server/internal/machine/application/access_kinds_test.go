package application

import (
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

// 机器命令种类是命令管控链路与授权策略页之间的契约：
// 父资源类型、动作、默认效果、匹配器任何一个成员漂移，都会让已保存的策略静默失效。
func TestMachineCmdKindDeclared(t *testing.T) {
	RegisterAccessKinds()
	// 幂等：装配期与测试可能重复调用，声明不一致会 panic
	RegisterAccessKinds()

	kind, ok := accessentity.GetKind(AccessKindMachineCmd)
	require.True(t, ok)
	require.Equal(t, []int8{consts.ResourceTypeMachine}, kind.Parent)
	require.Equal(t, []accessentity.Action{accessentity.ActionExec}, kind.Actions)
	require.Equal(t, accessentity.DefaultDefer, kind.DefaultEffect, "没配策略时必须回落到资源树可达性")
	require.Equal(t, accessentity.MatchRegex, kind.Matcher, "命令规则以正则表达")
	require.Nil(t, kind.Normalize, "命令原文已在判定前归一，模式侧不得再归一（会改变正则语义）")

	// 授权页的命令模式必须是「标签式录入 + 危险命令快捷项 + 真实命令试算」，而不是一个裸输入框：
	// 这是用户直接点名的形态（旧命令配置就是 chips）。命令名无可枚举清单，所以不声明候选链；
	// 匹配方式必须锁住（只有正则一种语义），否则用户把 `^rm$` 当 glob 存进去就静默不拦。
	require.Equal(t, []accessentity.PatternField{{Key: "regex"}}, kind.Pattern.Fields)
	require.False(t, kind.Pattern.HasCandidates(), "命令名是开放集合，不得声称能从资源勾选")
	require.Equal(t, AccessKindMachineCmd, kind.Pattern.CodecKey, "命令模式按正则字段结构体编解码")
	require.True(t, kind.Pattern.MatcherLocked)
	require.Contains(t, kind.Pattern.QuickAdd, "rm", "快捷项里必须带最典型的 rm")
	require.NotEmpty(t, kind.Pattern.Samples, "无候选源就得提供试算样例，否则部分匹配/完全匹配无法当场看出")
}

// 机器命令的作用域必须同时带上机器编码与资源标签路径：
// 编码型策略精确命中单台机器，路径型策略按子树覆盖（机器节点 → 其下全部凭证）。
func TestMachineCmdScopeExtractsMachineCode(t *testing.T) {
	scope := machineCmdScope([]string{"default/1|hostCode/5|certCode/"})
	require.Equal(t, consts.ResourceTypeMachine, scope.Type)
	require.Equal(t, "hostCode", scope.Ref)
	require.Equal(t, []string{"default/1|hostCode/5|certCode/"}, scope.Paths)

	// 试算入口传入的就是机器节点路径，同样要能取到编码
	scope = machineCmdScope([]string{"default/1|hostCode/"})
	require.Equal(t, "hostCode", scope.Ref)

	// 未挂任何标签的机器只剩空作用域：编码型策略仍可精确命中它
	scope = machineCmdScope(nil)
	require.Empty(t, scope.Ref)
	require.Empty(t, scope.Paths)
}
