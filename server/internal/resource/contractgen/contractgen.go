// Package contractgen 从后端 Go DTO 反射生成「资源 API 契约」：
//   - OpenAPI 3.0.3 文档（docs/api/resource-openapi.json）
//   - 前端 TypeScript 类型（frontend/src/views/ops/resource/generated/api-types.ts）
//
// 单一事实源是 Go 结构体（json tag 即线上字段名）。前端不再手写这些接口，
// 契约变更时由 `go run ./cmd/contractgen` 重新生成，contractgen_test 在 CI 里校验产物与代码一致。
//
// 覆盖范围不止请求/响应 DTO：资源类型元数据（/resources/types 的 TypeDesc 及表单 schema）、
// 属性录入契约（/resource-attrs/datatypes）同样由这里生成：这些结构靠字符串对齐没有编译期约束，
// 手写副本在后端加减字段时不报错，只在运行时悄悄错位。
package contractgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"mayfly-go/internal/pkg/formschema"
	"mayfly-go/internal/resource/application"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/model"
)

// TypeSpec 声明一个要生成的契约类型。
type TypeSpec struct {
	// TSName 前端类型名（与 dto 结构体解耦，便于前端命名习惯）
	TSName string
	// GoType 后端结构体
	GoType reflect.Type
	// Request 请求体类型：字段全部可选（与 OpenAPI 惯例一致——未声明 required 即非必填；
	// 前端在 types.ts 里按需收窄必填字段），响应类型按 Go 的 json 语义保留必填/可选。
	Request bool
}

// Specs 资源 API 契约清单（新增接口类型时在此登记）。
//
// 被其它清单类型嵌套引用的结构体也必须登记：嵌套字段在 OpenAPI 里生成 $ref、
// 在 TS 里生成具名 interface，未登记会被 UnregisteredStructTypes() 报出（见 contractgen_test）。
var Specs = []TypeSpec{
	{"ResourceSaveReq", reflect.TypeOf(dto.SaveReq{}), true},
	{"ResourceTestConnReq", reflect.TypeOf(dto.TestConnReq{}), true},
	{"ResourceQuery", reflect.TypeOf(dto.QueryReq{}), true},
	{"ResourceAttrDefSaveReq", reflect.TypeOf(dto.AttrDefSaveReq{}), true},
	{"ResourceVO", reflect.TypeOf(dto.ResourceVO{}), false},
	{"ResourcePageResult", reflect.TypeOf(dto.PageResult{}), false},
	{"ResourceChangeVO", reflect.TypeOf(dto.ChangeVO{}), false},
	{"ResourceChangePage", reflect.TypeOf(dto.ChangePage{}), false},

	// 资源类型元数据（GET /resources/types）：TypeDesc 及其嵌套的表单 schema / 能力位 / 子类型
	{"ResourceTypeDesc", reflect.TypeOf(application.TypeDesc{}), false},
	{"ResourceFormSchema", reflect.TypeOf(application.ResourceFormSchema{}), false},
	{"ResourceSchemaField", reflect.TypeOf(application.SchemaField{}), false},
	{"ResourceWhenCond", reflect.TypeOf(application.WhenCond{}), false},
	{"ResourceVariantDef", reflect.TypeOf(application.VariantDef{}), false},
	{"ResourceCapabilities", reflect.TypeOf(application.Capabilities{}), false},
	{"ResourcePerm", reflect.TypeOf(application.Perm{}), false},
	// 表单字段嵌入的通用 formschema（SchemaField 通过嵌入展平继承其核心字段）
	{"ResourceFormOption", reflect.TypeOf(formschema.FormOption{}), false},
	{"ResourceFormRules", reflect.TypeOf(formschema.FormRules{}), false},
	// 连接测试结果（POST /resources/test-conn 等）
	{"ResourceConnTestResult", reflect.TypeOf(application.ConnTestResult{}), false},
	{"ResourceDiagnosticItem", reflect.TypeOf(application.DiagnosticItem{}), false},
	// 属性定义与录入契约（/resource-attrs、/resource-attrs/state、/resource-attrs/datatypes）
	{"ResourceAttrDef", reflect.TypeOf(entity.ResourceAttrDef{}), false},
	{"ResourceTypeState", reflect.TypeOf(entity.ResourceTypeState{}), false},
	{"AttrDefSpec", reflect.TypeOf(dto.AttrDefSpec{}), false},
	{"AttrDataTypeCaps", reflect.TypeOf(entity.AttrDataTypeCaps{}), false},
}

