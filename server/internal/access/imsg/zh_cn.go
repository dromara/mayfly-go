package imsg

import "mayfly-go/pkg/i18n"

var Zh_CN = map[i18n.MsgId]string{
	// access
	ErrAccessDenied:               "操作被访问策略拒绝",
	ErrAuthorizationIndeterminate: "无法确定授权上下文，已拒绝该操作",

	LogPolicySave:         "访问策略-保存信息",
	LogPolicyDelete:       "访问策略-删除信息",
	LogPolicyChangeStatus: "访问策略-调整状态",

	ErrPolicyScopeTypeInvalid:       "作用域资源类型 {{.scopeType}} 未声明",
	ErrPolicyScopeRequired:          "作用域不能为空",
	ErrPolicyKindNotRegistered:      "对象种类 {{.kind}} 未注册",
	ErrPolicyKindParentMismatch:     "对象种类 {{.kind}} 不支持挂在资源类型 {{.scopeType}} 下",
	ErrPolicyPatternRequired:        "对象名模式不能为空",
	ErrPolicyMatcherNotRegistered:   "匹配器 {{.matcher}} 未注册",
	ErrPolicySubjectTypeRequired:    "主体类型不能为空",
	ErrPolicySubjectTypeUnsupported: "主体类型 {{.subjectType}} 不受支持：当前接受 account/team/role/all",
	ErrPolicySubjectAllWithIds:      "全员主体不接受 id 列表",
	ErrPolicySubjectEmpty:           "主体不能为空：需要「所有人」时请用 all 主体，不允许用空集表达",
	ErrPolicySubjectIdZero:          "主体 id 不能为 0",
	ErrPolicyActionNotAccepted:      "对象种类 {{.kind}} 不接受动作 {{.action}}",
	ErrPolicyEffectInvalid:          "效果 {{.effect}} 必须是 allow 或 deny",
	ErrPolicyVolatileAllow:          "对象种类 {{.kind}} 的对象名高频变化，不允许配置 allow 策略",
	ErrPolicyFilterUnsupported:      "对象种类 {{.kind}} 不支持行级谓词",
	ErrPolicyFilterRequired:         "对象种类 {{.kind}} 的行级谓词不能为空",
	ErrPolicyFilterDeny:             "行级谓词只允许配置在 allow 策略上：deny 与谓词组合的语义不确定",
	ErrPolicyQueryRequired:          "查询条件不能为空",
	ErrPolicyEmpty:                  "策略不能为空",
	ErrPolicyNotFound:               "策略不存在",
	ErrPolicyIdRequired:             "策略 id 不能为空",
	ErrExplainScopeRequired:         "必须提供作用域引用（scopeRef）或标签路径（scopePaths）",
	ErrPolicyAdminOnly:              "仅超级管理员可配置访问策略",
	ErrPolicyPatternInvalidRegex:    "对象名模式不是合法正则表达式：{{.error}}",
	ErrPolicyGroupHeadLost:          "保存期间该规则的作用域集合已变化（并发修改或已被删除），请刷新列表后重试",
	ErrPolicyPatternWildcard:        "对象名模式 {{.pattern}} 含 * 或 ?，而 {{.matcher}} 匹配器把它们当普通字符，这条规则永远不会命中任何对象：改用通配符或正则匹配器，或去掉通配符",
	ErrPolicyProbeListTooLarge:      "模式试算最多 {{.maxPatterns}} 条模式与 {{.maxNames}} 个对象名（当前 {{.patterns}} 条 / {{.names}} 个）",
	ErrPolicyStatusInvalid:          "状态 {{.status}} 不是已知取值，只能是启用（1）或禁用（-1）",
	ErrPolicyPatternUnknownField:    "对象名模式包含对象种类不支持的字段 {{.field}}",
	ErrPolicyPatternFieldRequired:   "对象名模式缺少必填字段 {{.field}}",
	ErrPolicyGroupSharedRecord:      "该策略属于挂载多个作用域的规则，请到访问策略页整体编辑",
	ErrPolicyRuleTooLarge:           "规则的作用域与模式展开后最多 {{.max}} 条记录（当前 {{.actual}} 条），请减少勾选的作用域或模式数量",
}
