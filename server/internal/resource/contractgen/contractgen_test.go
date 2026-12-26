package contractgen

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mayfly-go/internal/pkg/consts"
)

// 契约漂移守卫：生成物必须与当前 DTO 反射结果一致。
// 改了后端 DTO 忘记重新生成（或手改生成文件）都会在这里失败，
// 执行 `go run ./cmd/contractgen` 重新生成即可修复。
func TestGeneratedContractIsUpToDate(t *testing.T) {
	ts, openapi := Generate()

	root := filepath.Join("..", "..", "..", "..")
	tsPath := filepath.Join(root, "frontend", "src", "views", "ops", "resource", "generated", "api-types.ts")
	apiPath := filepath.Join(root, "docs", "api", "resource-openapi.json")

	gotTS, err := os.ReadFile(tsPath)
	if err != nil {
		t.Fatalf("读取生成 TS 失败（先执行 go run ./cmd/contractgen）: %v", err)
	}
	if normalize(gotTS) != normalize([]byte(ts)) {
		t.Fatalf("前端契约类型已过期：请执行 go run ./cmd/contractgen 重新生成 %s", tsPath)
	}

	gotAPI, err := os.ReadFile(apiPath)
	if err != nil {
		t.Fatalf("读取 OpenAPI 文档失败（先执行 go run ./cmd/contractgen）: %v", err)
	}
	if normalize(gotAPI) != normalize(openapi) {
		t.Fatalf("OpenAPI 文档已过期：请执行 go run ./cmd/contractgen 重新生成 %s", apiPath)
	}
}

// 契约完整性：清单里每个类型都必须生成出字段，且关键字段不丢（json tag 解析正确）。
func TestSpecsCoverKeyFields(t *testing.T) {
	byName := map[string]TypeModel{}
	for _, spec := range Specs {
		byName[spec.TSName] = buildModel(spec)
	}
	hasField := func(tsName, field string) bool {
		for _, f := range byName[tsName].Fields {
			if f.Name == field {
				return true
			}
		}
		return false
	}
	for _, want := range []struct{ ts, field string }{
		{"ResourceVO", "secretsConfigured"},
		{"ResourceVO", "schemaVersion"},
		{"ResourceSaveReq", "secretsClear"},
		{"ResourceTestConnReq", "authCertCode"},
		{"ResourceQuery", "attrValue"},
		{"ResourceChangeVO", "resourceCode"},
		{"ResourceAttrDefSaveReq", "uniqueAttr"},
		{"ResourceTypeDesc", "capabilities"},
		{"ResourceTypeDesc", "schema"},
		{"ResourceSchemaField", "rawLabel"},
		{"ResourceSchemaField", "children"},
		{"AttrDefSpec", "keyPattern"},
		{"AttrDataTypeCaps", "requiresOptions"},
	} {
		if !hasField(want.ts, want.field) {
			t.Errorf("%s 缺少字段 %s（json tag 解析或 DTO 变更导致）", want.ts, want.field)
		}
	}

	// 请求体字段全部可选（OpenAPI 未声明 required 的惯例）；响应体保留 Go 的必填/可选语义
	for _, spec := range Specs {
		m := byName[spec.TSName]
		for _, f := range m.Fields {
			if spec.Request && !f.Optional {
				t.Errorf("请求类型 %s.%s 应为可选字段", spec.TSName, f.Name)
			}
		}
	}
	if len(byName["ResourceVO"].Fields) == 0 {
		t.Fatal("ResourceVO 不应为空")
	}
	// schemaVersion 是 64 位整数：必须是 BigIntLike（字符串/数字联合），不能退化成 number
	for _, f := range byName["ResourceVO"].Fields {
		if f.Name == "schemaVersion" && f.TypeName != "BigIntLike" {
			t.Errorf("schemaVersion 类型 = %s，应为 BigIntLike", f.TypeName)
		}
	}
	if !strings.Contains(GenerateTS(), "export interface ResourceVO") {
		t.Fatal("TS 输出缺少 ResourceVO")
	}
}

