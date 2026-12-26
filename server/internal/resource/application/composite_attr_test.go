package application

import (
	"context"
	"reflect"
	"testing"

	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
)

// compositeHydrator 测试用表单回显能力：把持久化 host 写回 extra，验证 toVO 会调用 FormHydrator
type compositeHydrator struct{}

func (compositeHydrator) HydrateForm(r *entity.Resource, extra map[string]any) {
	extra["hydrated"] = r.Host
}

func registerCompositeType() {
	RegisterType(TypeDef{
		Type: 3, ModelVersion: 2, Label: "tag.redis", CodePrefix: "redis_",
		AttrSets:        []string{AttrSetHost, AttrSetVariant},
		ColumnFieldWhen: map[string][]string{AttrHost: {"standalone"}},
		Variants:        []VariantDef{{Value: "standalone", Default: true}, {Value: "cluster"}},
		Attrs: []AttrDef{
			{Key: "endpoint", Label: "endpoint", DataType: entity.AttrTypeObject, Fields: []AttrDef{
				{Key: "addr", Label: "addr", DataType: entity.AttrTypeString, Required: true},
				{Key: "tls", Label: "tls", DataType: entity.AttrTypeBool},
				// 嵌套条件子字段：仅 cluster 生效，standalone 下隐藏且不参与必填校验
				{Key: "clusterOnly", Label: "clusterOnly", DataType: entity.AttrTypeString, Required: true, Variants: []string{"cluster"}},
			}},
			{
				Key: "nodes", Label: "nodes", DataType: entity.AttrTypeArray, Required: true,
				MinItems: 1, MaxItems: 3, Variants: []string{"cluster"},
				Item: &AttrDef{DataType: entity.AttrTypeString},
			},
			{
				Key: "groups", Label: "groups", DataType: entity.AttrTypeArray,
				Item: &AttrDef{DataType: entity.AttrTypeArray, Item: &AttrDef{DataType: entity.AttrTypeString}},
			},
		},
		IdentityAttrs: []string{AttrHost},
		Perm:          Perm{Save: "resource:redis:save", Delete: "resource:redis:del"},
	}, WithFormHydrator(func() FormHydrator { return compositeHydrator{} }))
}

