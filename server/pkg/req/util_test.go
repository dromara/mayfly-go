package req

import (
	"strings"
	"testing"

	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/validatorx"

	"github.com/gin-gonic/gin/binding"
)

type bindTestForm struct {
	Name string `json:"name" binding:"required,max=4" msg:"required=名称不能为空,max=名称长度不能超过4个字符"`
	Code string `json:"code" binding:"required,max=3" msg:"required=编码不能为空,max=编码长度不能超过3个字符"`
}

func assertBizMessage(t *testing.T, err error, wantCode int16, wantMsg string) {
	t.Helper()
	bizErr, ok := err.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", err, err)
	}
	if bizErr.Code() != wantCode {
		t.Fatalf("code = %d, want %d", bizErr.Code(), wantCode)
	}
	if !strings.Contains(bizErr.Error(), wantMsg) {
		t.Fatalf("message = %q, want contains %q", bizErr.Error(), wantMsg)
	}
}

func TestConvBindValidationErrorTranslatesStruct(t *testing.T) {
	validatorx.Init()
	form := bindTestForm{Name: "abcde", Code: "x"}
	err := binding.Validator.ValidateStruct(&form)
	if err == nil {
		t.Fatal("overlong name must be rejected")
	}
	assertBizMessage(t, ConvBindValidationError(form, err), 403, "名称长度不能超过4个字符")
}

// gin 对切片参数的校验错误是 binding.SliceValidationError，需逐项翻译为业务提示
func TestConvBindValidationErrorTranslatesSliceElement(t *testing.T) {
	validatorx.Init()
	forms := []bindTestForm{
		{Name: "ok", Code: "toolong"},
		{Name: "", Code: "ok"},
	}
	err := binding.Validator.ValidateStruct(forms)
	if err == nil {
		t.Fatal("invalid slice element must be rejected")
	}
	converted := ConvBindValidationError(forms, err)
	assertBizMessage(t, converted, 403, "编码长度不能超过3个字符")
	assertBizMessage(t, converted, 403, "名称不能为空")
}

func TestConvBindValidationErrorKeepsUnknownError(t *testing.T) {
	unknown := errorx.NewBiz("plain error")
	if got := ConvBindValidationError(bindTestForm{}, unknown); got != unknown {
		t.Fatalf("unknown error should be returned as-is, got %v", got)
	}
}
