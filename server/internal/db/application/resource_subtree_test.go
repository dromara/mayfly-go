package application

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/ioc"
)

// fakeDbNodeRepo 只实现 dbDbNodeProvider 用到的 SelectByCond（返回顺序即查询顺序，
// 与真实仓储一致；其余方法由嵌入的 nil 接口占位）。
type fakeDbNodeRepo struct {
	repository.Db
	dbs   []*entity.Db
	err   error
	calls int
}

func (f *fakeDbNodeRepo) SelectByCond(_ context.Context, _ any, _ ...string) ([]*entity.Db, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.dbs, nil
}

// withFakeDbRepo 用独立容器替换全局 IOC，仅注册 fake Db 仓储并在用例结束后恢复。
func withFakeDbRepo(t *testing.T, repo repository.Db) {
	t.Helper()
	old := ioc.DefaultContainer
	ioc.DefaultContainer = ioc.NewContainer()
	ioc.Register(repo)
	t.Cleanup(func() { ioc.DefaultContainer = old })
}

// TestDbDbNodeProviderGolden 金标准对照：同一实例/凭证/库夹具下，
// 实例 → 凭证 → 库 的节点顺序、Code/Name/Type 与空 children 必须与期望描述符树一致。
func TestDbDbNodeProviderGolden(t *testing.T) {
	repo := &fakeDbNodeRepo{dbs: []*entity.Db{
		{Code: "db_1", Name: "订单库", InstanceCode: "db_inst_1", AuthCertCode: "certA"},
		{Code: "db_2", Name: "user center", InstanceCode: "db_inst_1", AuthCertCode: "certA"},
		{Code: "db_3", Name: "analytics", InstanceCode: "db_inst_1", AuthCertCode: "certB"},
		// 凭证不在当前有效集合 / 凭证名为空：不挂载
		{Code: "db_orphan", Name: "orphan", InstanceCode: "db_inst_1", AuthCertCode: "missingCert"},
		{Code: "db_nocert", Name: "nocert", InstanceCode: "db_inst_1", AuthCertCode: ""},
	}}
	withFakeDbRepo(t, repo)

	certs := []*tagentity.ResourceAuthCert{
		{Code: "certA", Username: "root"},
		{Code: "certB"},
		{Code: "certC"},
	}
	r := &resentity.Resource{ResourcePublic: resentity.ResourcePublic{
		Type: consts.ResourceTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
	}}
	host := &resourceapp.TagNodeHost{Root: &resourceapp.TreeNodeDescriptor{
		Type: r.Type, Code: r.Code, Name: r.Name,
		Children: resourceapp.BuildCertNodeDescriptors(certs),
	}}
	if err := (dbDbNodeProvider{}).BuildNodes(context.Background(), r, host); err != nil {
		t.Fatalf("BuildNodes: %v", err)
	}
	want := &resourceapp.TreeNodeDescriptor{
		Type: consts.ResourceTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
		Children: []*resourceapp.TreeNodeDescriptor{
			{Type: consts.ResourceTypeAuthCert, Code: "certA", Name: "root", Children: []*resourceapp.TreeNodeDescriptor{
				{Type: consts.ResourceTypeDbName, Code: "db_1", Name: "订单库"},
				{Type: consts.ResourceTypeDbName, Code: "db_2", Name: "user center"},
			}},
			{Type: consts.ResourceTypeAuthCert, Code: "certB", Name: "certB", Children: []*resourceapp.TreeNodeDescriptor{
				{Type: consts.ResourceTypeDbName, Code: "db_3", Name: "analytics"},
			}},
			{Type: consts.ResourceTypeAuthCert, Code: "certC", Name: "certC"},
		},
	}
	if !reflect.DeepEqual(host.Root, want) {
		t.Fatalf("db tag node tree mismatch:\n got: %#v\nwant: %#v", host.Root, want)
	}
	if repo.calls != 1 {
		t.Fatalf("SelectByCond calls = %d, want 1", repo.calls)
	}
}

func TestDbDbNodeProviderPropagatesRepoError(t *testing.T) {
	sentinel := errors.New("query dbs failed")
	withFakeDbRepo(t, &fakeDbNodeRepo{err: sentinel})

	r := &resentity.Resource{ResourcePublic: resentity.ResourcePublic{
		Type: consts.ResourceTypeDbInstance, Code: "db_inst_2", Name: "inst",
	}}
	host := &resourceapp.TagNodeHost{Root: &resourceapp.TreeNodeDescriptor{
		Type: r.Type, Code: r.Code, Name: r.Name,
	}}
	err := (dbDbNodeProvider{}).BuildNodes(context.Background(), r, host)
	if !errors.Is(err, sentinel) {
		t.Fatalf("BuildNodes error = %v, want sentinel", err)
	}
}

// 注册可见性：db 资源类型必须通过 WithTagNodeProvider 声明 db.dbs@10，
// 满足能力钩子零消费守卫与启动摘要可观测要求。
func TestDbTypeRegistersTagNodeProvider(t *testing.T) {
	for _, s := range resourceapp.RegistrySummary() {
		if s.Type != consts.ResourceTypeDbInstance {
			continue
		}
		for _, h := range s.Hooks {
			if h == "tagNodes(db.dbs@10)" {
				return
			}
		}
		t.Fatalf("db type hooks = %v, want tagNodes(db.dbs@10)", s.Hooks)
	}
	t.Fatal("db resource type not registered")
}
