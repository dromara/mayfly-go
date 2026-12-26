package entity

import "strings"

// 授权判定的对象模型（PEP 的唯一输入）。
//
// 这里刻意不用封闭枚举表达「动作」与「主体类型」：k8s 的 exec/port-forward、部署编排的
// execute 等新动作由使用方自行声明，引擎不因新增动作而改动。

// Action 动作标识，开放集合。
type Action string

const (
	// ActionAccess 访问资源本体：账号的授权路径必须是资源路径的祖先
	ActionAccess Action = "access"
	// ActionBrowse 浏览型访问：授权路径与资源路径互为前缀即放行
	// （只被授权到库记录叶子、未覆盖实例节点的账号，也要能展开实例的库列表）
	ActionBrowse Action = "browse"
	// ActionExec 执行型动作：对象是「将被实际执行的内容」（如机器命令原文），
	// 而非可浏览的资源名；未命中策略时回落到资源可达性，与终端入口的既有鉴权一致
	ActionExec Action = "exec"
)

// SubjectType 授权主体类型，开放集合。
//
// 「开放」不等于「任意字符串都能存」：主体类型必须对应一个真实的主体解析实现，
// 否则策略会存得进去、永远不命中（白名单见 PolicyRecord.Validate）。
// 无人值守身份（定时任务 / 机器执行任务）没有账号、团队与角色身份，判定时以全员主体
// （SubjectAll）参与策略裁决：全员规则同样生效，账号/团队/角色规则不命中；
// 未命中策略时仍回落资源树可达性。
type SubjectType string

const (
	SubjectAccount SubjectType = "account"
	SubjectTeam    SubjectType = "team"
	// SubjectRole 角色主体：既有 db 表/列 ACL 的主体维度，统一后由角色解析器提供。
	SubjectRole SubjectType = "role"
	// SubjectAll 全员主体：对应 ACL 「RoleIds 为空 = 对所有账号生效」。
	// 不用空集表达全员：空主体在策略模型里的语义是「不命中任何人」，两者必须分开。
	SubjectAll SubjectType = "all"
)

// Subject 授权主体。
type Subject struct {
	Type SubjectType
	Id   uint64
}

// Scope 判定作用域。
//
// Ref 复用标签树的 codePath 协议（如 "2|instCode/22|dbCode/"），使「实例 → 库 → 子对象」
// 的多层结构与资源树共用同一套表达，不再引入第二套路径概念；Paths 供按资源标签路径判定
// 的既有入口使用（资源可能有多个挂载路径，任一路径命中即可）。
type Scope struct {
	// Type 资源类型，取值 consts.ResourceType*
	Type int8
	// Ref 资源编码或标签路径
	Ref string
	// Paths 资源标签路径（与 Type+Ref 二选一；非空时按路径判定）
	Paths []string
}

// NormalizeScopeRef 归一作用域编码：去首尾空白并转小写，与统一小写存储协议一致
func NormalizeScopeRef(ref string) string {
	return strings.ToLower(strings.TrimSpace(ref))
}

// Normalized 返回身份引用已归一为小写的副本：作用域编码与标签路径均以规范小写存储与匹配，
// 避免大小写差异造成候选预筛命中而覆盖复核失配（deny 规则漏判）。
func (s Scope) Normalized() Scope {
	out := s
	out.Ref = NormalizeScopeRef(s.Ref)
	if s.Paths != nil {
		out.Paths = make([]string, len(s.Paths))
		for i, p := range s.Paths {
			out.Paths[i] = strings.ToLower(p)
		}
	}
	return out
}

// exactRefSpecificity 编码型作用域的具体度。
//
// 必须高于任何现实路径的段数：编码指向唯一资源，路径指向子树，
// 覆盖范围越小越具体。取一个远大于段数的常量而不是「段数+1」，
// 避免将来路径层级变深时又出现反向排序。
const exactRefSpecificity = 1 << 10

