package application

import (
	"strings"
	"testing"

	"mayfly-go/internal/alert/domain/entity"
)

func TestParseLabelBindingJSON(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantNil bool
		wantKey string
		wantErr bool
	}{
		{"empty", "", true, "", false},
		{"blank", "   ", true, "", false},
		{"null", "null", true, "", false},
		{"empty object", "{}", true, "", false},
		{"valid", `{"env":"prod"}`, false, "env", false},
		{"invalid json", "not json", false, "", true},
		{"array", `[1,2]`, false, "", true},
		{"non string value", `{"env":1}`, false, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseLabelBindingJSON(c.raw)
			if (err != nil) != c.wantErr {
				t.Fatalf("parseLabelBindingJSON(%q) err = %v, wantErr %v", c.raw, err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if (got == nil) != c.wantNil {
				t.Fatalf("parseLabelBindingJSON(%q) = %v, wantNil %v", c.raw, got, c.wantNil)
			}
			if c.wantKey != "" && got[c.wantKey] != "prod" {
				t.Fatalf("parseLabelBindingJSON(%q) = %v, want %s=prod", c.raw, got, c.wantKey)
			}
		})
	}
}

// 事件/规则标签的宽松解析与配置绑定严格解析必须共用同一套归一化口径
func TestParseRuleLabelsNormalizationMatchesBindingJSON(t *testing.T) {
	for _, raw := range []string{"", "   ", "null", "{}"} {
		if got := parseRuleLabels(raw); len(got) != 0 {
			t.Errorf("parseRuleLabels(%q) = %v, want empty", raw, got)
		}
	}
	got := parseRuleLabels(`{"env":"prod"}`)
	if got["env"] != "prod" {
		t.Fatalf("parseRuleLabels valid = %v", got)
	}
}

func TestCheckInhibitionLabelMatching(t *testing.T) {
	rule := func(sourceMatch, targetMatch, equal string) *entity.AlertInhibition {
		return &entity.AlertInhibition{SourceMatch: sourceMatch, TargetMatch: targetMatch, Equal: equal}
	}
	source := map[string]string{"env": "prod", "cluster": "c1"}
	target := map[string]string{"env": "prod", "cluster": "c1"}

	if !checkInhibition(rule(`{"env":"prod"}`, `{"env":"prod"}`, `["cluster"]`), source, target) {
		t.Fatal("matching inhibition rule should trigger")
	}
	if checkInhibition(rule(``, `{"env":"prod"}`, `[]`), source, target) {
		t.Fatal("empty source match must not trigger (match-all only applies to policy matching)")
	}
	if checkInhibition(rule(`{"env":"prod"}`, `{}`, `[]`), source, target) {
		t.Fatal("empty target match must not trigger")
	}
	if checkInhibition(rule(`{"env":"prod"}`, `{"env":"staging"}`, `[]`), source, target) {
		t.Fatal("mismatched target matcher should not trigger")
	}
	mismatchTarget := map[string]string{"env": "prod", "cluster": "c2"}
	if checkInhibition(rule(`{"env":"prod"}`, `{"env":"prod"}`, `["cluster"]`), source, mismatchTarget) {
		t.Fatal("equal label mismatch should not trigger")
	}
	if _, err := parseLabelBindingJSON(`{"env":`); err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatal("broken json should return error")
	}
}