// 匿名嵌入结构体必须按 Go 字段提升语义展平：SchemaField 嵌入 formschema.FormField、
// ResourceAttrDef 嵌入 model.IdModel，前端拿到的是平铺字段，不是嵌套对象。
func TestEmbeddedStructFlattened(t *testing.T) {
	byName := map[string]TypeModel{}
	for _, spec := range Specs {
		byName[spec.TSName] = buildModel(spec)
	}
	fieldOf := func(ts, name string) (Field, bool) {
		for _, f := range byName[ts].Fields {
			if f.Name == name {
				return f, true
			}
		}
		return Field{}, false
	}

	// SchemaField = FormField 核心字段（展平）+ 资源扩展字段
	for _, want := range []string{
		"prop", "label", "type", "placeholder", "description", "defaultValue", "rows", "span",
		"min", "max", "options", "rules", "itemType", "minItems", "maxItems", "addLabel",
		"rawLabel", "control", "when", "group", "listVisible", "searchable", "secret", "children", "item",
	} {
		if _, ok := fieldOf("ResourceSchemaField", want); !ok {
			t.Errorf("ResourceSchemaField 缺少展平字段 %s", want)
		}
	}
	// 外层同名字段覆盖内层：children/item 递归指向 ResourceSchemaField（携带资源扩展），不是 FormField
	if f, _ := fieldOf("ResourceSchemaField", "children"); f.TypeName != "ResourceSchemaField[]" {
		t.Errorf("ResourceSchemaField.children 类型 = %s，应为 ResourceSchemaField[]", f.TypeName)
	}
	if f, _ := fieldOf("ResourceSchemaField", "item"); f.TypeName != "ResourceSchemaField" || !f.Optional {
		t.Errorf("ResourceSchemaField.item = %s optional=%v，应为可选的 ResourceSchemaField", f.TypeName, f.Optional)
	}
	if f, _ := fieldOf("ResourceSchemaField", "when"); f.TypeName != "ResourceWhenCond" || !f.Optional {
		t.Errorf("ResourceSchemaField.when = %s optional=%v，应为可选的 ResourceWhenCond", f.TypeName, f.Optional)
	}
	if f, _ := fieldOf("ResourceSchemaField", "rules"); f.TypeName != "ResourceFormRules" {
		t.Errorf("ResourceSchemaField.rules 类型 = %s，应为 ResourceFormRules", f.TypeName)
	}

	// ResourceAttrDef 嵌入 model.IdModel：id 展平为 BigIntLike（json-bigint 按字符串承载 64 位整数）
	if f, ok := fieldOf("ResourceAttrDef", "id"); !ok || f.TypeName != "BigIntLike" {
		t.Errorf("ResourceAttrDef.id = %+v，应为展平的 BigIntLike", f)
	}

	// 类型元数据嵌套引用：ResourceTypeDesc 的 capabilities/perm/schema/variants 指向具名类型
	if f, _ := fieldOf("ResourceTypeDesc", "schema"); f.TypeName != "ResourceFormSchema" || !f.Optional {
		t.Errorf("ResourceTypeDesc.schema = %s optional=%v，应为可选的 ResourceFormSchema", f.TypeName, f.Optional)
	}
	if f, _ := fieldOf("ResourceTypeDesc", "variants"); f.TypeName != "ResourceVariantDef[]" {
		t.Errorf("ResourceTypeDesc.variants 类型 = %s，应为 ResourceVariantDef[]", f.TypeName)
	}
	if f, _ := fieldOf("AttrDefSpec", "dataTypes"); f.TypeName != "AttrDataTypeCaps[]" {
		t.Errorf("AttrDefSpec.dataTypes 类型 = %s，应为 AttrDataTypeCaps[]", f.TypeName)
	}
}

