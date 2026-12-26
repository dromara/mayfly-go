package application

import (
	"context"
	"testing"

	"mayfly-go/internal/db/domain/entity"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/model"
)

// fakeCatalogTagTree 只实现目录展开用到的 GetAccountTags，其余方法走嵌入接口
type fakeCatalogTagTree struct {
	tagapp.TagTreeReader
	codePaths []string
	queries   []*tagentity.TagTreeQuery
}

func (f *fakeCatalogTagTree) GetAccountTags(ctx context.Context, _ uint64, query *tagentity.TagTreeQuery) tagdto.SimpleTagTrees {
	f.queries = append(f.queries, query)
	res := make(tagdto.SimpleTagTrees, 0, len(f.codePaths))
	for _, cp := range f.codePaths {
		res = append(res, &tagdto.SimpleTagTree{CodePath: cp})
	}
	return res
}

func withCatalogTagTree(t *testing.T, tree tagapp.TagTreeReader) {
	t.Helper()
	old := catalogTagTreeApp
	catalogTagTreeApp = func() tagapp.TagTreeReader { return tree }
	t.Cleanup(func() { catalogTagTreeApp = old })
}

func strPtr(s string) *string { return &s }

func TestVisibleDbAssets(t *testing.T) {
	codePaths := []string{
		"tag1/2|inst-1/5|certA/22|db1/",
		"tag1/2|inst-1/5|certA/22|db2/",
		"tag1/2|inst-1/5|certB/22|db1/",
		"tag1/2|inst-1/5|certA/22|db1/",
		"tag1/2|inst-2/5|certA/22|db9/",
		"tag1/2|inst-1/5|certA/",
		"tag1/2|inst-1/22|db3/",
	}
	codes, assets := visibleDbAssets(codePaths, "inst-1")
	if len(codes) != 2 || codes[0] != "db1" || codes[1] != "db2" {
		t.Fatalf("codes = %v, want [db1 db2]", codes)
	}
	if !assets[dbAssetKey{code: "db1", authCertCode: "certA"}] ||
		!assets[dbAssetKey{code: "db1", authCertCode: "certB"}] ||
		!assets[dbAssetKey{code: "db2", authCertCode: "certA"}] {
		t.Fatalf("missing expected visible assets: %v", assets)
	}
	if assets[dbAssetKey{code: "db2", authCertCode: "certB"}] ||
		assets[dbAssetKey{code: "db9", authCertCode: "certA"}] ||
		assets[dbAssetKey{code: "db3", authCertCode: "certA"}] {
		t.Fatalf("unexpected visible assets: %v", assets)
	}
}

type fakeCatalogDbApp struct {
	Db
	pages   [][]*entity.DbListPO
	total   int64
	queries []*entity.DbQuery
}

func (f *fakeCatalogDbApp) GetPageList(ctx context.Context, cond *entity.DbQuery, _ ...string) (*model.PageResult[*entity.DbListPO], error) {
	f.queries = append(f.queries, cond)
	list := []*entity.DbListPO{}
	if cond.PageNum >= 1 && cond.PageNum <= len(f.pages) {
		list = f.pages[cond.PageNum-1]
	}
	return &model.PageResult[*entity.DbListPO]{Total: f.total, List: list}, nil
}

