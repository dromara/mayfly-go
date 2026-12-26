package form

import "mayfly-go/pkg/utils/jsonx"

// PolicyExplain 判定解释表单。
//
// AccountId 不带 required：0 是合法取值，表示「无登录账号」（系统任务）——
// 以全员主体（SubjectAll）参与策略裁决，未命中策略时回落资源树判定，与真实判定同一语义。
// 给它加 required 会让「定时任务为什么被拒」这类最常见的排查场景在表单层就解释不了。
// 漏传与显式传 0 都是系统任务，不会退化成「按调用者自己判」——那是另一个账号的结论。
//
// objectKind / name 可空：留空表示解释「资源本体」（作用域可达性），
// 与真实判定里 Kind 为空的语义一致。
//
// AccountId 用 jsonx 宽容类型：账号 id 超过 2^53 时前端以字符串回传。
type PolicyExplain struct {
	AccountId jsonx.Uint64 `json:"accountId"`

	ScopeType  int8     `json:"scopeType" binding:"required" msg:"required=作用域资源类型不能为空"`
	ScopeRef   string   `json:"scopeRef"`
	ScopePaths []string `json:"scopePaths"`

	ObjectKind string `json:"objectKind"`
	Name       string `json:"name"`
	Action     string `json:"action" binding:"required" msg:"required=动作不能为空"`
}
