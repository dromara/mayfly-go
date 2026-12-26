package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/application/dto"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/model"
	"testing"
)

func certNames(certs []*tagentity.ResourceAuthCert) []string {
	names := make([]string, 0, len(certs))
	for _, ac := range certs {
		if ac != nil {
			names = append(names, ac.Code)
		}
	}
	return names
}

// 资源 VO 的授权凭证列表必须按当前登录账号裁剪：只授权某资源下单个凭证时，
// 列表与详情都不得回显同资源其它凭证（名称与用户名）；管理员与系统内部调用保持全量。
func TestVisibleAuthCertsFilteredByAccountGrant(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 8, Name: "k-filter", Host: "10.8.0.1:9092", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{
			{Code: "certA", Username: "uA", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword},
			{Code: "certB", Username: "uB", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword},
		},
	})
	if err != nil {
		t.Fatalf("create kafka: %v", err)
	}
	if got := certNames(vo.AuthCerts); len(got) != 2 {
		t.Fatalf("create vo certs = %v, want both", got)
	}

	resourcePath := "team/8|" + vo.Code + "/"
	resourceTag := &tagdto.SimpleTagTree{Type: 8, Code: vo.Code, CodePath: resourcePath}
	certATag := &tagdto.SimpleTagTree{Type: tagentity.TagTypeAuthCert, Code: "certA", CodePath: resourcePath + "5|certA/"}
	certBTag := &tagdto.SimpleTagTree{Type: tagentity.TagTypeAuthCert, Code: "certB", CodePath: resourcePath + "5|certB/"}

	userCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9001, Username: "u9001"})
	adminCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: consts.AdminId, Username: "admin"})

	// 只授权到单凭证：列表与详情都只保留 certA
	env.tag.accountTags = tagdto.SimpleTagTrees{resourceTag, certATag}
	page, err := env.app.PageList(userCtx, 9001, &dto.QueryReq{Type: 8, PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("page list: %v", err)
	}
	if page.Total != 1 || len(page.List) != 1 {
		t.Fatalf("page total=%d len=%d, want 1/1", page.Total, len(page.List))
	}
	if got := certNames(page.List[0].AuthCerts); len(got) != 1 || got[0] != "certA" {
		t.Fatalf("page certs = %v, want [certA]", got)
	}
	q := env.tag.lastAccountTagsQuery
	if q == nil || len(q.TypePaths) != 1 || len(q.TypePaths[0].ToTagTypes()) != 2 ||
		q.TypePaths[0].ToTagTypes()[1] != tagentity.TagTypeAuthCert {
		t.Fatalf("visible cert query = %+v, want [8, authcert] chain", q)
	}
	detail, err := env.app.GetByCode(userCtx, vo.Code)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if got := certNames(detail.AuthCerts); len(got) != 1 || got[0] != "certA" {
		t.Fatalf("detail certs = %v, want [certA]", got)
	}

	// 授权整资源（含两张凭证）时两张都可见
	env.tag.accountTags = tagdto.SimpleTagTrees{resourceTag, certATag, certBTag}
	detail, err = env.app.GetByCode(userCtx, vo.Code)
	if err != nil {
		t.Fatalf("detail all granted: %v", err)
	}
	if got := certNames(detail.AuthCerts); len(got) != 2 {
		t.Fatalf("granted all certs = %v, want both", got)
	}

	// 有资源行但无任何凭证授权：凭证列表 fail-closed 为空
	env.tag.accountTags = tagdto.SimpleTagTrees{resourceTag}
	detail, err = env.app.GetByCode(userCtx, vo.Code)
	if err != nil {
		t.Fatalf("detail no cert grant: %v", err)
	}
	if len(detail.AuthCerts) != 0 {
		t.Fatalf("no cert grant must hide all certs, got %v", certNames(detail.AuthCerts))
	}

	// 管理员与无登录账号（系统内部调用）不裁剪
	env.tag.accountTags = tagdto.SimpleTagTrees{resourceTag, certATag}
	adminDetail, err := env.app.GetByCode(adminCtx, vo.Code)
	if err != nil {
		t.Fatalf("admin detail: %v", err)
	}
	if got := certNames(adminDetail.AuthCerts); len(got) != 2 {
		t.Fatalf("admin certs = %v, want both", got)
	}
	sysDetail, err := env.app.GetByCode(ctx, vo.Code)
	if err != nil {
		t.Fatalf("system detail: %v", err)
	}
	if got := certNames(sysDetail.AuthCerts); len(got) != 2 {
		t.Fatalf("system certs = %v, want both", got)
	}
}
