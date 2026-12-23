package req

import (
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 动态权限必须记录在请求级 Ctx 上：同一路由的多个请求共享同一个 *Conf，
// 写 Conf 会让并发请求互相覆盖权限码并产生数据竞争。
func TestWithRequiredPermissionIsRequestScoped(t *testing.T) {
	shared := &Conf{method: "POST", path: "/api/resources"}
	a := &Ctx{Conf: shared}
	b := &Ctx{Conf: shared}

	a.WithRequiredPermission(NewPermission("resource:machine:save"))
	b.WithRequiredPermission(NewPermission("resource:db:save"))

	if got := a.permission; got == nil || got.Code != "resource:machine:save" {
		t.Fatalf("request a permission = %+v", got)
	}
	if got := b.permission; got == nil || got.Code != "resource:db:save" {
		t.Fatalf("request b permission = %+v", got)
	}
	if shared.requiredPermission != nil {
		t.Fatalf("shared route Conf must not be mutated, got %+v", shared.requiredPermission)
	}
}

type fakeF struct {
	req *http.Request
}

func (f *fakeF) GetRequest() *http.Request                      { return f.req }
func (f *fakeF) GetWriter() http.ResponseWriter                 { return httptest.NewRecorder() }
func (f *fakeF) Redirect(int, string)                           {}
func (f *fakeF) ClientIP() string                               { return "" }
func (f *fakeF) BindJSON(any) error                             { return nil }
func (f *fakeF) BindQuery(any) error                            { return nil }
func (f *fakeF) Query(string) string                            { return "" }
func (f *fakeF) PathParam(string) string                        { return "" }
func (f *fakeF) PostForm(string) string                         { return "" }
func (f *fakeF) FormFile(string) (*multipart.FileHeader, error) { return nil, nil }
func (f *fakeF) MultipartForm() (*multipart.Form, error)        { return nil, nil }
func (f *fakeF) JSONRes(int, any)                               {}

func newTestCtx() *Ctx {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	return NewCtx(&fakeF{req: r})
}

func TestPermissionHandlerPrefersRequestPermission(t *testing.T) {
	// 未带 token 时返回权限错误（业务码 501）
	rc := newTestCtx()
	if err := PermissionHandler(rc); err == nil {
		t.Fatal("missing token must fail")
	}
	// 请求级显式声明无需 token 时，优先于路由级配置直接放行
	rc.WithRequiredPermission(&Permission{NeedToken: false})
	if err := PermissionHandler(rc); err != nil {
		t.Fatalf("request-level no-token permission should bypass: %v", err)
	}
}
