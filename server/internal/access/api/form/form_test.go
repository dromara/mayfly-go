package form

import (
	"strings"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/pkg/validatorx"
)

func TestPolicyFormsBindingConstraints(t *testing.T) {
	validatorx.Init()

	valid := &PolicySave{
		ScopeType:   1,
		ScopeRefs:   []string{"default/1|m1/"},
		ObjectKind:  "machine.command",
		Patterns:    []entity.PatternFields{{"value": "rm"}},
		Matcher:     "regex",
		SubjectType: "all",
		Effect:      entity.EffectDeny,
		Remark:      strings.Repeat("r", 255),
		Filter:      strings.Repeat("f", 1000),
	}
	if err := validatorx.Validate(valid); err != nil {
		t.Fatalf("boundary PolicySave should pass: %v", err)
	}

	overRemark := *valid
	overRemark.Remark = strings.Repeat("r", 256)
	if err := validatorx.Validate(&overRemark); err == nil {
		t.Fatal("overlong policy remark must be rejected")
	}
	overFilter := *valid
	overFilter.Filter = strings.Repeat("f", 1001)
	if err := validatorx.Validate(&overFilter); err == nil {
		t.Fatal("overlong policy filter must be rejected")
	}
	missingScope := *valid
	missingScope.ScopeRefs = nil
	if err := validatorx.Validate(&missingScope); err == nil {
		t.Fatal("policy without scope refs must be rejected")
	}
	missingEffect := *valid
	missingEffect.Effect = ""
	if err := validatorx.Validate(&missingEffect); err == nil {
		t.Fatal("policy without effect must be rejected")
	}

	if err := validatorx.Validate(&PolicyProbe{
		ObjectKind: "machine.command",
		Matcher:    "regex",
		Patterns:   []entity.PatternFields{{"value": "rm"}},
	}); err != nil {
		t.Fatalf("valid PolicyProbe should pass: %v", err)
	}
	if err := validatorx.Validate(&PolicyProbe{Matcher: "regex", Patterns: []entity.PatternFields{{"value": "rm"}}}); err == nil {
		t.Fatal("PolicyProbe without objectKind must be rejected")
	}

	explain := &PolicyExplain{ScopeType: 1, Action: "read"}
	if err := validatorx.Validate(explain); err != nil {
		t.Fatalf("valid PolicyExplain should pass: %v", err)
	}
	if err := validatorx.Validate(&PolicyExplain{Action: "read"}); err == nil {
		t.Fatal("PolicyExplain without scopeType must be rejected")
	}
	if err := validatorx.Validate(&PolicyExplain{ScopeType: 1}); err == nil {
		t.Fatal("PolicyExplain without action must be rejected")
	}
}
