package application

import (
	"context"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"strings"
	"testing"
)

// mongo host 列不变量：连接串不得内嵌 userinfo。存量资源保存时剥离账号口令（凭证由授权
// 凭证承载）；新建时无任何凭证却带 userinfo 必须拒绝；无 userinfo 的形态原样放行
func TestMongoNormalizerStripsUserinfo(t *testing.T) {
	n := mongoNormalizer{}
	mk := func(host string) *resentity.Resource {
		return &resentity.Resource{ResourcePublic: resentity.ResourcePublic{Host: host}}
	}

	// 修改：带 userinfo + 库中已有凭证 → 剥离后 host 不含账号口令
	nr := mk("mongodb://u%40x:p%23w@h1:27017,h2:27017/db?replicaSet=rs")
	if err := n.NormalizeSave(context.Background(), mk("mongodb://h0:27017/db"), nr, &resourceapp.SaveContext{
		AuthCerts: []*tagentity.ResourceAuthCert{{Name: "default"}},
	}); err != nil {
		t.Fatalf("strip for existing resource with certs: %v", err)
	}

	// 修改：存量匿名资源（无凭证）带 userinfo → 同样拒绝，避免静默丢弃账号口令
	anon := mk("mongodb://user:pass@h1:27017/db")
	if err := n.NormalizeSave(context.Background(), mk("mongodb://h0:27017/db"), anon, &resourceapp.SaveContext{}); err == nil {
		t.Fatal("existing resource without auth certs must not silently drop embedded credentials")
	}
	if strings.Contains(nr.Host, "@") || strings.Contains(nr.Host, "p%23w") {
		t.Fatalf("host must not contain userinfo, got %q", nr.Host)
	}
	if !strings.HasPrefix(nr.Host, "mongodb://h1:27017,h2:27017/db") {
		t.Fatalf("stripped host lost endpoints: %q", nr.Host)
	}

	// 新建：无凭证且带 userinfo → 拒绝（不自动代建凭证）
	fresh := mk("mongodb://user:pass@h1:27017/db")
	if err := n.NormalizeSave(context.Background(), nil, fresh, &resourceapp.SaveContext{}); err == nil {
		t.Fatal("create with embedded credentials and no auth certs must fail")
	}

	// 新建：请求内自带凭证 → 剥离放行
	withCert := mk("mongodb://user:pass@h1:27017/db")
	if err := n.NormalizeSave(context.Background(), nil, withCert, &resourceapp.SaveContext{
		AuthCerts: []*tagentity.ResourceAuthCert{{Name: "default"}},
	}); err != nil {
		t.Fatalf("create with auth certs: %v", err)
	}
	if strings.Contains(withCert.Host, "pass") {
		t.Fatalf("host must not contain password, got %q", withCert.Host)
	}

	// 无 userinfo：原样放行（含简易 host:port 形态与完整 URI）
	plain := mk("mongodb://h1:27017,h2:27017/?replicaSet=rs")
	if err := n.NormalizeSave(context.Background(), mk(""), plain, &resourceapp.SaveContext{}); err != nil {
		t.Fatalf("plain uri: %v", err)
	}
	if plain.Host != "mongodb://h1:27017,h2:27017/?replicaSet=rs" {
		t.Fatalf("plain uri altered: %q", plain.Host)
	}
	simple := mk("10.0.0.1:27017")
	if err := n.NormalizeSave(context.Background(), mk(""), simple, &resourceapp.SaveContext{}); err != nil {
		t.Fatalf("simple host: %v", err)
	}

	// 无 scheme 却含 @：拒绝入口而不是静默入库
	bad := mk("user:pass@h1:27017")
	if err := n.NormalizeSave(context.Background(), mk(""), bad, &resourceapp.SaveContext{}); err == nil {
		t.Fatal("scheme-less uri with @ must fail")
	}
}
