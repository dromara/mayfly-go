package form

import (
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/pkg/utils/jsonx"
)

// PolicySave 规则保存表单。
//
// 校验分两处且职责不同：这里只拦「字段没填」这类表单级缺失（漏填主体会被误读成
// 不命中任何人），语义级校验（种类是否注册、父类型是否匹配、动作是否被种类受理）
// 在实体 Validate 里做——那里能读注册表，且对所有写入路径生效。
type PolicySave struct {
	// Id / SubjectIds 用 jsonx 宽容类型：前端 json-bigint 会把超 2^53 的角色/账号 id
	// 回传成字符串，只收 uint64 会让「保存带大 id 主体的策略」直接 500。
	// Id 是组代表行 id：传了就是改整条规则（含重新勾选的作用域集合）。
	Id jsonx.Uint64 `json:"id"`

	ScopeType int8 `json:"scopeType" validate:"required"`
	// ScopeRefs 规则挂载的资源节点集合，可跨层级勾选（目录 / 具体资源 / 子资源）；
	// 至少一个，保存时按节点展开成同组的多行记录。
	ScopeRefs []string `json:"scopeRefs" validate:"required"`

	ObjectKind string `json:"objectKind" validate:"required"`
	// Patterns 结构化对象名模式列表（每条规则可配置多个模式，任一模式命中即生效）：
	// 每项字段键由种类声明（table/column/database/collection/regex …），语义级校验在实体 Validate 的 codec 内完成。
	Patterns []entity.PatternFields `json:"patterns" validate:"required"`
	Matcher  string                 `json:"matcher"`

	SubjectType string `json:"subjectType" validate:"required"`
	// SubjectIds 全员主体（all）必须为空，其余主体必须非空：
	// 这条语义在 PolicyRecord.Validate 里统一判，表单层不能要求必填（否则 all 永远存不进来）
	SubjectIds jsonx.Uint64List `json:"subjectIds"`

	Actions []entity.Action `json:"actions"`
	Effect  entity.Effect   `json:"effect" validate:"required"`
	Remark  string          `json:"remark"`
	// Filter 行级谓词（db.row 专用）：非空要求 effect=allow
	Filter string `json:"filter"`
}

// PolicyProbe 对象名模式试算表单（配置页预览专用）。
//
// 不落库、不参与判定：它只回答「这条模式会不会命中这些对象名」。
type PolicyProbe struct {
	ObjectKind string `json:"objectKind" validate:"required"`
	// Matcher 留空沿用种类默认（与保存体同一口径：EffectiveMatcher）
	Matcher string `json:"matcher"`
	// Patterns 结构化对象名模式列表（每项一份 JSON 字段表）
	Patterns []entity.PatternFields `json:"patterns" validate:"required"`
	// Names 待试算的对象名：来自已加载的真实元数据清单，或用户自己填的样例命令
	Names []string `json:"names"`
}
