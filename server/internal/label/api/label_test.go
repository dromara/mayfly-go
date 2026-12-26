package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mayfly-go/internal/label/application"
	"mayfly-go/internal/label/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/validatorx"

	"github.com/gin-gonic/gin"
)

func newLabelTestCtx(method, body string, params gin.Params) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(method, "/api/labels", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Accept-Language", "zh-cn")
	c.Params = params
	return req.NewCtxWithGin(c)
}

func labelPanicErr(fn func()) (thrown error) {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(error); ok {
				thrown = err
			} else {
				thrown = errorx.NewBiz("non-error panic")
			}
		}
	}()
	fn()
	return nil
}

type captureBindingApp struct {
	application.LabelBinding
	got []*entity.LabelBinding
}

func (a *captureBindingApp) SaveBindings(_ context.Context, bindings []*entity.LabelBinding) error {
	a.got = bindings
	return nil
}

func TestSaveBindingsWhitelistsFields(t *testing.T) {
	validatorx.Init()
	app := &captureBindingApp{}
	handler := &Label{labelBindingApp: app}

	body := `[{"id":999,"labelId":7,"targetType":"resource","targetCode":"mach_1","creator":"evil"}]`
	rc := newLabelTestCtx(http.MethodPost, body, nil)
	if err := labelPanicErr(func() { handler.SaveBindings(rc) }); err != nil {
		t.Fatalf("valid bindings rejected: %v", err)
	}
	if len(app.got) != 1 {
		t.Fatalf("saved bindings = %d, want 1", len(app.got))
	}
	got := app.got[0]
	if got.Id != 0 || got.Creator != "" {
		t.Fatalf("client-supplied audit fields leaked: %+v", got)
	}
	if got.LabelId != 7 || got.TargetType != "resource" || got.TargetCode != "mach_1" {
		t.Fatalf("binding fields = %+v", got)
	}
}

func TestSaveBindingsRejectsInvalidSliceElement(t *testing.T) {
	validatorx.Init()
	handler := &Label{}
	forms := []map[string]any{
		{"labelId": 1, "targetType": "resource", "targetCode": "ok"},
		{"labelId": 2, "targetType": "resource", "targetCode": strings.Repeat("c", 65)},
	}
	raw, err := json.Marshal(forms)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	rc := newLabelTestCtx(http.MethodPost, string(raw), nil)
	thrown := labelPanicErr(func() { handler.SaveBindings(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if bizErr.Code() != 403 {
		t.Fatalf("code = %d, want 403", bizErr.Code())
	}
	if !strings.Contains(bizErr.Error(), "目标编码长度不能超过64个字符") {
		t.Fatalf("unexpected message: %s", bizErr.Error())
	}
}

func TestUpdateRejectsInvalidPathId(t *testing.T) {
	validatorx.Init()
	handler := &Label{}
	rc := newLabelTestCtx(http.MethodPut, `{"labelKey":"env","labelValue":"prod"}`, gin.Params{{Key: "id", Value: "abc"}})
	thrown := labelPanicErr(func() { handler.Update(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if bizErr.Code() != errorx.ErrBiz.Code() {
		t.Fatalf("code = %d, want %d", bizErr.Code(), errorx.ErrBiz.Code())
	}
	if !strings.Contains(bizErr.Error(), "标签") {
		t.Fatalf("unexpected message: %s", bizErr.Error())
	}
}

type captureLabelApp struct {
	application.Label
	got *entity.Label
}

func (a *captureLabelApp) SaveLabel(_ context.Context, label *entity.Label) error {
	a.got = label
	return nil
}

// 新增标签按表单白名单重建实体：客户端传入的 id / 审计字段一律忽略，extra 正常透传
func TestLabelSaveWhitelistsFields(t *testing.T) {
	validatorx.Init()
	app := &captureLabelApp{}
	handler := &Label{labelApp: app}
	body := `{"id":999,"creator":"evil","labelKey":"env","labelValue":"prod","extra":{"color":"red"}}`
	rc := newLabelTestCtx(http.MethodPost, body, nil)
	if err := labelPanicErr(func() { handler.Save(rc) }); err != nil {
		t.Fatalf("valid label save rejected: %v", err)
	}
	if app.got == nil {
		t.Fatal("SaveLabel not called")
	}
	if app.got.Id != 0 || app.got.Creator != "" {
		t.Fatalf("client-supplied fields leaked: %+v", app.got)
	}
	if app.got.LabelKey != "env" || app.got.LabelValue != "prod" || app.got.Extra["color"] != "red" {
		t.Fatalf("label fields = %+v", app.got)
	}
}

func TestFillBindingsRejectsMissingTargetType(t *testing.T) {
	validatorx.Init()
	handler := &Label{}
	rc := newLabelTestCtx(http.MethodPost, `{"targetCodes":["c1"]}`, nil)
	thrown := labelPanicErr(func() { handler.FillBindings(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if bizErr.Code() != 403 {
		t.Fatalf("code = %d, want 403", bizErr.Code())
	}
	if !strings.Contains(bizErr.Error(), "目标类型不能为空") {
		t.Fatalf("unexpected message: %s", bizErr.Error())
	}
}

func TestDeleteBindingRejectsInvalidLabelId(t *testing.T) {
	validatorx.Init()
	handler := &Label{}
	params := gin.Params{{Key: "labelId", Value: "abc"}, {Key: "targetType", Value: "resource"}, {Key: "targetCode", Value: "c1"}}
	rc := newLabelTestCtx(http.MethodDelete, "", params)
	thrown := labelPanicErr(func() { handler.DeleteBinding(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if !strings.Contains(bizErr.Error(), "标签") {
		t.Fatalf("unexpected message: %s", bizErr.Error())
	}
}
