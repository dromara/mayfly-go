package application

import "mayfly-go/internal/pkg/formschema"

// ---------- 表单 Schema（资源扩展） ----------

// WhenCond 条件显隐：字段名 + 取值集合（不引入通用表达式引擎）
type WhenCond struct {
	Field string   `json:"field"`
	In    []string `json:"in"`
}

// SchemaField 资源表单字段：通用核心字段 + 资源扩展字段（rawLabel/control/when/group/listVisible/searchable）
//
// Children/Item 覆盖嵌入的 formschema.FormField 同名字段：嵌套子字段同样需要携带
// rawLabel/control/when 等资源扩展（通用 formschema 不感知资源模型概念）。
type SchemaField struct {
	formschema.FormField
	RawLabel    bool      `json:"rawLabel,omitempty"`
	Control     string    `json:"control,omitempty"`
	When        *WhenCond `json:"when,omitempty"`
	Group       string    `json:"group,omitempty"`
	ListVisible bool      `json:"listVisible,omitempty"`
	Searchable  bool      `json:"searchable,omitempty"`
	// Secret 该字段是否为敏感值（值存 secret_attrs，不回显、不进 extra）。
	// 显式下发而不是让前端按 type/control 猜：敏感属性可以配模块级控件，
	// 此时 type/control 都不是 password，启发式判定会把密文当成普通字段写进 extra。
	Secret bool `json:"secret"`
	// Children 嵌套字段（object 子属性 / array 元素对象字段），递归携带资源扩展
	Children []SchemaField `json:"children,omitempty"`
	// Item array 复合元素（如数组套数组）的字段定义
	Item *SchemaField `json:"item,omitempty"`
}

// ResourceFormSchema 资源表单结构
type ResourceFormSchema struct {
	Version int           `json:"version"`
	Cols    int           `json:"cols,omitempty"`
	Fields  []SchemaField `json:"fields"`
}