func TestDbTargetProviderFiltersByInstanceAndCert(t *testing.T) {
	withCatalogTagTree(t, &fakeCatalogTagTree{codePaths: []string{
		"tag1/2|inst-1/5|certA/22|db1/",
		"tag1/2|inst-1/5|certB/22|db1/",
	}})

	dbApp := &fakeCatalogDbApp{
		total: 3,
		pages: [][]*entity.DbListPO{{
			{Code: "db1", Name: strPtr("业务库A"), AuthCertCode: "certA", GetDatabaseMode: entity.DbGetDatabaseModeAssign, Database: strPtr("orders")},
			// 同实例下未授权凭证的同名库，不得输出
			{Code: "db1", Name: strPtr("业务库B"), AuthCertCode: "certC", GetDatabaseMode: entity.DbGetDatabaseModeAssign},
			{Code: "db2", Name: strPtr("未授权库"), AuthCertCode: "certA"},
		}},
	}
	oldGet := getCatalogDbApp
	getCatalogDbApp = func() Db { return dbApp }
	t.Cleanup(func() { getCatalogDbApp = oldGet })

	provider := dbTargetProvider{}
	r := &resentity.Resource{Code: "inst-1", Name: "MySQL", Status: resentity.StatusEnable}
	targets, err := provider.ListTargets(context.Background(), r, 7)
	if err != nil {
		t.Fatalf("ListTargets failed: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("expected 1 visible target, got %d: %+v", len(targets), targets)
	}
	target := targets[0]
	if target.Id != "inst-1:db1" || target.Code != "db1" || target.Name != "业务库A" {
		t.Fatalf("unexpected target: %+v", target)
	}
	if target.Extra[catalogExtraKeyAuthCertCode] != "certA" ||
		target.Extra[catalogExtraKeyGetDatabaseMode] != "1" ||
		target.Extra[catalogExtraKeyDatabase] != "orders" {
		t.Fatalf("unexpected extra: %+v", target.Extra)
	}
	if target.Detail["databases"] != "orders" {
		t.Fatalf("unexpected detail: %+v", target.Detail)
	}
	if len(dbApp.queries) != 1 || dbApp.queries[0].InstanceCode != "inst-1" {
		t.Fatalf("unexpected db query: %+v", dbApp.queries)
	}
	if len(dbApp.queries[0].Codes) != 1 || dbApp.queries[0].Codes[0] != "db1" {
		t.Fatalf("unexpected visible db codes: %v", dbApp.queries[0].Codes)
	}
	var _ resourceapp.OperationTargetProvider = provider
}

func TestDbTargetProviderPaginatesUntilFetchedTotal(t *testing.T) {
	// 服务端实际单页返回量小于请求 pageSize 时，不得提前终止丢目标
	withCatalogTagTree(t, &fakeCatalogTagTree{codePaths: []string{
		"tag1/2|inst-1/5|certA/22|db1/",
		"tag1/2|inst-1/5|certA/22|db2/",
	}})
	dbApp := &fakeCatalogDbApp{
		total: 2,
		pages: [][]*entity.DbListPO{
			{{Code: "db1", Name: strPtr("A"), AuthCertCode: "certA"}},
			{{Code: "db2", Name: strPtr("B"), AuthCertCode: "certA"}},
		},
	}
	oldGet := getCatalogDbApp
	getCatalogDbApp = func() Db { return dbApp }
	t.Cleanup(func() { getCatalogDbApp = oldGet })

	targets, err := dbTargetProvider{}.ListTargets(context.Background(),
		&resentity.Resource{Code: "inst-1", Name: "MySQL", Status: resentity.StatusEnable}, 7)
	if err != nil {
		t.Fatalf("ListTargets failed: %v", err)
	}
	if len(targets) != 2 || len(dbApp.queries) != 2 {
		t.Fatalf("expected 2 targets across 2 pages, got targets=%d queries=%d", len(targets), len(dbApp.queries))
	}
}

func TestDbTargetProviderSkipsDisabledInstance(t *testing.T) {
	tree := &fakeCatalogTagTree{codePaths: []string{"tag1/2|inst-1/5|certA/22|db1/"}}
	withCatalogTagTree(t, tree)
	dbApp := &fakeCatalogDbApp{}
	oldGet := getCatalogDbApp
	getCatalogDbApp = func() Db { return dbApp }
	t.Cleanup(func() { getCatalogDbApp = oldGet })

	provider := dbTargetProvider{}
	cases := []*resentity.Resource{
		nil,
		{Code: "", Status: resentity.StatusEnable},
		{Code: "inst-1", Status: resentity.StatusDisable},
	}
	for _, r := range cases {
		targets, err := provider.ListTargets(context.Background(), r, 7)
		if err != nil || len(targets) != 0 {
			t.Fatalf("expected no targets for %+v, got %v err=%v", r, targets, err)
		}
	}
	if len(tree.queries) != 0 || len(dbApp.queries) != 0 {
		t.Fatalf("skipped resources must not query tag tree/db, got tag=%d db=%d", len(tree.queries), len(dbApp.queries))
	}
}
