package validatorx

import "testing"

func TestIsIdentifier(t *testing.T) {
	valid := []string{"id", "user_name", "_tmp1", "A0"}
	for _, s := range valid {
		if !IsIdentifier(s) {
			t.Errorf("IsIdentifier(%q) = false, want true", s)
		}
	}
	invalid := []string{"", "1abc", "a.b", "a-b", "a b", "用户", "a\n"}
	for _, s := range invalid {
		if IsIdentifier(s) {
			t.Errorf("IsIdentifier(%q) = true, want false", s)
		}
	}
}

func TestIsQualifiedIdentifier(t *testing.T) {
	valid := []string{"id", "t.id", "user_name", "schema_1.col_2"}
	for _, s := range valid {
		if !IsQualifiedIdentifier(s) {
			t.Errorf("IsQualifiedIdentifier(%q) = false, want true", s)
		}
	}
	invalid := []string{"", "1abc", "a.b.c", "a.", ".b", "a-b", "a b;drop"}
	for _, s := range invalid {
		if IsQualifiedIdentifier(s) {
			t.Errorf("IsQualifiedIdentifier(%q) = true, want false", s)
		}
	}
}