func TestCompositeAttrsSchemaValidationAndHydrator(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	registerCompositeType()

	// 1) schema 编译：对象子字段、数组元素、数组套数组、列属性条件显隐
	types, err := env.app.ListTypes(ctx)
	if err != nil {
		t.Fatalf("ListTypes: %v", err)
	}
	var desc *TypeDesc
	for _, td := range types {
		if td.Type == 3 {
			desc = td
		}
	}
	if desc == nil || desc.Schema == nil {
		t.Fatalf("type 3 schema not found")
	}
	fields := map[string]SchemaField{}
	for _, f := range desc.Schema.Fields {
		fields[f.Prop] = f
	}
	hostField, ok := fields[AttrHost]
	if !ok || hostField.When == nil || !reflect.DeepEqual(hostField.When.In, []string{"standalone"}) {
		t.Fatalf("host column field should be standalone-only: %+v", hostField)
	}
	endpointField, ok := fields["endpoint"]
	if !ok || endpointField.Type != "object" || len(endpointField.Children) != 3 {
		t.Fatalf("endpoint object schema = %+v", endpointField)
	}
	if endpointField.Children[2].Prop != "clusterOnly" || endpointField.Children[2].When == nil || !reflect.DeepEqual(endpointField.Children[2].When.In, []string{"cluster"}) {
		t.Fatalf("endpoint.clusterOnly conditional child schema = %+v", endpointField.Children[2])
	}
	if endpointField.Children[0].Prop != "addr" || endpointField.Children[0].Rules == nil || !endpointField.Children[0].Rules.Required {
		t.Fatalf("endpoint.addr child schema = %+v", endpointField.Children[0])
	}
	nodesField, ok := fields["nodes"]
	if !ok || nodesField.Type != "array" || nodesField.MinItems != 1 || nodesField.MaxItems != 3 || nodesField.ItemType != "input" {
		t.Fatalf("nodes array schema = %+v", nodesField)
	}
	if nodesField.When == nil || !reflect.DeepEqual(nodesField.When.In, []string{"cluster"}) {
		t.Fatalf("nodes field should be cluster-only: %+v", nodesField.When)
	}
	groupsField, ok := fields["groups"]
	if !ok || groupsField.Type != "array" || groupsField.Item == nil || groupsField.Item.Type != "array" || groupsField.Item.ItemType != "input" {
		t.Fatalf("nested array schema = %+v", groupsField)
	}

	// 2) 保存合法复合值 + 回显能力
	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "r1", Host: "10.0.0.1:6379", Variant: "standalone", Tags: []string{"tag/"},
		Extra: map[string]any{
			"endpoint": map[string]any{"addr": "10.0.0.1:6379", "tls": true},
			"groups":   []any{[]any{"a", "b"}, []any{"c"}},
		},
	})
	if err != nil {
		t.Fatalf("save composite resource: %v", err)
	}
	ep, ok := vo.Extra["endpoint"].(map[string]any)
	if !ok || ep["addr"] != "10.0.0.1:6379" || ep["tls"] != true {
		t.Fatalf("saved endpoint = %#v", vo.Extra["endpoint"])
	}
	if vo.Extra["hydrated"] != "10.0.0.1:6379" {
		t.Fatalf("FormHydrator should run on VO: %#v", vo.Extra)
	}
	detail, err := env.app.GetByCode(ctx, vo.Code)
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	if detail.Extra["hydrated"] != "10.0.0.1:6379" {
		t.Fatalf("FormHydrator should run on detail: %#v", detail.Extra)
	}
	if got := detail.Extra["groups"]; !reflect.DeepEqual(got, []any{[]any{"a", "b"}, []any{"c"}}) {
		t.Fatalf("detail groups = %#v", got)
	}

	// 2.1) 更新复合值（整体替换）并重新读取，验证写库 JSON 与读取反序列化
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Code: vo.Code, Name: "r1", Host: "10.0.0.1:6379", Variant: "standalone",
		Extra: map[string]any{"endpoint": map[string]any{"addr": "10.0.0.9:6379"}},
	}); err != nil {
		t.Fatalf("update composite resource: %v", err)
	}
	reloaded, err := env.app.GetByCode(ctx, vo.Code)
	if err != nil {
		t.Fatalf("reload updated resource: %v", err)
	}
	reloadedEp, ok := reloaded.Extra["endpoint"].(map[string]any)
	if !ok || reloadedEp["addr"] != "10.0.0.9:6379" {
		t.Fatalf("updated endpoint should replace wholesale: %#v", reloaded.Extra["endpoint"])
	}
	if _, hasTLS := reloadedEp["tls"]; hasTLS {
		t.Fatalf("composite value should be replaced wholesale: %#v", reloadedEp)
	}

	// 3) 非法复合值：对象缺必填子字段 / 未知子字段 / 类型错误
	invalid := []struct {
		name  string
		extra map[string]any
	}{
		{"object missing required child", map[string]any{"endpoint": map[string]any{"tls": true}}},
		{"object unknown child", map[string]any{"endpoint": map[string]any{"addr": "x", "nope": 1}}},
		{"object wrong type", map[string]any{"endpoint": "not-an-object"}},
		{"array wrong item type", map[string]any{"endpoint": map[string]any{"addr": "x"}, "groups": []any{[]any{"a", 1}}}},
		{"nested array wrong shape", map[string]any{"endpoint": map[string]any{"addr": "x"}, "groups": []any{"a"}}},
	}
	for _, tc := range invalid {
		if _, err := env.app.Save(ctx, &dto.SaveReq{
			Type: 3, Name: "bad-" + tc.name, Host: "10.0.0.2:6379", Variant: "standalone", Tags: []string{"tag/"}, Extra: tc.extra,
		}); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}

	// 4) 条件必填数组：cluster 下 nodes 必填、minItems/maxItems 生效
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "cluster-missing", Host: "h1:6379,h2:6379", Variant: "cluster", Tags: []string{"tag/"},
	}); err == nil {
		t.Fatal("cluster without nodes must fail")
	}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "cluster-empty", Host: "h1:6379", Variant: "cluster", Tags: []string{"tag/"},
		Extra: map[string]any{"nodes": []any{}},
	}); err == nil {
		t.Fatal("cluster with empty nodes must fail")
	}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "cluster-too-many", Host: "h1:6379", Variant: "cluster", Tags: []string{"tag/"},
		Extra: map[string]any{"nodes": []any{"a:6379", "b:6379", "c:6379", "d:6379"}},
	}); err == nil {
		t.Fatal("cluster with too many nodes must fail")
	}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "cluster-ok", Host: "h1:6379,h2:6379", Variant: "cluster", Tags: []string{"tag/"},
		Extra: map[string]any{"nodes": []any{"h1:6379", "h2:6379"}},
	}); err != nil {
		t.Fatalf("cluster valid save: %v", err)
	}
	// 嵌套条件子字段：cluster 下必填生效
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "cluster-child-missing", Host: "h1:6379,h2:6379", Variant: "cluster", Tags: []string{"tag/"},
		Extra: map[string]any{"nodes": []any{"h1:6379", "h2:6379"}, "endpoint": map[string]any{"addr": "x"}},
	}); err == nil {
		t.Fatal("cluster endpoint missing conditional required child must fail")
	}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "cluster-child-ok", Host: "h1:6379,h2:6379,h3:6379", Variant: "cluster", Tags: []string{"tag/"},
		Extra: map[string]any{
			"nodes":    []any{"h1:6379", "h2:6379", "h3:6379"},
			"endpoint": map[string]any{"addr": "x", "clusterOnly": "y"},
		},
	}); err != nil {
		t.Fatalf("cluster endpoint with conditional child: %v", err)
	}

	// 5) 自定义属性：支持 string 数组；拒绝 object 类型与复合类型的检索/唯一/列表展示
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 3, AttrKey: "labels", Label: "Labels", DataType: entity.AttrTypeArray,
	}); err != nil {
		t.Fatalf("save custom array attr: %v", err)
	}
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 3, AttrKey: "nested", Label: "Nested", DataType: entity.AttrTypeObject,
	}); err == nil {
		t.Fatal("custom object attr must be rejected")
	}
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 3, AttrKey: "labels2", Label: "Labels2", DataType: entity.AttrTypeArray, Searchable: true,
	}); err == nil {
		t.Fatal("custom array attr with searchable must be rejected")
	}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "custom-ok", Host: "10.0.0.3:6379", Variant: "standalone", Tags: []string{"tag/"},
		Extra: map[string]any{"endpoint": map[string]any{"addr": "10.0.0.3:6379"}, "custom": map[string]any{"labels": []any{"a", "b"}}},
	}); err != nil {
		t.Fatalf("save with custom array: %v", err)
	}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 3, Name: "custom-bad", Host: "10.0.0.4:6379", Variant: "standalone", Tags: []string{"tag/"},
		Extra: map[string]any{"endpoint": map[string]any{"addr": "10.0.0.4:6379"}, "custom": map[string]any{"labels": []any{"a", 1}}},
	}); err == nil {
		t.Fatal("custom array with non-string item must fail")
	}
}
