package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sys_application "mayfly-go/internal/sys/application"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/validatorx"

	"github.com/gin-gonic/gin"
)

func newSysResourceTestCtx(body string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/sys/resources/sort", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Accept-Language", "zh-cn")
	return req.NewCtxWithGin(c)
}

func sysPanicErr(fn func()) (thrown error) {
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

type sortResourceStub struct {
	sys_application.Resource
	got []*entity.Resource
}

func (s *sortResourceStub) Sort(_ context.Context, re *entity.Resource) error {
	s.got = append(s.got, re)
	return nil
}

func TestResourceSortAcceptsSliceAndPassesFields(t *testing.T) {
	validatorx.Init()
	stub := &sortResourceStub{}
	handler := &Resource{resourceApp: stub}
	body := `[{"id":1,"pid":10,"weight":2,"code":"a","name":"A","type":1},{"id":2,"pid":10,"weight":1,"code":"b","name":"B","type":2}]`
	rc := newSysResourceTestCtx(body)
	if err := sysPanicErr(func() { handler.Sort(rc) }); err != nil {
		t.Fatalf("valid sort rejected: %v", err)
	}
	if len(stub.got) != 2 {
		t.Fatalf("sort calls = %d, want 2", len(stub.got))
	}
	if stub.got[0].Id != 1 || stub.got[0].Pid != 10 || stub.got[0].Weight != 2 {
		t.Fatalf("first sort item = %+v", stub.got[0])
	}
	if stub.got[1].Id != 2 || stub.got[1].Pid != 10 || stub.got[1].Weight != 1 {
		t.Fatalf("second sort item = %+v", stub.got[1])
	}
}

func TestResourceSortRejectsInvalidSliceElement(t *testing.T) {
	validatorx.Init()
	handler := &Resource{}
	rc := newSysResourceTestCtx(`[{"id":1,"pid":10,"code":"a","name":"A","type":3}]`)
	thrown := sysPanicErr(func() { handler.Sort(rc) })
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
