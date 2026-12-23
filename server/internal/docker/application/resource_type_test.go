package application

import (
	"context"
	"mayfly-go/internal/docker/domain/entity"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestContainerTypeRegistered(t *testing.T) {
	def, err := resourceapp.GetTypeDef(consts.ResourceTypeContainer)
	if err != nil {
		t.Fatalf("container type not registered: %v", err)
	}
	if def.CodePrefix != "container_" {
		t.Fatalf("code prefix = %q", def.CodePrefix)
	}
	if def.Perm.Save != "resource:container:save" || def.Perm.Delete != "resource:container:del" {
		t.Fatalf("perm = %+v", def.Perm)
	}
	// 容器不用授权凭证（启停是全类型统一的公共列能力，已无能力位可断言）
	if def.Capabilities.UsesAuthCert {
		t.Fatalf("container capabilities = %+v", def.Capabilities)
	}
	if len(def.IdentityAttrs) != 1 || def.IdentityAttrs[0] != resourceapp.AttrHost {
		t.Fatalf("identity attrs = %v", def.IdentityAttrs)
	}
}

func TestContainerConnTesterSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.43")
			_, _ = w.Write([]byte("OK"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	addr := strings.Replace(srv.URL, "http://", "tcp://", 1)
	res, err := containerConnTester{}.TestConn(context.Background(), &resentity.Resource{Code: "c1", Host: addr}, nil)
	if err != nil {
		t.Fatalf("test conn: %v", err)
	}
	if res.Message != "ok" || res.DurationMs < 0 {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Details) == 0 || res.Details[0].Status != "ok" || res.Details[0].Value != addr {
		t.Fatalf("details = %+v", res.Details)
	}
}

func TestContainerConnTesterFailureReturnsDiagnostics(t *testing.T) {
	res, err := containerConnTester{}.TestConn(context.Background(), &resentity.Resource{Code: "c1", Host: "tcp://127.0.0.1:1"}, nil)
	if err != nil {
		t.Fatalf("conn failure should be reported via result, got err: %v", err)
	}
	if res.Message == "" || res.DurationMs < 0 {
		t.Fatalf("result = %+v", res)
	}
	hasError := false
	for _, d := range res.Details {
		if d.Status == "error" {
			hasError = true
		}
	}
	if !hasError {
		t.Fatalf("expected error diagnostic, details=%+v", res.Details)
	}
}

func TestContainerProjectionFromSnapshot(t *testing.T) {
	snap := &resentity.ResourceSnapshot{Type: consts.ResourceTypeContainer, Code: "c1", Host: "unix:///var/run/docker.sock"}
	proj := entity.NewContainer(snap)
	if proj.Code != "c1" || proj.Host != "unix:///var/run/docker.sock" {
		t.Fatalf("projection = %+v", proj)
	}
	if entity.NewContainer(nil) != nil {
		t.Fatal("nil snapshot must yield nil projection")
	}
}