// externalTSNames 前端已有同名类型（不在本生成清单内）的跨包结构体：
// 按名字直接引用，不生成 $ref / 不要求登记（目前只有 tag 模块的授权凭证）。
var externalTSNames = map[string]bool{
	"ResourceAuthCert": true,
}

var (
	bigIntTypes = map[reflect.Type]bool{
		reflect.TypeOf(model.Int64(0)):  true,
		reflect.TypeOf(model.Uint64(0)): true,
	}
	timeType = reflect.TypeOf(time.Time{})
)

// structTSNames 清单内 Go 结构体名 → 前端类型名（嵌套引用如 PageResult.List 要指向清单里的 TS 名，
// 不能直接拿 Go 结构体名，否则会出现 ResourceChangePage.list 指向未导出的 ChangeVO）
func structTSNames() map[string]string {
	names := map[string]string{}
	for _, spec := range Specs {
		names[spec.GoType.Name()] = spec.TSName
	}
	return names
}

// Field 一个字段的生成信息。
type Field struct {
	Name     string
	TypeName string
	Optional bool
	Schema   map[string]any
}

// TypeModel 一个结构体的生成模型。
type TypeModel struct {
	TSName string
	Fields []Field
}

// tsType 映射 Go 类型到 TS 类型名。
func tsType(t reflect.Type) (string, bool) {
	if t.Kind() == reflect.Ptr {
		name, _ := tsType(t.Elem())
		return name, true
	}
	if t == timeType {
		return "string", false
	}
	if bigIntTypes[t] {
		return "BigIntLike", false
	}
	// 64 位无符号整数（如模型主键 uint64）：JS 侧由 json-bigint 按字符串承载，统一 BigIntLike
	if t.Kind() == reflect.Uint64 {
		return "BigIntLike", false
	}
	switch t.Kind() {
	case reflect.String:
		return "string", false
	case reflect.Bool:
		return "boolean", false
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Float32, reflect.Float64:
		return "number", false
	case reflect.Slice, reflect.Array:
		elem, _ := tsType(t.Elem())
		return elem + "[]", false
	case reflect.Map:
		if t.Elem().Kind() == reflect.Interface {
			return "Record<string, any>", false
		}
		if t.Elem().Kind() == reflect.String {
			return "Record<string, string>", false
		}
		elem, _ := tsType(t.Elem())
		return "Record<string, " + elem + ">", false
	case reflect.Interface:
		return "any", false
	case reflect.Struct:
		if t.Name() == "" {
			return "Record<string, any>", false
		}
		// 清单内的类型用其前端类型名；跨包结构体（如 tagentity.ResourceAuthCert）前端已有同名类型
		if ts, ok := structTSNames()[t.Name()]; ok {
			return ts, false
		}
		return t.Name(), false
	}
	return "any", false
}

// jsonSchema 映射 Go 类型到 JSON Schema（OpenAPI 3.0 子集）。
func jsonSchema(t reflect.Type) map[string]any {
	if t.Kind() == reflect.Ptr {
		return jsonSchema(t.Elem())
	}
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}
	}
	if bigIntTypes[t] {
		return map[string]any{"oneOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "integer", "format": "int64"}}}
	}
	if t.Kind() == reflect.Uint64 {
		return map[string]any{"oneOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "integer", "format": "int64"}}}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": jsonSchema(t.Elem())}
	case reflect.Map, reflect.Interface:
		return map[string]any{"type": "object", "additionalProperties": true}
	case reflect.Struct:
		// 登记在清单里的结构体引用 components.schemas 中的具名 schema；
		// 跨包且前端已有同名类型的（如 ResourceAuthCert）与匿名结构体保持宽松 object
		if ts, ok := structTSNames()[t.Name()]; ok {
			return map[string]any{"$ref": "#/components/schemas/" + ts}
		}
		return map[string]any{"type": "object", "additionalProperties": true}
	}
	return map[string]any{}
}

