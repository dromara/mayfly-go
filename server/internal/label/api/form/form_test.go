package form

import (
	"strings"
	"testing"

	"mayfly-go/pkg/validatorx"
)

func TestLabelFormLengthConstraints(t *testing.T) {
	validatorx.Init()
	if err := validatorx.Validate(&LabelForm{LabelKey: strings.Repeat("键", 100), LabelValue: strings.Repeat("值", 200)}); err != nil {
		t.Fatalf("boundary label form should pass: %v", err)
	}
	if err := validatorx.Validate(&LabelForm{LabelKey: strings.Repeat("键", 101), LabelValue: "v"}); err == nil {
		t.Fatal("overlong label key must be rejected")
	}
	if err := validatorx.Validate(&LabelForm{LabelKey: "k", LabelValue: strings.Repeat("值", 201)}); err == nil {
		t.Fatal("overlong label value must be rejected")
	}
	if err := validatorx.Validate(&LabelForm{}); err == nil {
		t.Fatal("empty label key/value must be rejected")
	}

	validBinding := &LabelBindingForm{LabelId: 1, TargetType: strings.Repeat("t", 50), TargetCode: strings.Repeat("c", 64)}
	if err := validatorx.Validate(validBinding); err != nil {
		t.Fatalf("boundary label binding should pass: %v", err)
	}
	if err := validatorx.Validate(&LabelBindingForm{LabelId: 0, TargetType: "resource", TargetCode: "c"}); err == nil {
		t.Fatal("missing labelId must be rejected")
	}
	if err := validatorx.Validate(&LabelBindingForm{LabelId: 1, TargetType: strings.Repeat("t", 51), TargetCode: "c"}); err == nil {
		t.Fatal("overlong targetType must be rejected")
	}
	if err := validatorx.Validate(&LabelBindingForm{LabelId: 1, TargetType: "resource", TargetCode: strings.Repeat("c", 65)}); err == nil {
		t.Fatal("overlong targetCode must be rejected")
	}
}
