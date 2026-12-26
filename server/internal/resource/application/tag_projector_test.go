package application

import (
	"context"
	"testing"

	"mayfly-go/internal/resource/application/dto"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// TestReconcileResourceRebuildsSubtreeFromDBState 从属对象（凭证等）变更后，
// 宿主投影按库中现状重建整棵资源子树并保留既有挂载标签路径。
func TestReconcileResourceRebuildsSubtreeFromDBState(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 8, Name: "k1", Host: "10.0.0.1:9092", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert1", Username: "u1", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// 凭证集合变化（改名 username + 新增），既有挂载路径不在请求中，由库中现状回填
	env.certs.certs[vo.Code] = []*tagentity.ResourceAuthCert{
		{Code: "cert1", Username: "u1-new", ResourceCode: vo.Code, ResourceType: 8},
		{Code: "cert2", Username: "u2", ResourceCode: vo.Code, ResourceType: 8},
	}
	env.tag.paths[vo.Code] = []string{"tag/"}
	env.tag.saved = nil
	if err := env.app.ReconcileResource(ctx, 8, vo.Code); err != nil {
		t.Fatalf("ReconcileResource: %v", err)
	}
	if len(env.tag.saved) != 1 {
		t.Fatalf("SaveResourceTag calls = %d, want 1", len(env.tag.saved))
	}
	saved := env.tag.saved[0]
	if len(saved.ParentTagCodePaths) != 1 || saved.ParentTagCodePaths[0] != "tag/" {
		t.Fatalf("parent tag paths = %v, want [tag/]", saved.ParentTagCodePaths)
	}
	root := saved.ResourceTag
	if root.Code != vo.Code || root.Type != tagentity.TagType(8) || root.Name != "k1" || len(root.Children) != 2 {
		t.Fatalf("projected root = %#v", root)
	}
	if root.Children[0].Name != "u1-new" || root.Children[1].Code != "cert2" || root.Children[1].Name != "u2" {
		t.Fatalf("projected cert children = %#v", root.Children)
	}
}

// TestReconcileResourceMissingResourceRemovesSubtree 资源已不存在（如宿主删除后的迟到触发）：
// 期望子树为空，幂等收敛为整棵前缀删除，而不是报错或留下孤儿标签。
func TestReconcileResourceMissingResourceRemovesSubtree(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if err := env.app.ReconcileResource(ctx, 8, "kafka_missing"); err != nil {
		t.Fatalf("ReconcileResource missing: %v", err)
	}
	if len(env.tag.saved) != 1 {
		t.Fatalf("SaveResourceTag calls = %d, want 1", len(env.tag.saved))
	}
	saved := env.tag.saved[0]
	if len(saved.ParentTagCodePaths) != 0 {
		t.Fatalf("removal must pass empty parent paths, got %v", saved.ParentTagCodePaths)
	}
	if saved.ResourceTag == nil || saved.ResourceTag.Code != "kafka_missing" || saved.ResourceTag.Type != tagentity.TagType(8) {
		t.Fatalf("removal resource tag = %#v", saved.ResourceTag)
	}
}

func TestReconcileResourceRejectsMismatchAndEmptyCode(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	vo, err := env.app.Save(ctx, createReq(7, "plain", "10.0.0.1", 1))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	env.tag.saved = nil
	if err := env.app.ReconcileResource(ctx, 8, vo.Code); err == nil {
		t.Fatal("reconcile with mismatched resource type must fail")
	}
	if err := env.app.ReconcileResource(ctx, 8, ""); err == nil {
		t.Fatal("reconcile with empty code must fail")
	}
	if len(env.tag.saved) != 0 {
		t.Fatalf("rejected reconcile must not touch tag tree: %d", len(env.tag.saved))
	}
}

func TestRemoveResourceDeletesWholeSubtree(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if err := env.app.RemoveResource(ctx, 7, "test_code"); err != nil {
		t.Fatalf("RemoveResource: %v", err)
	}
	if len(env.tag.saved) != 1 {
		t.Fatalf("SaveResourceTag calls = %d, want 1", len(env.tag.saved))
	}
	saved := env.tag.saved[0]
	if len(saved.ParentTagCodePaths) != 0 {
		t.Fatalf("RemoveResource must pass empty parent paths, got %v", saved.ParentTagCodePaths)
	}
	if saved.ResourceTag == nil || saved.ResourceTag.Code != "test_code" || saved.ResourceTag.Type != tagentity.TagType(7) {
		t.Fatalf("RemoveResource tag = %#v", saved.ResourceTag)
	}
}

// TestReconcileResourceResolvesPublicRefDisplayName 公共引用凭证的标签节点显示被引用公共凭证可读名，
// 不展示内部引用编码；公共凭证改名后重投影刷新显示名。
func TestReconcileResourceResolvesPublicRefDisplayName(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.certs.publicNames = map[string]string{"pubcode": "共享用户"}

	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 8, Name: "k1", Host: "10.0.0.2:9092", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{
			Code: "ref1", Username: "pubcode", Ciphertext: "pubcode",
			CiphertextType: tagentity.AuthCertCiphertextTypePublic,
		}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	certNode := func() *tagdto.ResourceTag {
		t.Helper()
		if len(env.tag.saved) == 0 {
			t.Fatal("resource projection must call SaveResourceTag")
		}
		saved := env.tag.saved[len(env.tag.saved)-1]
		if saved.ResourceTag == nil || len(saved.ResourceTag.Children) != 1 {
			t.Fatalf("projected resource tag = %#v", saved.ResourceTag)
		}
		return saved.ResourceTag.Children[0]
	}
	if got := certNode(); got.Type != tagentity.TagTypeAuthCert || got.Code != "ref1" || got.Name != "共享用户" {
		t.Fatalf("public ref cert node = %#v, want name 共享用户", got)
	}

	// 被引用公共凭证可读名变化：重投影后节点显示名同步刷新
	env.certs.publicNames = map[string]string{"pubcode": "改名用户"}
	env.tag.paths[vo.Code] = []string{"tag/"}
	if err := env.app.ReconcileResource(ctx, 8, vo.Code); err != nil {
		t.Fatalf("ReconcileResource: %v", err)
	}
	if got := certNode(); got.Name != "改名用户" {
		t.Fatalf("reconciled cert node name = %q, want 改名用户", got.Name)
	}
}
