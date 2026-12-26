package dto

import (
	"strings"
	"testing"

	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/validatorx"
)

func TestResourceRequestAuthCertLengthConstraints(t *testing.T) {
	validatorx.Init()
	cert := func(code string) []*tagentity.ResourceAuthCert {
		return []*tagentity.ResourceAuthCert{{
			Code:           code,
			Type:           tagentity.AuthCertTypePrivate,
			CiphertextType: tagentity.AuthCertCiphertextTypePassword,
		}}
	}
	boundary := cert(strings.Repeat("a", 50))
	for _, req := range []any{
		&SaveReq{Type: 1, Name: "ok", AuthCerts: boundary},
		&TestConnReq{Type: 1, Name: "ok", AuthCerts: boundary},
	} {
		if err := validatorx.Validate(req); err != nil {
			t.Fatalf("boundary nested auth cert code should pass: %v", err)
		}
	}
	overlong := cert(strings.Repeat("a", 51))
	for _, req := range []any{
		&SaveReq{Type: 1, Name: "ok", AuthCerts: overlong},
		&TestConnReq{Type: 1, Name: "ok", AuthCerts: overlong},
	} {
		if err := validatorx.Validate(req); err == nil {
			t.Fatalf("overlong nested auth cert code must be rejected: %T", req)
		}
	}
}
