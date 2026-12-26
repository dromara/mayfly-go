package validatorx

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func TestStringRuleValidate(t *testing.T) {
	rule := StringRule{MinLength: 2, MaxLength: 4, Pattern: `^[a-z]+$`}
	if err := rule.ValidateDefinition(); err != nil {
		t.Fatalf("valid rule definition rejected: %v", err)
	}
	if err := rule.Validate("abc"); err != nil {
		t.Fatalf("valid value rejected: %v", err)
	}
	if err := rule.Validate("ab"); err != nil {
		t.Fatalf("boundary min value rejected: %v", err)
	}
	if err := rule.Validate("abcd"); err != nil {
		t.Fatalf("boundary max value rejected: %v", err)
	}
	if err := rule.Validate("a"); !errors.Is(err, ErrValueTooShort) {
		t.Fatalf("short value error = %v, want ErrValueTooShort", err)
	}
	if err := rule.Validate("abcde"); !errors.Is(err, ErrValueTooLong) {
		t.Fatalf("long value error = %v, want ErrValueTooLong", err)
	}
	if err := rule.Validate("AB"); !errors.Is(err, ErrPatternMismatch) {
		t.Fatalf("pattern mismatch error = %v, want ErrPatternMismatch", err)
	}

	// 长度按 rune 计数：4 个汉字算 4 个字符
	cn := StringRule{MinLength: 2, MaxLength: 4, Pattern: `^中`}
	if err := cn.Validate("中文字符"); err != nil {
		t.Fatalf("4 runes should pass: %v", err)
	}
	if err := cn.Validate("中"); !errors.Is(err, ErrValueTooShort) {
		t.Fatalf("1 rune error = %v, want ErrValueTooShort", err)
	}
	if err := cn.Validate("中文字符串"); !errors.Is(err, ErrValueTooLong) {
		t.Fatalf("5 runes error = %v, want ErrValueTooLong", err)
	}
}

func TestStringRuleDefinition(t *testing.T) {
	cases := []struct {
		name string
		rule StringRule
		want error
	}{
		{"negative min", StringRule{MinLength: -1}, ErrRuleLengthRange},
		{"negative max", StringRule{MaxLength: -1}, ErrRuleLengthRange},
		{"min greater than max", StringRule{MinLength: 5, MaxLength: 4}, ErrRuleLengthRange},
		{"invalid pattern", StringRule{Pattern: "("}, ErrRulePatternInvalid},
	}
	for _, c := range cases {
		err := c.rule.ValidateDefinition()
		if !errors.Is(err, c.want) {
			t.Errorf("%s: error = %v, want %v", c.name, err, c.want)
		}
		if !errors.Is(err, ErrRuleInvalid) {
			t.Errorf("%s: error = %v, want wrap ErrRuleInvalid", c.name, err)
		}
	}
	if err := (StringRule{MinLength: 3, MaxLength: 3}).ValidateDefinition(); err != nil {
		t.Fatalf("equal min/max should be valid: %v", err)
	}

	if err := (StringRule{Pattern: "("}).Validate("x"); !errors.Is(err, ErrRulePatternInvalid) {
		t.Fatalf("invalid pattern validate error = %v, want ErrRulePatternInvalid", err)
	}
}

func TestNumberRule(t *testing.T) {
	min, max := -1.5, 10.0
	rule := NumberRule{Min: &min, Max: &max}
	if err := rule.ValidateDefinition(); err != nil {
		t.Fatalf("valid number rule rejected: %v", err)
	}
	for _, v := range []float64{-1.5, 0, 10} {
		if err := rule.Validate(v); err != nil {
			t.Errorf("value %v rejected: %v", v, err)
		}
	}
	if err := rule.Validate(-1.6); !errors.Is(err, ErrValueBelowMin) {
		t.Fatalf("below min error = %v, want ErrValueBelowMin", err)
	}
	if err := rule.Validate(10.1); !errors.Is(err, ErrValueAboveMax) {
		t.Fatalf("above max error = %v, want ErrValueAboveMax", err)
	}
	if err := rule.Validate(math.NaN()); !errors.Is(err, ErrValueNotFinite) {
		t.Fatalf("NaN error = %v, want ErrValueNotFinite", err)
	}
	if err := rule.Validate(math.Inf(1)); !errors.Is(err, ErrValueNotFinite) {
		t.Fatalf("+Inf error = %v, want ErrValueNotFinite", err)
	}

	badMin, badMax := 5.0, 4.0
	if err := (NumberRule{Min: &badMin, Max: &badMax}).ValidateDefinition(); !errors.Is(err, ErrRuleRange) {
		t.Fatalf("min>max error = %v, want ErrRuleRange", err)
	}
	nan := math.NaN()
	if err := (NumberRule{Min: &nan}).ValidateDefinition(); !errors.Is(err, ErrRuleRange) {
		t.Fatalf("NaN boundary error = %v, want ErrRuleRange", err)
	}
	if err := (NumberRule{}).ValidateDefinition(); err != nil {
		t.Fatalf("empty number rule should be valid: %v", err)
	}
}

func TestEnumRule(t *testing.T) {
	rule := NewEnumRule("a", "b").Add(3, true)
	for _, v := range []any{"a", "b", 3, "3", true, "true"} {
		if err := rule.Validate(v); err != nil {
			t.Errorf("value %v rejected: %v", v, err)
		}
	}
	for _, v := range []any{"c", 4, false} {
		if err := rule.Validate(v); !errors.Is(err, ErrValueNotInEnum) {
			t.Errorf("value %v error = %v, want ErrValueNotInEnum", v, err)
		}
	}
	var nilRule *EnumRule
	if nilRule.Contains("a") {
		t.Fatal("nil enum rule must not contain any value")
	}
	if err := nilRule.Validate("a"); !errors.Is(err, ErrValueNotInEnum) {
		t.Fatalf("nil enum rule error = %v, want ErrValueNotInEnum", err)
	}
}

func TestRulesJSONAndDefinition(t *testing.T) {
	var rules Rules
	if err := json.Unmarshal([]byte(`{"pattern":"^[a-z]+$","minLength":2,"maxLength":5,"min":0.5,"max":9}`), &rules); err != nil {
		t.Fatalf("unmarshal rules failed: %v", err)
	}
	if !rules.HasStringRules() || !rules.HasNumericRules() {
		t.Fatalf("expected both string and numeric rules declared, got %+v", rules)
	}
	if err := rules.ValidateDefinition(); err != nil {
		t.Fatalf("valid rules rejected: %v", err)
	}
	if err := rules.String().Validate("abc"); err != nil {
		t.Fatalf("string rule rejected valid value: %v", err)
	}
	if err := rules.Number().Validate(0.1); !errors.Is(err, ErrValueBelowMin) {
		t.Fatalf("number rule error = %v, want ErrValueBelowMin", err)
	}
	if err := rules.Number().Validate(9); err != nil {
		t.Fatalf("number rule rejected boundary value: %v", err)
	}

	var empty Rules
	if empty.HasStringRules() || empty.HasNumericRules() || empty.ValidateDefinition() != nil {
		t.Fatalf("zero Rules should be empty and valid")
	}
	var badLength Rules
	if err := json.Unmarshal([]byte(`{"minLength":5,"maxLength":4}`), &badLength); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if err := badLength.ValidateDefinition(); !errors.Is(err, ErrRuleLengthRange) {
		t.Fatalf("reversed length range error = %v, want ErrRuleLengthRange", err)
	}
}
