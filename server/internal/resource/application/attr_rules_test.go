package application

import (
	"context"
	"testing"

	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
)

// TestStringRulesApplyToEnumAndMultiValueAttrs 校验声明期允许的字符串规则在运行时真正生效：
// enum 整值校验长度，multiEnum / tags 逐元素校验长度与正则（声明与校验同源，不出现「配置成功但永不生效」）。
func TestStringRulesApplyToEnumAndMultiValueAttrs(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "level", Label: "level", DataType: entity.AttrTypeEnum,
		Options: `[{"value":"a","label":"A"},{"value":"ok","label":"OK"},{"value":"long-value","label":"Long"}]`,
		Rules:   `{"minLength":2,"maxLength":5}`,
	}); err != nil {
		t.Fatalf("save enum attr def: %v", err)
	}
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "tagsx", Label: "tags", DataType: entity.AttrTypeMultiEnum,
		Options: `[{"value":"x","label":"X"},{"value":"too-long","label":"TL"}]`,
		Rules:   `{"maxLength":3}`,
	}); err != nil {
		t.Fatalf("save multiEnum attr def: %v", err)
	}
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "labels", Label: "labels", DataType: entity.AttrTypeTags,
		Rules: `{"pattern":"^[a-z]+$"}`,
	}); err != nil {
		t.Fatalf("save tags attr def: %v", err)
	}

	save := func(host string, custom map[string]any) error {
		_, err := env.app.Save(ctx, &dto.SaveReq{
			Type: 7, Name: "r-" + host, Host: host, Port: 1, Variant: "standalone", Tags: []string{"tag/"},
			Extra: map[string]any{"custom": custom},
		})
		return err
	}
	// enum：选项合法但长度违规 → 拒绝；长度合法 → 通过
	if err := save("10.0.0.1", map[string]any{"level": "a"}); err == nil {
		t.Fatal("enum value shorter than minLength must fail")
	}
	if err := save("10.0.0.2", map[string]any{"level": "long-value"}); err == nil {
		t.Fatal("enum value longer than maxLength must fail")
	}
	if err := save("10.0.0.3", map[string]any{"level": "long"}); err == nil {
		t.Fatal("enum value must be one of options")
	}
	if err := save("10.0.0.4", map[string]any{"level": "ok"}); err != nil {
		t.Fatalf("valid enum value should pass: %v", err)
	}
	// multiEnum：逐元素长度校验
	if err := save("10.0.0.5", map[string]any{"tagsx": []any{"x", "too-long"}}); err == nil {
		t.Fatal("multiEnum item longer than maxLength must fail")
	}
	if err := save("10.0.0.6", map[string]any{"tagsx": []any{"x"}}); err != nil {
		t.Fatalf("valid multiEnum should pass: %v", err)
	}
	// tags：逐元素 pattern 校验
	if err := save("10.0.0.7", map[string]any{"labels": []any{"ok", "BAD"}}); err == nil {
		t.Fatal("tags item violating pattern must fail")
	}
	if err := save("10.0.0.8", map[string]any{"labels": []any{"ok", "fine"}}); err != nil {
		t.Fatalf("valid tags should pass: %v", err)
	}
}

// TestAttrRulesDefinitionValidation 规则定义自检复用 pkg/validatorx：非法正则/倒置或负长度区间在定义期被拒
func TestAttrRulesDefinitionValidation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	cases := []struct {
		attrKey string
		rules   string
	}{
		{"badpat", `{"pattern":"("}`},
		{"badlen", `{"minLength":5,"maxLength":4}`},
		{"neglen", `{"minLength":-1}`},
	}
	for _, c := range cases {
		if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
			ResourceType: 7, AttrKey: c.attrKey, Label: c.attrKey, DataType: entity.AttrTypeString, Rules: c.rules,
		}); err == nil {
			t.Errorf("attr %s rules %s must be rejected at definition save", c.attrKey, c.rules)
		}
	}
}
