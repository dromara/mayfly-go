// Package formschema 提供 AutoForm v1 的可序列化表单描述（通用核心字段）。
//
// 该结构被 Redis 键视图与运维资源模型共同使用：前者描述「某类命令/视角需要哪些入参」，
// 后者描述「某类资源有哪些内置属性与自定义属性」。资源模型特有的 rawLabel/control/when 等
// 扩展字段由 resource 模块组合扩展，不放进本包，避免公共包反向依赖资源模型。
package formschema

// FormSchema AutoForm v1 表单结构（可序列端子集），由前端编译层渲染。
type FormSchema struct {
	Version int         `json:"version"`
	Cols    int         `json:"cols,omitempty"`
	Fields  []FormField `json:"fields"`
}

// FormField 表单字段，Type 取值需在前端 CONTROL_REGISTRY 白名单内。
//
// 嵌套与列表结构（AutoForm v1 扩展）：
//   - Type="object"：值为对象，子字段由 Children 声明；
//   - Type="array"：值为数组，元素为标量时由 ItemType 指定控件（缺省 input），
//     元素为对象时由 Children 声明元素字段（每项渲染为一组子表单），
//     元素为数组等复合类型时由 Item 递归声明元素字段定义；
//   - MinItems/MaxItems/AddLabel 为列表长度约束与新增按钮文案。
//
// 子字段同样支持本结构，因此可递归表达多层嵌套（对象套对象/数组套对象）。
type FormField struct {
	Prop         string       `json:"prop"`
	Label        string       `json:"label"`
	Type         string       `json:"type,omitempty"`
	Placeholder  string       `json:"placeholder,omitempty"`
	Description  string       `json:"description,omitempty"`
	DefaultValue any          `json:"defaultValue,omitempty"`
	Rows         int          `json:"rows,omitempty"`
	Span         int          `json:"span,omitempty"`
	Min          *float64     `json:"min,omitempty"`
	Max          *float64     `json:"max,omitempty"`
	Options      []FormOption `json:"options,omitempty"`
	Rules        *FormRules   `json:"rules,omitempty"`
	// Children 嵌套字段：object 的子属性 / array 元素为对象时的元素字段
	Children []FormField `json:"children,omitempty"`
	// Item array 元素为复合类型（如数组套数组）时的元素字段定义
	Item *FormField `json:"item,omitempty"`
	// ItemType array 元素为标量时的元素控件类型（缺省 input）
	ItemType string `json:"itemType,omitempty"`
	// MinItems 数组最少元素数
	MinItems int `json:"minItems,omitempty"`
	// MaxItems 数组最多元素数（0 表示不限）
	MaxItems int `json:"maxItems,omitempty"`
	// AddLabel 数组新增按钮文案（i18n key）
	AddLabel string `json:"addLabel,omitempty"`
}

// FormOption 选项类控件的选项。
type FormOption struct {
	Value any    `json:"value"`
	Label string `json:"label"`
	// Raw 标签为原文（技术标识/用户数据），前端不按 i18n key 翻译
	Raw bool `json:"raw,omitempty"`
}

// FormRules 字段校验规则（结构化子集）。
type FormRules struct {
	Required  bool   `json:"required,omitempty"`
	MinLength int    `json:"minLength,omitempty"`
	MaxLength int    `json:"maxLength,omitempty"`
	Pattern   string `json:"pattern,omitempty"`
	Message   string `json:"message,omitempty"`
}