// Specificity 作用域的具体程度：覆盖范围越小越具体。
//
// 两种形态的判别与 scopeCovers 完全同源（同一个判别式：Ref 原值里有没有 CodePathSeparator），
// 不能各自定义「什么算编码」——否则排序会与覆盖语义分叉：
//   - 路径型（含 "/"）：按 codePath 段数，段数越多越具体（实例 < 实例下的库）；
//   - 编码型（不含 "/"）：精确指向唯一资源，比任何路径子树都具体。
//
// 编码型不能按段数算：它只有一段，会被「实例级路径」压过去，
// 结果是「给某个库单独配的规则」输给「给它所在实例配的规则」，
// 与 scopeCovers 的精确相等语义正好矛盾。
//
// 空引用取 0：它不覆盖任何对象（见 Policy.scopeCovers），不会进入具体度比较。
func (s Scope) Specificity() int {
	if s.Ref == "" {
		return 0
	}
	if !strings.Contains(s.Ref, CodePathSeparator) {
		return exactRefSpecificity
	}
	trimmed := strings.Trim(s.Ref, CodePathSeparator)
	if trimmed == "" {
		// 只有分隔符的退化路径：指向不存在的具体资源，按最不具体处理
		return 0
	}
	return strings.Count(trimmed, CodePathSeparator) + 1
}

const CodePathSeparator = "/"

// Object 待判定的对象。
type Object struct {
	Scope Scope
	// Kind 对象种类注册键（"table" / "namespace"…）；空表示「资源本体」，直接由 scope 判定
	Kind string
	// Name 对象名。是否分层、由什么字符分层由种类的 QualifierSep 声明：
	// db.column 是「表名.列名」，未声明分隔符的种类整体就是一个对象名。
	Name   string
	Action Action
}

// Valid 判定输入是否完整。不完整一律按不可判定处理（fail-closed）：
// 证明不了有权，就不能放行。
//
// 只校验动作：作用域是否为空由资源树侧解释（无标签路径、无登录账号各有既有语义），
// 引擎不得在此提前改写结论，否则会把系统内部任务的放行误判成拒绝。
func (o Object) Valid() bool {
	return o.Action != ""
}

// DefaultEffect 无策略命中时的默认效果。
//
// 这是「对象种类」自带的语义，不是引擎硬编码：库表级沿用「没配规则就放行」（否则升级即
// 断供），而 secret 这类必须「没配就拒绝」。谁声明种类，谁负责声明默认效果。
type DefaultEffect string

const (
	// DefaultDefer 交回 scope（资源树）判定 —— 既有资源可达性语义。
	// 现有两种库子资源（db.table / db.column）都用它：没配策略时不能断供。
	DefaultDefer DefaultEffect = "defer"
	DefaultAllow DefaultEffect = "allow"
	DefaultDeny  DefaultEffect = "deny"
)

// Reason 判定结论的来源，供 Explain 与审计使用
type Reason string

const (
	ReasonPolicyAllow   Reason = "policy-allow"
	ReasonPolicyDeny    Reason = "policy-deny"
	ReasonScopeAllow    Reason = "scope-allow"
	ReasonScopeDeny     Reason = "scope-deny"
	ReasonDefaultAllow  Reason = "default-allow"
	ReasonDefaultDeny   Reason = "default-deny"
	ReasonDefer         Reason = "defer"
	ReasonIndeterminate Reason = "indeterminate"
)

// Verdict 结构化的判定结论。
//
// Detail 只描述判定依据（策略 id、作用域深度、失败原因），不得包含无权对象的内容——
// 否则「拒绝」会变成信息泄露通道。
type Verdict struct {
	Allowed     bool
	Reason      Reason
	PolicyId    uint64
	Specificity int
	Detail      string
	// Cause 资源树侧给出的原始错误。判定拒绝时原样透传，保证既有调用点的错误文案与
	// 错误码零变化（前端 toast 文案、业务码都依赖它）。
	Cause error
}

// Allow 构造放行结论
func Allow(reason Reason) Verdict {
	return Verdict{Allowed: true, Reason: reason}
}

// Deny 构造拒绝结论
func Deny(reason Reason, detail string) Verdict {
	return Verdict{Reason: reason, Detail: detail}
}

// Indeterminate 不可判定：一律拒绝
func Indeterminate(detail string) Verdict {
	return Verdict{Reason: ReasonIndeterminate, Detail: detail}
}
