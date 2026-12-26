package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/validatorx"

	"github.com/gin-gonic/gin"
)

func newAlertTestCtx(method, body, id string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(method, "/api/alert-rules/"+id, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Accept-Language", "zh-cn")
	c.Params = gin.Params{{Key: "id", Value: id}}
	return req.NewCtxWithGin(c)
}

func alertPanicErr(fn func()) (thrown error) {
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

func TestDeleteRejectsInvalidIdWithLocalizedMessage(t *testing.T) {
	cases := []struct {
		name string
		fn   func(*req.Ctx)
		want string
	}{
		{"rule", (&AlertRule{}).Delete, "告警规则[abc]"},
		{"silence", (&AlertSilence{}).Delete, "静默规则[abc]"},
		{"escalation", (&AlertEscalation{}).Delete, "升级策略[abc]"},
		{"inhibition", (&AlertInhibition{}).Delete, "抑制规则[abc]"},
		{"notify policy", (&AlertNotifyPolicy{}).Delete, "通知策略[abc]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rc := newAlertTestCtx(http.MethodDelete, "", "1,abc")
			thrown := alertPanicErr(func() { c.fn(rc) })
			bizErr, ok := thrown.(*errorx.BizError)
			if !ok {
				t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
			}
			if bizErr.Code() != errorx.ErrBiz.Code() {
				t.Fatalf("code = %d, want %d", bizErr.Code(), errorx.ErrBiz.Code())
			}
			msg := bizErr.Error()
			if !strings.Contains(msg, c.want) || strings.Contains(msg, "{{") {
				t.Fatalf("message = %q, want contains %q and no unrendered placeholder", msg, c.want)
			}
		})
	}
}

func TestEventAckRejectsInvalidId(t *testing.T) {
	rc := newAlertTestCtx(http.MethodPut, "", "abc")
	thrown := alertPanicErr(func() { (&AlertEvent{}).Ack(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if !strings.Contains(bizErr.Error(), "告警事件不存在") {
		t.Fatalf("unexpected message: %s", bizErr.Error())
	}
}

// 非法路径 id 在更新入口必须被拒绝，不能退化成 id=0 走新增分支
func TestUpdateRejectsInvalidIdInsteadOfCreating(t *testing.T) {
	validatorx.Init()
	rc := newAlertTestCtx(http.MethodPut, `{}`, "abc")
	thrown := alertPanicErr(func() { (&AlertRule{}).Update(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	msg := bizErr.Error()
	if !strings.Contains(msg, "告警规则[abc]") || strings.Contains(msg, "{{") {
		t.Fatalf("unexpected message: %s", msg)
	}
}