// buildModel 反射结构体生成字段模型。
//
// 匿名嵌入结构体（如 SchemaField 嵌入 formschema.FormField、ResourceAttrDef 嵌入 model.IdModel）
// 按 Go 的字段提升语义展平：字段按内层声明顺序提升到外层，外层同名 json 字段覆盖内层
// （SchemaField 的 Children/Item 覆盖 FormField 的同名字段，使嵌套子字段递归携带资源扩展）。
func buildModel(spec TypeSpec) TypeModel {
	m := TypeModel{TSName: spec.TSName}
	appendStructFields(&m, map[string]int{}, spec.GoType, spec.Request)
	return m
}

// appendStructFields 递归展平结构体字段；idx 记录已有字段位置，用于外层覆盖内层同名字段。
func appendStructFields(m *TypeModel, idx map[string]int, t reflect.Type, request bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		name := parts[0]
		// 匿名嵌入且 json tag 未显式命名：展平内层字段（不产生嵌套字段）
		if f.Anonymous && name == "" {
			et := f.Type
			if et.Kind() == reflect.Ptr {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				appendStructFields(m, idx, et, request)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		omitempty := len(parts) > 1 && parts[1] == "omitempty"

		tsName, pointer := tsType(f.Type)
		// Go 的 nil map / interface 会序列化成 null：语义上是可选字段；
		// 非 omitempty 的切片键始终存在（值为 null 或 []），保持必填与既有前端类型一致
		nullableKind := f.Type.Kind() == reflect.Map || f.Type.Kind() == reflect.Interface
		optional := request || omitempty || pointer || nullableKind

		field := Field{
			Name:     name,
			TypeName: tsName,
			Optional: optional,
			Schema:   jsonSchema(f.Type),
		}
		if pos, ok := idx[name]; ok {
			m.Fields[pos] = field
			continue
		}
		idx[name] = len(m.Fields)
		m.Fields = append(m.Fields, field)
	}
}

// UnregisteredStructTypes 返回 Specs 可达但未登记在 Specs、且前端也没有同名类型的具名结构体。
//
// 未登记的结构体在 TS 里会退化成裸名字（没有对应 interface），在 OpenAPI 里会退化成宽松 object；
// 新增嵌套结构体时必须补进 Specs，contractgen_test 用本函数守住这一点。
func UnregisteredStructTypes() []string {
	known := structTSNames()
	visited := map[reflect.Type]bool{}
	seen := map[string]bool{}
	var out []string
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Ptr || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			t = t.Elem()
		}
		if t == timeType || bigIntTypes[t] || t.Kind() == reflect.Uint64 {
			return
		}
		if t.Kind() == reflect.Map {
			walk(t.Elem())
			return
		}
		if t.Kind() != reflect.Struct || t.Name() == "" {
			return
		}
		if visited[t] {
			return
		}
		visited[t] = true
		if _, ok := known[t.Name()]; !ok {
			if !externalTSNames[t.Name()] && !seen[t.Name()] {
				seen[t.Name()] = true
				out = append(out, t.Name())
			}
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() && !f.Anonymous {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			// 匿名嵌入结构体在 buildModel 里被展平（不产生嵌套引用），其类型本身无需登记
			if f.Anonymous && strings.Split(tag, ",")[0] == "" {
				if et := f.Type; et.Kind() == reflect.Struct || (et.Kind() == reflect.Ptr && et.Elem().Kind() == reflect.Struct) {
					continue
				}
			}
			walk(f.Type)
		}
	}
	for _, spec := range Specs {
		walk(spec.GoType)
	}
	sort.Strings(out)
	return out
}