// OpenAPI：嵌套结构体字段必须是 $ref 且引用可达，不允许出现悬空引用或退化成的宽松 object。
func TestOpenAPINestedRefsResolve(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(GenerateOpenAPI(), &doc); err != nil {
		t.Fatalf("OpenAPI JSON 解析失败: %v", err)
	}
	components := doc["components"].(map[string]any)["schemas"].(map[string]any)
	schemaOf := func(name string) map[string]any {
		s, ok := components[name].(map[string]any)
		if !ok {
			t.Fatalf("components.schemas 缺少 %s", name)
		}
		return s
	}
	propsOf := func(name string) map[string]any {
		return schemaOf(name)["properties"].(map[string]any)
	}

	if ref := propsOf("ResourceTypeDesc")["schema"].(map[string]any)["$ref"]; ref != "#/components/schemas/ResourceFormSchema" {
		t.Errorf("ResourceTypeDesc.schema 应为 ResourceFormSchema 的 $ref，实际 %v", ref)
	}
	children := propsOf("ResourceSchemaField")["children"].(map[string]any)
	items := children["items"].(map[string]any)
	if items["$ref"] != "#/components/schemas/ResourceSchemaField" {
		t.Errorf("ResourceSchemaField.children.items 应递归引用 ResourceSchemaField，实际 %v", items)
	}
	if ref := propsOf("ResourceSchemaField")["rules"].(map[string]any)["$ref"]; ref != "#/components/schemas/ResourceFormRules" {
		t.Errorf("ResourceSchemaField.rules 应为 ResourceFormRules 的 $ref，实际 %v", ref)
	}
	if _, ok := propsOf("ResourceAttrDef")["id"].(map[string]any)["oneOf"]; !ok {
		t.Errorf("ResourceAttrDef.id 应为 BigIntLike 的 oneOf 声明")
	}

	// 全文档所有 $ref 必须能在 components.schemas 里找到
	var dangling []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				name := strings.TrimPrefix(ref, "#/components/schemas/")
				if _, exists := components[name]; !exists {
					dangling = append(dangling, ref)
				}
			}
			for _, child := range x {
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(doc)
	if len(dangling) > 0 {
		t.Errorf("OpenAPI 存在悬空 $ref: %v", dangling)
	}
}

// 嵌套结构体漏登记会在 TS 里退化成未声明的裸类型名：用可达性遍历兜住。
func TestAllNestedStructsRegistered(t *testing.T) {
	if missing := UnregisteredStructTypes(); len(missing) > 0 {
		t.Errorf("以下嵌套结构体未登记进 Specs（TS 会引用不存在的类型）: %v", missing)
	}
}

// 资源类型中心元数据生成物漂移守卫：后端 manifest 改了忘记重新生成，前端枚举/按需加载映射
// 会静默使用旧清单（图标/权限码/模块路径错位），必须在这里失败。
func TestGeneratedResourceTypesIsUpToDate(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	path := filepath.Join(root, "frontend", "src", "common", "resourceTypes.generated.ts")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取资源类型生成物失败（先执行 go run ./cmd/contractgen）: %v", err)
	}
	if normalize(got) != normalize([]byte(GenerateResourceTypesTS())) {
		t.Fatalf("前端资源类型清单已过期：请执行 go run ./cmd/contractgen 重新生成 %s", path)
	}
}

// 中心元数据自洽性：受管主体必须带键名/权限码/前缀/前端模块，权限码必须与键名同源；
// 非主体（凭证/库名）不得登记键名（否则告警/AI 工具会匹配到永远不存在的资源类型）。
func TestResourceTypeManifestSelfConsistent(t *testing.T) {
	metas := consts.ResourceTypeMetas()
	if len(metas) == 0 {
		t.Fatal("资源类型中心元数据表不得为空")
	}
	seenValue := map[int8]bool{}
	seenKey := map[string]bool{}
	seenEnum := map[string]bool{}
	seenPrefix := map[string]bool{}
	for _, meta := range metas {
		if seenValue[meta.Value] {
			t.Errorf("类型数值重复: %d", meta.Value)
		}
		seenValue[meta.Value] = true
		if meta.LabelKey == "" {
			t.Errorf("类型 %d 缺少 LabelKey", meta.Value)
		}
		if meta.Icon == "" {
			t.Errorf("类型 %d 缺少 Icon", meta.Value)
		}
		if meta.EnumName != "" {
			if seenEnum[meta.EnumName] {
				t.Errorf("EnumName 重复: %s", meta.EnumName)
			}
			seenEnum[meta.EnumName] = true
		}
		if meta.Subject {
			if meta.Key == "" {
				t.Errorf("资源主体类型 %d 缺少 Key", meta.Value)
			}
			if seenKey[meta.Key] {
				t.Errorf("类型键重复: %s", meta.Key)
			}
			seenKey[meta.Key] = true
			if meta.CodePrefix == "" {
				t.Errorf("资源主体类型 %d 缺少 CodePrefix", meta.Value)
			}
			if seenPrefix[meta.CodePrefix] {
				t.Errorf("CodePrefix 重复: %s", meta.CodePrefix)
			}
			seenPrefix[meta.CodePrefix] = true
			if meta.Module == "" {
				t.Errorf("资源主体类型 %d 缺少前端模块目录 Module", meta.Value)
			}
			if want := consts.ResourceTypePermCode(meta.Key, "save"); meta.PermSave != want {
				t.Errorf("类型 %d PermSave = %q, want %q", meta.Value, meta.PermSave, want)
			}
			if want := consts.ResourceTypePermCode(meta.Key, "del"); meta.PermDelete != want {
				t.Errorf("类型 %d PermDelete = %q, want %q", meta.Value, meta.PermDelete, want)
			}
		} else if meta.Key != "" || meta.PermSave != "" || meta.PermDelete != "" || meta.Module != "" {
			t.Errorf("非资源主体类型 %d 不应登记 Key/Perm/Module", meta.Value)
		}
	}
	// 键名表与主体声明同源
	withKey := consts.ResourceTypeWithKey()
	if len(withKey) != len(seenKey) {
		t.Errorf("ResourceTypeWithKey 数量 %d 与 manifest 主体数量 %d 不一致", len(withKey), len(seenKey))
	}
	for _, value := range withKey {
		if !seenValue[value] {
			t.Errorf("键名表登记了 manifest 未声明的类型 %d", value)
		}
	}
	for _, known := range consts.KnownResourceTypes {
		if !seenValue[known] {
			t.Errorf("KnownResourceTypes 登记了 manifest 未声明的类型 %d", known)
		}
	}
}

