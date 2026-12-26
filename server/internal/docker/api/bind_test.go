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

func newDockerTestCtx(body string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/docker/containers/stop", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Accept-Language", "zh-cn")
	return req.NewCtxWithGin(c)
}

func dockerPanicErr(fn func()) (thrown error) {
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

// 容器操作表单走统一 BindJson 后，必填校验失败应返回 403 业务提示而不是原始校验器错误
func TestContainerStopRejectsInvalidBody(t *testing.T) {
	validatorx.Init()
	thrown := dockerPanicErr(func() { (&Container{}).ContainerStop(newDockerTestCtx(`{}`)) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if bizErr.Code() != 403 {
		t.Fatalf("code = %d, want 403", bizErr.Code())
	}
	if strings.Contains(bizErr.Error(), "Error:Field validation") {
		t.Fatalf("validation error leaked raw validator text: %s", bizErr.Error())
	}
}