// GenerateTS 生成前端 TypeScript 类型源码（确定性输出，无时间戳）。
func GenerateTS() string {
	var b strings.Builder
	b.WriteString("// Code generated by server/cmd/contractgen from internal/resource Go types (dto / application / entity). DO NOT EDIT.\n")
	b.WriteString("// 契约文档：docs/api/resource-openapi.json；改后端 DTO 后执行 `go run ./cmd/contractgen` 重新生成。\n")
	b.WriteString("import type { ResourceAuthCert } from '@/types/common';\n\n")
	b.WriteString("/** 64 位整数字段（后端以字符串序列化，json-bigint 按字符串承载，不做数值运算） */\n")
	b.WriteString("export type BigIntLike = string | number;\n\n")
	for _, spec := range Specs {
		m := buildModel(spec)
		kind := "响应"
		if spec.Request {
			kind = "请求"
		}
		fmt.Fprintf(&b, "/** %s（%s，源自 %s） */\n", spec.TSName, kind, spec.GoType.Name())
		fmt.Fprintf(&b, "export interface %s {\n", m.TSName)
		for _, f := range m.Fields {
			opt := ""
			if f.Optional {
				opt = "?"
			}
			fmt.Fprintf(&b, "    %s%s: %s;\n", f.Name, opt, f.TypeName)
		}
		b.WriteString("}\n\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// GenerateOpenAPI 生成 OpenAPI 3.0.3 文档（路径 + 组件 schema）。
func GenerateOpenAPI() []byte {
	schemas := openAPISchemas()
	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   "Mayfly Resource API",
			"version": "1.0.0",
			"description": "资源模块 API 契约（由 server/cmd/contractgen 从 Go DTO 反射生成）。" +
				"响应外层统一包 code/msg/data（data 为下方 components.schemas 中的类型）。",
		},
		"paths":      openAPIPaths(),
		"components": map[string]any{"schemas": schemas},
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		panic(fmt.Sprintf("contractgen: marshal openapi doc: %v", err))
	}
	return append(out, '\n')
}

// openAPISchemas 为每个 DTO Spec 生成 components.schemas 的 object schema。
func openAPISchemas() map[string]any {
	schemas := map[string]any{}
	for _, spec := range Specs {
		m := buildModel(spec)
		props := map[string]any{}
		var required []string
		for _, f := range m.Fields {
			props[f.Name] = f.Schema
			if !f.Optional {
				required = append(required, f.Name)
			}
		}
		sort.Strings(required)
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			schema["required"] = required
		}
		schemas[spec.TSName] = schema
	}
	return schemas
}

// openAPIRef 生成指向 components.schemas 的引用。
func openAPIRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

// openAPIJSONResp 生成统一响应外层（code/msg/data），data 为指定 schema 的引用。
func openAPIJSONResp(name string) map[string]any {
	return openAPIJSONRespSchema(openAPIRef(name))
}

// openAPIJSONRespArray data 为指定 schema 的数组。
func openAPIJSONRespArray(name string) map[string]any {
	return openAPIJSONRespSchema(map[string]any{"type": "array", "items": openAPIRef(name)})
}

// openAPIJSONRespNoData 无响应体的接口（删除、启停等），data 恒为空。
func openAPIJSONRespNoData() map[string]any {
	return openAPIJSONRespSchema(map[string]any{"type": "object", "nullable": true})
}

func openAPIJSONRespSchema(dataSchema map[string]any) map[string]any {
	return map[string]any{
		"description": "OK",
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"code": map[string]any{"type": "integer", "example": 200},
						"msg":  map[string]any{"type": "string"},
						"data": dataSchema,
					},
				},
			},
		},
	}
}

// openAPIReqBody 生成 JSON 请求体定义。
func openAPIReqBody(name string) map[string]any {
	return map[string]any{
		"required": true,
		"content": map[string]any{
			"application/json": map[string]any{"schema": openAPIRef(name)},
		},
	}
}

