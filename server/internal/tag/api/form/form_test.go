package form

import (
	"strings"
	"testing"

	"mayfly-go/pkg/validatorx"
)

func TestTagTreeAndAuthCertFormLengthConstraints(t *testing.T) {
	validatorx.Init()
	if err := validatorx.Validate(&TagTree{Name: strings.Repeat("名", 50), Remark: strings.Repeat("r", 255)}); err != nil {
		t.Fatalf("tag tree boundary length should pass: %v", err)
	}
	if err := validatorx.Validate(&TagTree{Name: strings.Repeat("名", 51)}); err == nil {
		t.Fatal("overlong tag name must be rejected")
	}
	if err := validatorx.Validate(&TagTree{Name: "ok", Remark: strings.Repeat("r", 256)}); err == nil {
		t.Fatal("overlong tag remark must be rejected")
	}
	if err := validatorx.Validate(&TagTree{}); err == nil {
		t.Fatal("empty tag name must be rejected")
	}
	if err := validatorx.Validate(&TagTree{Name: "ok", ParentCodePath: strings.Repeat("a", 687)}); err != nil {
		t.Fatalf("parent codePath boundary length should pass: %v", err)
	}
	if err := validatorx.Validate(&TagTree{Name: "ok", ParentCodePath: strings.Repeat("a", 688)}); err == nil {
		t.Fatal("overlong parent codePath must be rejected")
	}

	if err := validatorx.Validate(&AuthCertForm{Code: strings.Repeat("a", 50), Type: 1, CiphertextType: 1}); err != nil {
		t.Fatalf("auth cert code boundary length should pass: %v", err)
	}
	if err := validatorx.Validate(&AuthCertForm{Code: strings.Repeat("a", 51), Type: 1, CiphertextType: 1}); err == nil {
		t.Fatal("overlong auth cert code must be rejected")
	}
}
