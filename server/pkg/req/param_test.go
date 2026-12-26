package req

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/i18n"
)

const testPathIdMsgId i18n.MsgId = 99001

func init() {
	i18n.AppendLangMsg(i18n.Zh_CN, map[i18n.MsgId]string{
		testPathIdMsgId: "invalid id [{{.id}}]",
	})
}

type pathParamFakeF struct {
	*fakeF
	params map[string]string
}

func (f *pathParamFakeF) PathParam(key string) string {
	return f.params[key]
}

func newPathParamTestCtx(params map[string]string) *Ctx {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept-Language", i18n.Zh_CN)
	return NewCtx(&pathParamFakeF{fakeF: &fakeF{req: r}, params: params})
}

func assertPathIDPanic(t *testing.T, fn func(), wantSubstr string) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatalf("expected panic containing %q, got none", wantSubstr)
		}
		bizErr, ok := r.(*errorx.BizError)
		if !ok {
			t.Fatalf("panic type = %T, want *errorx.BizError", r)
		}
		if bizErr.Code() != errorx.ErrBiz.Code() {
			t.Fatalf("biz code = %d, want %d", bizErr.Code(), errorx.ErrBiz.Code())
		}
		if !strings.Contains(bizErr.Error(), wantSubstr) {
			t.Fatalf("panic message = %q, want contains %q", bizErr.Error(), wantSubstr)
		}
	}()
	fn()
}

func TestPathIdParsesPositiveID(t *testing.T) {
	rc := newPathParamTestCtx(map[string]string{"id": " 42 "})
	if got := rc.PathId("id", testPathIdMsgId); got != 42 {
		t.Fatalf("PathId = %d, want 42", got)
	}
}

func TestPathIdRejectsInvalidValue(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantText string
	}{
		{"empty", "", "invalid id []"},
		{"zero", "0", "invalid id [0]"},
		{"negative", "-1", "invalid id [-1]"},
		{"non numeric", "abc", "invalid id [abc]"},
		{"decimal", "1.5", "invalid id [1.5]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rc := newPathParamTestCtx(map[string]string{"id": c.raw})
			assertPathIDPanic(t, func() {
				rc.PathId("id", testPathIdMsgId)
			}, c.wantText)
		})
	}
}

func TestPathIdsParsesDedupedInOrder(t *testing.T) {
	rc := newPathParamTestCtx(map[string]string{"ids": "3, 1, 3,2"})
	got := rc.PathIds("ids", testPathIdMsgId)
	want := []uint64{3, 1, 2}
	if len(got) != len(want) {
		t.Fatalf("PathIds = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("PathIds = %v, want %v", got, want)
		}
	}
}

func TestPathIdsRejectsInvalidSegment(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantText string
	}{
		{"empty segment", "1,,2", "invalid id []"},
		{"zero segment", "1,0,2", "invalid id [0]"},
		{"text segment", "1, abc ,2", "invalid id [abc]"},
		{"trailing comma", "1,2,", "invalid id []"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rc := newPathParamTestCtx(map[string]string{"ids": c.raw})
			assertPathIDPanic(t, func() {
				rc.PathIds("ids", testPathIdMsgId)
			}, c.wantText)
		})
	}
}