// openAPIPaths 生成资源模块的路径定义，与 api/resource.go、api/resource_attr.go 的
// ReqConfs 逐条对应（响应类型取各 handler 的 rc.ResData 实际类型）。
func openAPIPaths() map[string]any {
	pathParam := map[string]any{"name": "code", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}
	idParam := map[string]any{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "integer"}}
	typeQuery := map[string]any{"name": "type", "in": "query", "schema": map[string]any{"type": "integer"}}
	return map[string]any{
		"/api/resources/types": map[string]any{
			"get": map[string]any{
				"summary":   "已注册资源类型清单（含 schema 与 viewable）",
				"responses": map[string]any{"200": openAPIJSONRespArray("ResourceTypeDesc")},
			},
		},
		"/api/resources/counts": map[string]any{
			"get": map[string]any{
				"summary": "各类型可达资源计数（key 为类型 key）",
				"parameters": []any{
					map[string]any{"name": "types", "in": "query", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "tagPath", "in": "query", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{"200": openAPIJSONRespSchema(map[string]any{
					"type":                 "object",
					"additionalProperties": map[string]any{"type": "integer"},
				})},
			},
		},
		"/api/resources": map[string]any{
			"get": map[string]any{
				"summary": "统一资源分页查询（type=0 为跨类型混排）",
				"parameters": []any{
					typeQuery,
					map[string]any{"name": "tagPath", "in": "query", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "keyword", "in": "query", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "variant", "in": "query", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "attrKey", "in": "query", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "attrValue", "in": "query", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "pageNum", "in": "query", "schema": map[string]any{"type": "integer"}},
					map[string]any{"name": "pageSize", "in": "query", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{"200": openAPIJSONResp("ResourcePageResult")},
			},
			"post": map[string]any{
				"summary":     "新增资源（code 由服务端生成）",
				"requestBody": openAPIReqBody("ResourceSaveReq"),
				"responses":   map[string]any{"200": openAPIJSONResp("ResourceVO")},
			},
		},
		"/api/resources/{code}": map[string]any{
			"get": map[string]any{
				"summary":    "资源详情",
				"parameters": []any{pathParam},
				"responses":  map[string]any{"200": openAPIJSONResp("ResourceVO")},
			},
			"put": map[string]any{
				"summary":     "修改资源（按 code 定位）",
				"parameters":  []any{pathParam},
				"requestBody": openAPIReqBody("ResourceSaveReq"),
				"responses":   map[string]any{"200": openAPIJSONResp("ResourceVO")},
			},
			"delete": map[string]any{
				"summary":    "删除资源",
				"parameters": []any{pathParam},
				"responses":  map[string]any{"200": openAPIJSONRespNoData()},
			},
		},
		"/api/resources/{code}/status/{status}": map[string]any{
			"put": map[string]any{
				"summary": "启停资源（1 启用 / -1 禁用）",
				"parameters": []any{
					pathParam,
					map[string]any{"name": "status", "in": "path", "required": true, "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{"200": openAPIJSONRespNoData()},
			},
		},
		"/api/resources/test-conn": map[string]any{
			"post": map[string]any{
				"summary":     "测试连接（dry-run，不落库）",
				"requestBody": openAPIReqBody("ResourceTestConnReq"),
				"responses":   map[string]any{"200": openAPIJSONResp("ResourceConnTestResult")},
			},
		},
		"/api/resources/{code}/changes": map[string]any{
			"get": map[string]any{
				"summary": "资源变更记录",
				"parameters": []any{
					pathParam,
					map[string]any{"name": "pageNum", "in": "query", "schema": map[string]any{"type": "integer"}},
					map[string]any{"name": "pageSize", "in": "query", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{"200": openAPIJSONResp("ResourceChangePage")},
			},
		},
		"/api/resource-attrs": map[string]any{
			"get": map[string]any{
				"summary":    "自定义属性定义列表（type=0 为通用属性）",
				"parameters": []any{typeQuery},
				"responses":  map[string]any{"200": openAPIJSONRespArray("ResourceAttrDef")},
			},
			"post": map[string]any{
				"summary":     "保存自定义属性定义",
				"requestBody": openAPIReqBody("ResourceAttrDefSaveReq"),
				"responses":   map[string]any{"200": openAPIJSONResp("ResourceAttrDef")},
			},
		},
		"/api/resource-attrs/{id}": map[string]any{
			"delete": map[string]any{
				"summary":    "删除自定义属性定义",
				"parameters": []any{idParam},
				"responses":  map[string]any{"200": openAPIJSONRespNoData()},
			},
		},
		"/api/resource-attrs/state": map[string]any{
			"get": map[string]any{
				"summary":   "各已注册类型的属性维护状态（rebuilding/failed 期间禁止并发修改）",
				"responses": map[string]any{"200": openAPIJSONRespArray("ResourceTypeState")},
			},
		},
		"/api/resource-attrs/datatypes": map[string]any{
			"get": map[string]any{
				"summary":   "数据类型能力声明 + attrKey 格式（录入界面判据真源）",
				"responses": map[string]any{"200": openAPIJSONResp("AttrDefSpec")},
			},
		},
	}
}

// Generate 返回（TS 源码，OpenAPI JSON）。
func Generate() (string, []byte) {
	return GenerateTS(), GenerateOpenAPI()
}

// normalize 用于比较时统一换行符（Windows 检出可能带 \r\n）。
func normalize(b []byte) string {
	return string(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")))
}