// 路由覆盖守卫：openAPIPaths 必须与 api 包 ReqConfs 里真实注册的路由逐条对应。
//
// 契约是手写清单，新增接口时漏登记不会报错，只会让 OpenAPI 悄悄落后于真实路由
// （本仓已发生过：15 条路由只声明了 6 条，且两条的响应类型写错）。
// req.Conf 的 method/path 未导出，这里用 go/ast 解析 api 源码取路由，不改 pkg/req。
func TestOpenAPIPathsCoverRegisteredRoutes(t *testing.T) {
	fset := token.NewFileSet()
	apiDir := filepath.Join("..", "api")
	entries, err := os.ReadDir(apiDir)
	if err != nil {
		t.Fatalf("read api package dir: %v", err)
	}
	var files []*ast.File
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(apiDir, entry.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse api file %s: %v", entry.Name(), err)
		}
		files = append(files, f)
	}

	ctorMethod := map[string]string{
		"NewGet": "GET", "NewPost": "POST", "NewPut": "PUT", "NewDelete": "DELETE",
	}
	// 真实路由集合："METHOD /api/group/path"
	real := map[string]bool{}
	for _, f := range files {
		// 源码里 req.NewXxx(...) 写在 req.NewConfs("group", ...) 之前，
		// 故先取本文件的 group，再收集路由。
		var group string
		type route struct{ method, path string }
		var routes []route
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if sel.Sel.Name == "NewConfs" {
				group = strings.Trim(lit.Value, `"`)
				return true
			}
			if method, ok := ctorMethod[sel.Sel.Name]; ok {
				routes = append(routes, route{method, strings.Trim(lit.Value, `"`)})
			}
			return true
		})
		if group == "" {
			continue
		}
		for _, r := range routes {
			// gin 风格 :code → OpenAPI 风格 {code}
			segments := strings.Split(r.path, "/")
			for i, seg := range segments {
				if strings.HasPrefix(seg, ":") {
					segments[i] = "{" + seg[1:] + "}"
				}
			}
			real[r.method+" /api/"+group+strings.Join(segments, "/")] = true
		}
	}
	if len(real) == 0 {
		t.Fatal("未从 api 包解析出任何路由，守卫已失效")
	}

	declared := map[string]bool{}
	for p, item := range openAPIPaths() {
		for method := range item.(map[string]any) {
			declared[strings.ToUpper(method)+" "+p] = true
		}
	}

	for route := range real {
		if !declared[route] {
			t.Errorf("路由 %s 已在 api 包注册但 OpenAPI 未声明", route)
		}
	}
	for route := range declared {
		if !real[route] {
			t.Errorf("OpenAPI 声明了 api 包不存在的路由 %s", route)
		}
	}
}
