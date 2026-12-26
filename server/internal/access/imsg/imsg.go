package imsg

import (
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"
)

func init() {
	i18n.AppendLangMsg(i18n.Zh_CN, Zh_CN)
	i18n.AppendLangMsg(i18n.En, En)
}

const (
	// access
	ErrAccessDenied = iota + consts.ImsgNumAccess
	// ErrAuthorizationIndeterminate 不可判定（主体/作用域/种类缺失）：按拒绝处理
	ErrAuthorizationIndeterminate
	LogPolicySave
	LogPolicyDelete

	// —— 策略配置面的校验与入口错误 ——
	// 一律追加在块尾：id 由 iota 连续生成且会随操作日志落库，插在中间会让既有 id 整体重编号，
	// 历史日志的 id→文案映射随之错位，而编译与单测都不会报错。
	ErrPolicyScopeTypeInvalid
	ErrPolicyScopeRequired
	ErrPolicyKindNotRegistered
	ErrPolicyKindParentMismatch
	ErrPolicyPatternRequired
	ErrPolicyMatcherNotRegistered
	ErrPolicySubjectTypeRequired
	ErrPolicySubjectTypeUnsupported
	ErrPolicySubjectAllWithIds
	ErrPolicySubjectEmpty
	ErrPolicySubjectIdZero
	ErrPolicyActionNotAccepted
	ErrPolicyEffectInvalid
	ErrPolicyVolatileAllow
	ErrPolicyFilterUnsupported
	ErrPolicyFilterRequired
	ErrPolicyFilterDeny
	ErrPolicyQueryRequired
	ErrPolicyEmpty
	ErrPolicyNotFound
	ErrPolicyIdRequired
	ErrExplainScopeRequired
	// ErrPolicyAdminOnly 保留编号占位：访问策略已改为专用权限码控制（access:policy / :save / :del），
	// 不再有超管专属错误；常量处于 iota 序列中段，删除会让其后所有消息 id 重编号并错位历史日志
	ErrPolicyAdminOnly
	ErrPolicyPatternInvalidRegex
	ErrPolicyGroupHeadLost
	ErrPolicyPatternWildcard
	// ErrPolicyProbeListTooLarge 模式试算入参超限（试算是同步匹配，成本 = 模式数 × 对象名数）
	ErrPolicyProbeListTooLarge
	// ErrPolicyStatusInvalid 启用/禁用状态取值不在已知集内：认不出的值会让配置页与判定链读出不一样
	ErrPolicyStatusInvalid
	// LogPolicyChangeStatus 追加在块尾（id 会随操作日志落库，插中间会让历史日志的 id→文案错位）
	LogPolicyChangeStatus
	// ErrPolicyPatternUnknownField 结构化对象名模式包含种类未声明的字段键
	ErrPolicyPatternUnknownField
	// ErrPolicyPatternFieldRequired 结构化对象名模式缺少必填字段
	ErrPolicyPatternFieldRequired
	// ErrPolicyGroupSharedRecord 记录粒度入口试图改写挂多个作用域的同组规则：
	// 组内字段必须整组一致，只能走规则粒度入口整体编辑
	ErrPolicyGroupSharedRecord
	// ErrPolicyRuleTooLarge 规则按「作用域 × 模式」展开后的记录数超过上限：
	// 判定路径逐行匹配、保存路径逐行落库，超限规则会放大授权面与写入成本
	ErrPolicyRuleTooLarge
)
