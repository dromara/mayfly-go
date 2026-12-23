package application

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"mayfly-go/internal/pkg/formschema"
	"mayfly-go/internal/resource/domain/entity"
)

// BuildFormSchema 合并内置属性与自定义属性生成资源表单 schema。
// 自定义属性 label 为用户原文，标记 RawLabel=true（前端不按 i18n key 翻译）。
func BuildFormSchema(rt *typeRuntime, customDefs []*entity.ResourceAttrDef) *ResourceFormSchema {
	def := &rt.def
	schema := &ResourceFormSchema{Version: 1, Cols: 2, Fields: make([]SchemaField, 0)}
	// 列属性（由属性集组合；可按 variant 条件显隐）——顺序即表单/列序，见 columnFieldSpecs
	for _, spec := range columnFieldSpecs {
		if !spec.enabled(rt, def) {
			continue
		}
		f := spec.build(def)
		applyColumnWhen(def, spec.key, &f)
		schema.Fields = append(schema.Fields, f)
	}
	// 内置属性
	for _, a := range def.Attrs {
		schema.Fields = append(schema.Fields, attrToSchemaField(a, false))
	}
	// 自定义属性
	for _, d := range customDefs {
		a := customAttrDef(d)
		field := attrToSchemaField(a, true)
		field.Description = d.Description
		schema.Fields = append(schema.Fields, field)
	}
	return schema
}

// ---------- 列属性字段声明表 ----------

// columnFieldSpec 列属性的表单字段构造声明（顺序即表单/列序）。
//
// 列属性是闭合集合（host / port / variant / 隧道，属性集 AttrSets 只能引用这四个）。
// 声明成表而不是写成主流程里的并列分支：新增列属性 = 加一行表项（字段定义 + 启用条件
// + 值域来源），不需要改 BuildFormSchema。
type columnFieldSpec struct {
	key     string
	enabled func(rt *typeRuntime, def *TypeDef) bool
	build   func(def *TypeDef) SchemaField
}

var columnFieldSpecs = []columnFieldSpec{
	{
		key:     AttrHost,
		enabled: func(rt *typeRuntime, _ *TypeDef) bool { return rt.hasHost },
		build: func(*TypeDef) SchemaField {
			return SchemaField{
				FormField:   formschema.FormField{Prop: AttrHost, Label: "resource.host", Type: "input"},
				Group:       "endpoint",
				ListVisible: true,
				Searchable:  true,
			}
		},
	},
	{
		key:     AttrPort,
		enabled: func(rt *typeRuntime, _ *TypeDef) bool { return rt.hasPort },
		build: func(*TypeDef) SchemaField {
			return SchemaField{
				FormField:   formschema.FormField{Prop: AttrPort, Label: "resource.port", Type: "number"},
				Group:       "endpoint",
				ListVisible: true,
			}
		},
	},
	{
		key:     AttrVariant,
		enabled: func(rt *typeRuntime, def *TypeDef) bool { return rt.hasVariant && len(def.Variants) > 0 },
		build:   variantSchemaField,
	},
	{
		key:     AttrSshTunnelMachineCode,
		enabled: func(rt *typeRuntime, _ *TypeDef) bool { return rt.hasTunnel },
		build: func(*TypeDef) SchemaField {
			return SchemaField{
				FormField: formschema.FormField{Prop: AttrSshTunnelMachineCode, Label: "resource.sshTunnel", Type: "select"},
				Control:   "machineSelector",
				Group:     "endpoint",
			}
		},
	},
}

// variantSchemaField 子类型字段：选项与默认值吃 TypeDef.Variants
func variantSchemaField(def *TypeDef) SchemaField {
	opts := make([]formschema.FormOption, 0, len(def.Variants))
	var defaultValue any
	for _, v := range def.Variants {
		opts = append(opts, formschema.FormOption{Value: v.Value, Label: v.Label})
		if v.Default {
			defaultValue = v.Value
		}
	}
	return SchemaField{
		FormField:   formschema.FormField{Prop: AttrVariant, Label: "resource.variant", Type: "select", Options: opts, DefaultValue: defaultValue},
		Group:       "endpoint",
		ListVisible: true,
	}
}

// applyColumnWhen 给列属性字段挂上 variant 条件显隐（TypeDef.ColumnFieldWhen），
// 并应用模块声明的占位文案（TypeDef.ColumnFields）
func applyColumnWhen(def *TypeDef, key string, field *SchemaField) {
	if vs := def.ColumnFieldWhen[key]; len(vs) > 0 {
		field.When = &WhenCond{Field: AttrVariant, In: vs}
	}
	if meta := def.ColumnFields[key]; meta.Placeholder != "" {
		field.Placeholder = meta.Placeholder
	}
}

