package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mayfly-go/internal/resource/application"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"

	"github.com/gin-gonic/gin"
)

type attrPermRegistry struct {
	accountId uint64
	codes     map[string]bool
}

func (r *attrPermRegistry) SaveCodes(uint64, []string) {}

func (r *attrPermRegistry) HasCode(userId uint64, code string) bool {
	return r.accountId == userId && r.codes[code]
}

func (r *attrPermRegistry) Remove(uint64) {}

type attrDefAppStub struct {
	application.ResourceAttrDefService
	deleted []uint64
}

func (s *attrDefAppStub) Delete(_ context.Context, id uint64) error {
	s.deleted = append(s.deleted, id)
	return nil
}

func newAttrDeleteCtx(token, id string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/resource-attrs/"+id, nil)
	c.Request.Header.Set("Accept-Language", "zh-cn")
	if token != "" {
		c.Request.Header.Set("Authorization", token)
	}
	c.Params = gin.Params{{Key: "id", Value: id}}
	return req.NewCtxWithGin(c)
}

func attrPanicErr(fn func()) (thrown error) {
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

func withAttrDeletePerm(t *testing.T) string {
	t.Helper()
	const userId = uint64(91015001)
	registry := &attrPermRegistry{accountId: userId, codes: map[string]bool{"resource:attr:del": true}}
	prev := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(registry)
	t.Cleanup(func() { req.SetPermissionCodeRegistery(prev) })
	token, _, err := req.CreateToken(userId, "tester")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	return token
}

func TestResourceAttrDeletePassesParsedId(t *testing.T) {
	stub := &attrDefAppStub{}
	handler := &ResourceAttr{attrApp: stub}
	rc := newAttrDeleteCtx(withAttrDeletePerm(t), "42")
	if err := attrPanicErr(func() { handler.Delete(rc) }); err != nil {
		t.Fatalf("valid delete rejected: %v", err)
	}
	if len(stub.deleted) != 1 || stub.deleted[0] != 42 {
		t.Fatalf("deleted ids = %v, want [42]", stub.deleted)
	}
}

func TestResourceAttrDeleteRejectsInvalidId(t *testing.T) {
	for _, id := range []string{"abc", "0", "-1", ""} {
		t.Run("id="+id, func(t *testing.T) {
			stub := &attrDefAppStub{}
			handler := &ResourceAttr{attrApp: stub}
			rc := newAttrDeleteCtx(withAttrDeletePerm(t), id)
			thrown := attrPanicErr(func() { handler.Delete(rc) })
			bizErr, ok := thrown.(*errorx.BizError)
			if !ok {
				t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
			}
			if bizErr.Code() != errorx.ErrBiz.Code() {
				t.Fatalf("code = %d, want %d", bizErr.Code(), errorx.ErrBiz.Code())
			}
			if !strings.Contains(bizErr.Error(), "资源不存在") {
				t.Fatalf("unexpected message: %s", bizErr.Error())
			}
			if len(stub.deleted) != 0 {
				t.Fatalf("invalid id must not reach app, deleted = %v", stub.deleted)
			}
		})
	}
}

func TestResourceAttrDeleteRequiresPermission(t *testing.T) {
	stub := &attrDefAppStub{}
	handler := &ResourceAttr{attrApp: stub}
	rc := newAttrDeleteCtx("", "42")
	thrown := attrPanicErr(func() { handler.Delete(rc) })
	bizErr, ok := thrown.(*errorx.BizError)
	if !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
	}
	if bizErr.Code() != errorx.ErrPermission.Code() {
		t.Fatalf("code = %d, want %d", bizErr.Code(), errorx.ErrPermission.Code())
	}
	if len(stub.deleted) != 0 {
		t.Fatalf("unauthorized delete must not reach app, deleted = %v", stub.deleted)
	}
}