func attrToSchemaField(a AttrDef, rawLabel bool) SchemaField {
	field := SchemaField{
		FormField: formschema.FormField{
			Prop:        a.Key,
			Label:       a.Label,
			Placeholder: a.Placeholder,
			Type:        attrControlType(a),
		},
		RawLabel:    rawLabel,
		Control:     a.Control,
		Group:       a.Group,
		ListVisible: a.ListVisible,
		Searchable:  a.Searchable,
		Secret:      a.IsSecret(),
	}
	if a.Required {
		field.Rules = &formschema.FormRules{Required: true}
	}
	if len(a.Options) > 0 {
		for _, o := range a.Options {
			field.Options = append(field.Options, formschema.FormOption{Value: o.Value, Label: o.Label, Raw: o.Raw})
		}
	}
	field.Span = a.Span
	if a.Default != nil {
		field.DefaultValue = a.Default
	}
	if len(a.Variants) > 0 {
		field.When = &WhenCond{Field: AttrVariant, In: a.Variants}
	}
	// 声明式校验规则随 schema 下发，前端即时提示（后端 validateValue 仍为权威校验）：
	//   - 字符串规则：pattern / minLength / maxLength（仅标量字符串类；数组/多选的 maxLength
	//     语义为逐元素长度，由嵌套校验与后端处理，避免整值长度误判）；
	//   - 数值规则：min / max（映射到 FormField.Min/Max，前端 number 控件直接使用）。
	if a.Rules != nil {
		if isScalarStringType(a.DataType) && (a.Rules.MinLength > 0 || a.Rules.MaxLength > 0 || a.Rules.Pattern != "") {
			if field.Rules == nil {
				field.Rules = &formschema.FormRules{}
			}
			field.Rules.MinLength = a.Rules.MinLength
			field.Rules.MaxLength = a.Rules.MaxLength
			field.Rules.Pattern = a.Rules.Pattern
		}
		field.Min = a.Rules.Min
		field.Max = a.Rules.Max
	}
	// 内置属性的 MaxLen（字符串长度上限）同样下发；可检索属性上限 255，与 validateValue 同口径
	if a.MaxLen > 0 && (a.DataType == entity.AttrTypeString || a.DataType == entity.AttrTypeText) {
		maxLen := effectiveMaxLen(a)
		if field.Rules == nil {
			field.Rules = &formschema.FormRules{}
		}
		if field.Rules.MaxLength == 0 || maxLen < field.Rules.MaxLength {
			field.Rules.MaxLength = maxLen
		}
	}
	// 嵌套对象 / 列表：递归展开子字段定义
	switch a.DataType {
	case entity.AttrTypeObject:
		for _, child := range a.Fields {
			field.Children = append(field.Children, attrToSchemaField(child, rawLabel))
		}
	case entity.AttrTypeArray:
		field.MinItems = a.MinItems
		field.MaxItems = a.MaxItems
		item := AttrDef{Key: a.Key, DataType: entity.AttrTypeString}
		if a.Item != nil {
			item = *a.Item
			item.Key = a.Key
		}
		switch item.DataType {
		case entity.AttrTypeObject:
			for _, child := range item.Fields {
				field.Children = append(field.Children, attrToSchemaField(child, rawLabel))
			}
		case entity.AttrTypeArray:
			// 数组套数组等复合元素：递归下发元素字段定义（前端按 Item 递归渲染）
			nested := attrToSchemaField(item, rawLabel)
			field.Item = &nested
		default:
			field.ItemType = attrControlType(item)
			// 标量元素为枚举等带选项类型时，选项随字段下发供元素控件使用
			if len(item.Options) > 0 {
				for _, o := range item.Options {
					field.Options = append(field.Options, formschema.FormOption{Value: o.Value, Label: o.Label, Raw: o.Raw})
				}
			}
		}
	}
	return field
}

// isScalarStringType 是否为标量字符串类数据类型（表单整值长度/正则规则适用）
func isScalarStringType(dt entity.AttrDataType) bool {
	caps, ok := entity.CapsOf(dt)
	return ok && caps.ScalarString
}

// attrControlType 表单控件类型：属性显式声明的 Control 优先，其次数据类型声明的控件类型，缺省 input
func attrControlType(a AttrDef) string {
	if a.Control != "" {
		return a.Control
	}
	if caps, ok := entity.CapsOf(a.DataType); ok && caps.ControlType != "" {
		return caps.ControlType
	}
	return "input"
}

// ComputeSchemaVersion 计算类型 schema 版本：内置 ModelVersion + 自定义属性定义内容哈希。
// 用于前端缓存失效与保存请求的模型版本校验。
// 覆盖所有影响表单/列表/校验的定义字段（含列表展示、分组、排序、描述），
// 每个字段按长度前缀写入，避免相邻字段拼接歧义。
func ComputeSchemaVersion(def *TypeDef, customDefs []*entity.ResourceAttrDef) int64 {
	h := sha256.New()
	mv := uint32(def.ModelVersion)
	writeHashBytes(h, []byte{byte(def.Type), byte(mv >> 24), byte(mv >> 16), byte(mv >> 8), byte(mv)})
	for _, d := range customDefs {
		writeHashBytes(h, []byte{byte(d.ResourceType)})
		writeHashString(h, d.AttrKey)
		writeHashString(h, string(d.DataType))
		writeHashString(h, d.Label)
		writeHashString(h, d.GroupKey)
		writeHashString(h, d.Options)
		writeHashString(h, d.Rules)
		writeHashString(h, d.DefaultValue)
		writeHashString(h, d.Description)
		flags := byte(0)
		if d.Required {
			flags |= 1 << 0
		}
		if d.UniqueAttr {
			flags |= 1 << 1
		}
		if d.Searchable {
			flags |= 1 << 2
		}
		if d.ListVisible {
			flags |= 1 << 3
		}
		writeHashBytes(h, []byte{flags})
		writeHashBytes(h, []byte{byte(d.Sort >> 24), byte(d.Sort >> 16), byte(d.Sort >> 8), byte(d.Sort)})
	}
	sum := h.Sum(nil)
	v := int64(binary.BigEndian.Uint64(sum[:8]))
	if v < 0 {
		v = -v
	}
	return v
}

func writeHashBytes(h hash.Hash, b []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(b)))
	h.Write(size[:])
	h.Write(b)
}

func writeHashString(h hash.Hash, s string) {
	writeHashBytes(h, []byte(s))
}
