package application

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/infra/persistence"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// newTagWriterTestApp 构造真实 sqlite 仓储上的 tag 树应用服务：
// SaveResourceTag 的整树对账（增/删/改名/换分组复用）、普通标签管理边界都在真实读写路径上验证。
func newTagWriterTestApp(t *testing.T) *tagTreeAppImpl {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		NamingStrategy:       gormx.MetaNamingStrategy(),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&entity.TagTree{}, &entity.TagTreeRelate{}, &entity.Team{}, &entity.TeamMember{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	oldDb := global.Db
	global.Db = db
	oldContainer := ioc.DefaultContainer
	ioc.DefaultContainer = ioc.NewContainer()
	persistence.InitIoc()
	t.Cleanup(func() {
		global.Db = oldDb
		ioc.DefaultContainer = oldContainer
	})

	relateApp := &tagTreeRelateAppImpl{}
	relateApp.Repo = ioc.Get[repository.TagTreeRelate]()
	app := &tagTreeAppImpl{tagTreeRelateApp: relateApp}
	app.Repo = ioc.Get[repository.TagTree]()
	return app
}

func allTagsByCodePath(t *testing.T, app *tagTreeAppImpl, ctx context.Context) map[string]*entity.TagTree {
	t.Helper()
	tags, err := app.GetRepo().SelectByCond(ctx, model.NewCond())
	if err != nil {
		t.Fatalf("list tags: %v", err)
	}
	out := make(map[string]*entity.TagTree, len(tags))
	for _, tag := range tags {
		out[tag.CodePath] = tag
	}
	return out
}

func mapKeysOfTags(tags map[string]*entity.TagTree) []string {
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	return keys
}

func saveResourceTag(t *testing.T, app *tagTreeAppImpl, ctx context.Context, rt *dto.ResourceTag, parents ...string) {
	t.Helper()
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{ParentTagCodePaths: parents, ResourceTag: rt}); err != nil {
		t.Fatalf("SaveResourceTag(%v): %v", parents, err)
	}
}

func insertPlainTags(t *testing.T, app *tagTreeAppImpl, ctx context.Context, codes ...string) {
	t.Helper()
	for _, code := range codes {
		tag := &entity.TagTree{Type: entity.TagTypeTag, Code: code, CodePath: code + "/", Name: code}
		if err := app.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", code, err)
		}
	}
}

func softDeletedTagPaths(t *testing.T, app *tagTreeAppImpl, ctx context.Context) []string {
	t.Helper()
	tags, err := app.GetRepo().SelectByCond(ctx,
		model.NewCond().IncludeDeleted().EqStrict(model.DeletedColumn, model.ModelDeleted).OrderByAsc("code_path"))
	if err != nil {
		t.Fatalf("list soft deleted tags: %v", err)
	}
	paths := make([]string, 0, len(tags))
	for _, tag := range tags {
		paths = append(paths, tag.CodePath)
	}
	return paths
}

func TestSaveResourceTagReconcilesWholeTree(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := context.Background()

	defaultTag := &entity.TagTree{Type: entity.TagTypeTag, Code: "default", CodePath: "default/", Name: "默认"}
	if err := app.Insert(ctx, defaultTag); err != nil {
		t.Fatalf("insert default tag: %v", err)
	}

	save := func(rt *dto.ResourceTag, parents ...string) {
		t.Helper()
		if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{ParentTagCodePaths: parents, ResourceTag: rt}); err != nil {
			t.Fatalf("SaveResourceTag: %v", err)
		}
	}

	rootPath := "default/2|db_inst_1/"
	certaPath := rootPath + "5|certa/"
	wantPaths := []string{
		"default/",
		rootPath,
		certaPath,
		certaPath + "22|db_1/",
		certaPath + "22|db_2/",
		rootPath + "5|certb/",
	}
	root := &dto.ResourceTag{
		Type: entity.TagTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
		Children: []*dto.ResourceTag{
			{Type: entity.TagTypeAuthCert, Code: "certa", Name: "root", Children: []*dto.ResourceTag{
				{Type: entity.TagTypeDb, Code: "db_1", Name: "订单库"},
				{Type: entity.TagTypeDb, Code: "db_2", Name: "用户库"},
			}},
			{Type: entity.TagTypeAuthCert, Code: "certb", Name: "certb"},
		},
	}
	save(root, "default/")
	first := allTagsByCodePath(t, app, ctx)
	if len(first) != len(wantPaths) {
		t.Fatalf("tags after first save = %d, want %d: %#v", len(first), len(wantPaths), first)
	}
	for _, p := range wantPaths {
		if first[p] == nil {
			t.Fatalf("missing tag %s after save", p)
		}
	}
	rootId := first[rootPath].Id
	certaId := first[certaPath].Id

	// 幂等：同结构同名称再次对账不重建任何节点
	save(root, "default/")
	again := allTagsByCodePath(t, app, ctx)
	if len(again) != len(first) || again[rootPath].Id != rootId || again[certaPath].Id != certaId {
		t.Fatalf("idempotent reconcile must keep node ids: before=%d after=%d", len(first), len(again))
	}

	// 改名 + 子树增删：既有 codePath 节点原地改名（id 不变），多量删除、缺量补齐
	root.Name = "主库实例-2"
	root.Children[0].Name = "admin"
	root.Children[0].Children[0].Name = "订单库-新"
	root.Children[0].Children = append(root.Children[0].Children[:1], &dto.ResourceTag{
		Type: entity.TagTypeDb, Code: "db_3", Name: "分析库",
	})
	root.Children = append(root.Children, &dto.ResourceTag{Type: entity.TagTypeAuthCert, Code: "certc", Name: "certc"})
	save(root, "default/")
	updated := allTagsByCodePath(t, app, ctx)
	if updated[rootPath] == nil || updated[rootPath].Id != rootId || updated[rootPath].Name != "主库实例-2" {
		t.Fatalf("root rename must update in place: %#v", updated[rootPath])
	}
	if updated[certaPath] == nil || updated[certaPath].Id != certaId || updated[certaPath].Name != "admin" {
		t.Fatalf("cert rename must update in place: %#v", updated[certaPath])
	}
	db1Path := certaPath + "22|db_1/"
	if updated[db1Path] == nil || updated[db1Path].Id != first[db1Path].Id || updated[db1Path].Name != "订单库-新" {
		t.Fatalf("db rename must update in place: %#v", updated[db1Path])
	}
	if updated[certaPath+"22|db_2/"] != nil {
		t.Fatalf("removed db node must be deleted: %#v", updated[certaPath+"22|db_2/"])
	}
	if updated[certaPath+"22|db_3/"] == nil {
		t.Fatal("added db node must be inserted")
	}
	if updated[rootPath+"5|certc/"] == nil {
		t.Fatal("added cert node must be inserted")
	}
	if updated["default/"] == nil || updated["default/"].Id != defaultTag.Id || updated["default/"].Name != "默认" {
		t.Fatalf("plain tag must stay untouched: %#v", updated["default/"])
	}

	// 空父路径：整棵资源子树（含全部后代）移除，普通标签保留
	// 预置团队授权与账号标签缓存：子树移除会清理关联，提交后必须失效受影响账号的缓存
	const accRemoved uint64 = 9405
	delAccountTagPaths(accRemoved)
	t.Cleanup(func() { delAccountTagPaths(accRemoved) })
	removedTeam := &entity.Team{Name: "team_removed"}
	if err := ioc.Get[repository.Team]().Insert(ctx, removedTeam); err != nil {
		t.Fatalf("insert removed team: %v", err)
	}
	if err := ioc.Get[repository.TeamMember]().Insert(ctx, &entity.TeamMember{TeamId: removedTeam.Id, AccountId: accRemoved, Username: "u_removed"}); err != nil {
		t.Fatalf("insert removed member: %v", err)
	}
	if err := app.tagTreeRelateApp.Insert(ctx, &entity.TagTreeRelate{TagId: certaId, RelateType: entity.TagRelateTypeTeam, RelateId: removedTeam.Id}); err != nil {
		t.Fatalf("insert removed relate: %v", err)
	}
	if err := saveAccountTagPaths(accRemoved, []string{certaPath}); err != nil {
		t.Fatalf("seed removed account cache: %v", err)
	}
	save(root)
	removed := allTagsByCodePath(t, app, ctx)
	if removed["default/"] == nil {
		t.Fatal("plain tag must survive resource subtree removal")
	}
	if len(removed) != 1 {
		t.Fatalf("resource subtree must be fully removed, left=%v", mapKeysOfTags(removed))
	}
	if _, ok := getAccountTagPaths(accRemoved); ok {
		t.Fatal("account tag paths cache must be invalidated after resource subtree removal")
	}
	if paths, err := app.listTagByAccountId(ctx, accRemoved); err != nil || len(paths) != 0 {
		t.Fatalf("account tag paths after removal = %v, err = %v, want empty", paths, err)
	}
}

// RelateTag 先对路径去空白/小写归一/去重再做冲突与命中校验：
// 重复路径不再误报「存在无效标签路径」，仅大小写不同的父子冲突路径也能识别。
func TestRelateTagNormalizesAndDeduplicatesPaths(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	root := &entity.TagTree{Type: entity.TagTypeTag, Code: "grp", CodePath: "grp/", Name: "组"}
	if err := app.Insert(ctx, root); err != nil {
		t.Fatalf("insert root tag: %v", err)
	}
	sub := &entity.TagTree{Type: entity.TagTypeTag, Code: "sub", CodePath: "grp/sub/", Name: "子组"}
	if err := app.Insert(ctx, sub); err != nil {
		t.Fatalf("insert sub tag: %v", err)
	}

	relateRepo := ioc.Get[repository.TagTreeRelate]()
	relate := &tagTreeRelateAppImpl{tagTreeApp: app}
	relate.Repo = relateRepo
	if err := relate.RelateTag(ctx, entity.TagRelateTypeTeam, 88, " GRP/ ", "grp/"); err != nil {
		t.Fatalf("RelateTag normalized: %v", err)
	}
	rows, err := relateRepo.SelectByCond(ctx, &entity.TagTreeRelate{RelateType: entity.TagRelateTypeTeam, RelateId: 88})
	if err != nil || len(rows) != 1 || rows[0].TagId != root.Id {
		t.Fatalf("relates = %v err=%v, want one root relate", rows, err)
	}
	if err := relate.RelateTag(ctx, entity.TagRelateTypeTeam, 88, " GRP/ ", "grp/SUB/"); err == nil || !strings.Contains(err.Error(), "冲突") {
		t.Fatalf("conflicting normalized paths err = %v, want conflict", err)
	}
}

func TestTagTreeManagementProtectsResourceNodes(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: consts.AdminId, Username: "admin"})

	defaultTag := &entity.TagTree{Type: entity.TagTypeTag, Code: "default", CodePath: "default/", Name: "默认"}
	if err := app.Insert(ctx, defaultTag); err != nil {
		t.Fatalf("insert default tag: %v", err)
	}
	root := &dto.ResourceTag{Type: entity.TagTypeMachine, Code: "machine_1", Name: "主机"}
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{ParentTagCodePaths: []string{"default/"}, ResourceTag: root}); err != nil {
		t.Fatalf("SaveResourceTag: %v", err)
	}
	nodes := allTagsByCodePath(t, app, ctx)
	resourcePath := "default/1|machine_1/"
	resourceNode := nodes[resourcePath]
	if resourceNode == nil {
		t.Fatalf("resource node missing: %v", mapKeysOfTags(nodes))
	}

	// 普通标签不得挂到资源节点下（否则会被整树对账当作多量删除）
	if err := app.SaveTag(ctx, resourceNode.CodePath, &entity.TagTree{Name: "子标签"}); err == nil || !strings.Contains(err.Error(), "资源标签") {
		t.Fatalf("creating tag under resource node err = %v, want protected error", err)
	}
	// 资源节点不得经标签管理编辑
	if err := app.SaveTag(ctx, "", &entity.TagTree{Id: resourceNode.Id, Name: "篡改"}); err == nil || !strings.Contains(err.Error(), "资源标签") {
		t.Fatalf("editing resource node err = %v, want protected error", err)
	}
	// 资源节点不得经标签管理删除
	if err := app.Delete(ctx, resourceNode.Id); err == nil || !strings.Contains(err.Error(), "资源标签") {
		t.Fatalf("deleting resource node err = %v, want protected error", err)
	}
	if after := allTagsByCodePath(t, app, ctx); after[resourcePath] == nil || after[resourcePath].Name != "主机" {
		t.Fatalf("resource node must stay untouched: %#v", after[resourcePath])
	}

	// 普通标签仍可正常新建 / 改名 / 删除
	sub := &entity.TagTree{Name: "普通子标签"}
	if err := app.SaveTag(ctx, defaultTag.CodePath, sub); err != nil {
		t.Fatalf("create plain tag: %v", err)
	}
	if sub.Id == 0 || sub.CodePath == "" || sub.Type != entity.TagTypeTag {
		t.Fatalf("created plain tag = %#v", sub)
	}
	subPath := sub.CodePath
	if err := app.SaveTag(ctx, "", &entity.TagTree{Id: sub.Id, Name: "普通子标签-改名"}); err != nil {
		t.Fatalf("rename plain tag: %v", err)
	}
	if got := allTagsByCodePath(t, app, ctx)[subPath]; got == nil || got.Name != "普通子标签-改名" {
		t.Fatalf("renamed plain tag = %#v", got)
	}
	if err := app.Delete(ctx, sub.Id); err != nil {
		t.Fatalf("delete plain tag: %v", err)
	}
	if allTagsByCodePath(t, app, ctx)[subPath] != nil {
		t.Fatal("plain tag must be deleted")
	}
}

// TestSaveResourceTagMoveReusesSubtreeRows 换分组只改子树前缀：
// 既有节点行 id 保持不变、仅被删子节点产生软删行，迁移节点保留旧关联并失效路径缓存。
func TestSaveResourceTagMoveReusesSubtreeRows(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	insertPlainTags(t, app, ctx, "default", "other")
	t.Cleanup(func() {
		for _, code := range []string{"db_inst_1", "certa", "certb", "db_1", "db_2", "db_3"} {
			delResourceTagPaths(int8(entity.TagTypeDbInstance), code)
			delResourceTagPaths(int8(entity.TagTypeAuthCert), code)
			delResourceTagPaths(int8(entity.TagTypeDb), code)
		}
	})

	root := &dto.ResourceTag{
		Type: entity.TagTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
		Children: []*dto.ResourceTag{
			{Type: entity.TagTypeAuthCert, Code: "certa", Name: "root", Children: []*dto.ResourceTag{
				{Type: entity.TagTypeDb, Code: "db_1", Name: "订单库"},
				{Type: entity.TagTypeDb, Code: "db_2", Name: "用户库"},
			}},
			{Type: entity.TagTypeAuthCert, Code: "certb", Name: "certb"},
		},
	}
	saveResourceTag(t, app, ctx, root, "default/")

	oldRootPath := "default/2|db_inst_1/"
	reusedSuffixes := []string{"", "5|certa/", "5|certa/22|db_1/", "5|certb/"}
	before := allTagsByCodePath(t, app, ctx)
	oldIds := make(map[string]uint64, len(reusedSuffixes))
	for _, suffix := range reusedSuffixes {
		tag := before[oldRootPath+suffix]
		if tag == nil {
			t.Fatalf("missing old tag %s", oldRootPath+suffix)
		}
		oldIds[suffix] = tag.Id
	}

	// 预热资源标签路径短缓存，并给迁移节点（根/凭证）与待删节点预置团队授权/标签关联
	if _, err := app.ListTagPathByTypeAndCode(ctx, int8(entity.TagTypeDbInstance), "db_inst_1"); err != nil {
		t.Fatalf("prime resource tag path cache: %v", err)
	}
	deletedNode := before[oldRootPath+"5|certa/22|db_2/"]
	if deletedNode == nil {
		t.Fatalf("missing old node to be deleted: %s", oldRootPath+"5|certa/22|db_2/")
	}
	const (
		accMoved     uint64 = 9401
		accMovedCert uint64 = 9402
		accDeleted   uint64 = 9403
		accUnrelated uint64 = 9404
	)
	for _, accountId := range []uint64{accMoved, accMovedCert, accDeleted, accUnrelated} {
		accountId := accountId
		delAccountTagPaths(accountId)
		t.Cleanup(func() { delAccountTagPaths(accountId) })
	}
	teamRepo := ioc.Get[repository.Team]()
	memberRepo := ioc.Get[repository.TeamMember]()
	createTeamWithMember := func(name string, accountId uint64) uint64 {
		t.Helper()
		team := &entity.Team{Name: name}
		if err := teamRepo.Insert(ctx, team); err != nil {
			t.Fatalf("insert team %s: %v", name, err)
		}
		if err := memberRepo.Insert(ctx, &entity.TeamMember{TeamId: team.Id, AccountId: accountId, Username: name}); err != nil {
			t.Fatalf("insert member %s: %v", name, err)
		}
		return team.Id
	}
	movedRelates := map[uint64]uint64{
		oldIds[""]:         createTeamWithMember("team_moved", accMoved),
		oldIds["5|certa/"]: createTeamWithMember("team_moved_cert", accMovedCert),
	}
	for tagId, relateId := range movedRelates {
		relate := &entity.TagTreeRelate{TagId: tagId, RelateType: entity.TagRelateTypeTeam, RelateId: relateId}
		if err := app.tagTreeRelateApp.Insert(ctx, relate); err != nil {
			t.Fatalf("insert relate: %v", err)
		}
	}
	deletedTeamId := createTeamWithMember("team_deleted", accDeleted)
	if err := app.tagTreeRelateApp.Insert(ctx, &entity.TagTreeRelate{TagId: deletedNode.Id, RelateType: entity.TagRelateTypeTeam, RelateId: deletedTeamId}); err != nil {
		t.Fatalf("insert deleted-node relate: %v", err)
	}
	// 预置账号标签路径缓存：迁移/删除提交后必须失效受影响账号，无关账号缓存保持不变
	for accountId, cachedPath := range map[uint64]string{
		accMoved:     oldRootPath,
		accMovedCert: oldRootPath + "5|certa/",
		accDeleted:   oldRootPath + "5|certa/22|db_2/",
		accUnrelated: "other/",
	} {
		if err := saveAccountTagPaths(accountId, []string{cachedPath}); err != nil {
			t.Fatalf("seed account %d cache: %v", accountId, err)
		}
	}

	// 换到 other/ 分组，同时改名 + 增删子节点：同后缀节点复用旧行，新后缀新增，旧独有节点删除
	movedRoot := &dto.ResourceTag{
		Type: entity.TagTypeDbInstance, Code: "db_inst_1", Name: "主库实例-新",
		Children: []*dto.ResourceTag{
			{Type: entity.TagTypeAuthCert, Code: "certa", Name: "root", Children: []*dto.ResourceTag{
				{Type: entity.TagTypeDb, Code: "db_1", Name: "订单库"},
				{Type: entity.TagTypeDb, Code: "db_3", Name: "分析库"},
			}},
			{Type: entity.TagTypeAuthCert, Code: "certb", Name: "certb"},
		},
	}
	saveResourceTag(t, app, ctx, movedRoot, "other/")

	newRootPath := "other/2|db_inst_1/"
	after := allTagsByCodePath(t, app, ctx)
	for _, suffix := range []string{"", "5|certa/", "5|certa/22|db_1/", "5|certa/22|db_2/", "5|certb/"} {
		if after[oldRootPath+suffix] != nil {
			t.Fatalf("old path %s must disappear after move", oldRootPath+suffix)
		}
	}
	for _, suffix := range reusedSuffixes {
		got := after[newRootPath+suffix]
		if got == nil {
			t.Fatalf("missing moved tag %s", newRootPath+suffix)
		}
		if got.Id != oldIds[suffix] {
			t.Fatalf("moved tag %s id = %d, want reused %d", newRootPath+suffix, got.Id, oldIds[suffix])
		}
	}
	if got := after[newRootPath]; got.Name != "主库实例-新" {
		t.Fatalf("moved root name = %q, want 主库实例-新", got.Name)
	}
	if after[newRootPath+"5|certa/22|db_3/"] == nil {
		t.Fatalf("added db_3 node missing: %v", mapKeysOfTags(after))
	}
	softDeleted := softDeletedTagPaths(t, app, ctx)
	wantDeleted := oldRootPath + "5|certa/22|db_2/"
	if len(softDeleted) != 1 || softDeleted[0] != wantDeleted {
		t.Fatalf("soft deleted tags = %v, want only [%s]", softDeleted, wantDeleted)
	}
	// 迁移节点复用旧行 id，原有关联继续有效；被删除节点的关联随节点清理
	relates, err := app.tagTreeRelateApp.ListByCond(ctx, model.NewCond().Eq("relate_type", entity.TagRelateTypeTeam))
	if err != nil {
		t.Fatalf("list relates: %v", err)
	}
	if len(relates) != len(movedRelates) {
		t.Fatalf("moved nodes must keep relates and deleted node relate must be cleaned, got=%d want=%d", len(relates), len(movedRelates))
	}
	gotRelates := make(map[uint64]uint64, len(relates))
	for _, relate := range relates {
		gotRelates[relate.TagId] = relate.RelateId
	}
	for tagId, wantRelateId := range movedRelates {
		if gotRelates[tagId] != wantRelateId {
			t.Fatalf("moved node %d relate = %d, want %d", tagId, gotRelates[tagId], wantRelateId)
		}
	}
	if _, ok := gotRelates[deletedNode.Id]; ok {
		t.Fatalf("deleted node %d relate must be cleaned", deletedNode.Id)
	}
	// 迁移/删除节点的团队关联影响账号授权路径：相关账号缓存提交后失效，重新读取得到新路径/空路径
	if _, ok := getAccountTagPaths(accMoved); ok {
		t.Fatal("moved-root account cache must be invalidated")
	}
	if got, err := app.listTagByAccountId(ctx, accMoved); err != nil || !reflect.DeepEqual(got, []string{newRootPath}) {
		t.Fatalf("moved-root account paths = %v, err = %v, want [%s]", got, err, newRootPath)
	}
	if _, ok := getAccountTagPaths(accMovedCert); ok {
		t.Fatal("moved-cert account cache must be invalidated")
	}
	if got, err := app.listTagByAccountId(ctx, accMovedCert); err != nil || !reflect.DeepEqual(got, []string{newRootPath + "5|certa/"}) {
		t.Fatalf("moved-cert account paths = %v, err = %v, want [%s]", got, err, newRootPath+"5|certa/")
	}
	if _, ok := getAccountTagPaths(accDeleted); ok {
		t.Fatal("deleted-node account cache must be invalidated")
	}
	if got, err := app.listTagByAccountId(ctx, accDeleted); err != nil || len(got) != 0 {
		t.Fatalf("deleted-node account paths = %v, err = %v, want empty", got, err)
	}
	if cached, ok := getAccountTagPaths(accUnrelated); !ok || !reflect.DeepEqual(cached, []string{"other/"}) {
		t.Fatalf("unrelated account cache must stay untouched, got=%v ok=%v", cached, ok)
	}
	// 路径短缓存已失效，读回的是新路径
	paths, err := app.ListTagPathByTypeAndCode(ctx, int8(entity.TagTypeDbInstance), "db_inst_1")
	if err != nil {
		t.Fatalf("list tag paths after move: %v", err)
	}
	if len(paths) != 1 || paths[0] != newRootPath {
		t.Fatalf("resource tag paths after move = %v, want [%s]", paths, newRootPath)
	}
}

// TestSaveResourceTagMultiParentMoveAndRetainedBranch 多父标签挂载下，保留分支节点不动，
// 仅迁移分支按相对路径复用旧行；纯移动不产生软删行。
func TestSaveResourceTagMultiParentMoveAndRetainedBranch(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	insertPlainTags(t, app, ctx, "default", "other", "third")
	t.Cleanup(func() {
		for _, code := range []string{"mc_1", "cert_1"} {
			delResourceTagPaths(int8(entity.TagTypeMachine), code)
			delResourceTagPaths(int8(entity.TagTypeAuthCert), code)
		}
	})

	root := func() *dto.ResourceTag {
		return &dto.ResourceTag{
			Type: entity.TagTypeMachine, Code: "mc_1", Name: "机器",
			Children: []*dto.ResourceTag{{Type: entity.TagTypeAuthCert, Code: "cert_1", Name: "root"}},
		}
	}
	saveResourceTag(t, app, ctx, root(), "default/", "other/")

	before := allTagsByCodePath(t, app, ctx)
	defaultRoot := before["default/1|mc_1/"]
	otherRoot := before["other/1|mc_1/"]
	defaultCert := before["default/1|mc_1/5|cert_1/"]
	otherCert := before["other/1|mc_1/5|cert_1/"]
	if defaultRoot == nil || otherRoot == nil || defaultCert == nil || otherCert == nil {
		t.Fatalf("multi-parent subtrees missing: %v", mapKeysOfTags(before))
	}

	// other/ → third/：default 保留分支不动，other 分支按相对路径复用行迁移到 third
	saveResourceTag(t, app, ctx, root(), "default/", "third/")
	afterMove := allTagsByCodePath(t, app, ctx)
	if got := afterMove["default/1|mc_1/"]; got == nil || got.Id != defaultRoot.Id {
		t.Fatalf("retained default root must keep id: %#v", got)
	}
	if got := afterMove["default/1|mc_1/5|cert_1/"]; got == nil || got.Id != defaultCert.Id {
		t.Fatalf("retained default cert must keep id: %#v", got)
	}
	if afterMove["other/1|mc_1/"] != nil || afterMove["other/1|mc_1/5|cert_1/"] != nil {
		t.Fatalf("old other branch must disappear: %v", mapKeysOfTags(afterMove))
	}
	if got := afterMove["third/1|mc_1/"]; got == nil || got.Id != otherRoot.Id {
		t.Fatalf("moved third root must reuse other root id: %#v", got)
	}
	if got := afterMove["third/1|mc_1/5|cert_1/"]; got == nil || got.Id != otherCert.Id {
		t.Fatalf("moved third cert must reuse other cert id: %#v", got)
	}
	if deleted := softDeletedTagPaths(t, app, ctx); len(deleted) != 0 {
		t.Fatalf("pure move must not soft delete any row: %v", deleted)
	}

	// default/ → other/，保留 third/：default 分支复用行迁到 other，third 保留分支不动
	saveResourceTag(t, app, ctx, root(), "other/", "third/")
	afterSwap := allTagsByCodePath(t, app, ctx)
	if got := afterSwap["other/1|mc_1/"]; got == nil || got.Id != defaultRoot.Id {
		t.Fatalf("moved other root must reuse default root id: %#v", got)
	}
	if got := afterSwap["other/1|mc_1/5|cert_1/"]; got == nil || got.Id != defaultCert.Id {
		t.Fatalf("moved other cert must reuse default cert id: %#v", got)
	}
	if got := afterSwap["third/1|mc_1/"]; got == nil || got.Id != otherRoot.Id {
		t.Fatalf("retained third root must keep id: %#v", got)
	}
	if got := afterSwap["third/1|mc_1/5|cert_1/"]; got == nil || got.Id != otherCert.Id {
		t.Fatalf("retained third cert must keep id: %#v", got)
	}
	if deleted := softDeletedTagPaths(t, app, ctx); len(deleted) != 0 {
		t.Fatalf("move between parents must not soft delete any row: %v", deleted)
	}
}

// TestSaveResourceTagExtraBranchAddAndDrop 父标签数量变化：多出的新分支整体插入，
// 多出的旧分支整体软删，配对分支仍按相对路径复用旧行。
func TestSaveResourceTagExtraBranchAddAndDrop(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	insertPlainTags(t, app, ctx, "default", "other", "third")
	t.Cleanup(func() {
		for _, code := range []string{"mc_1", "cert_1"} {
			delResourceTagPaths(int8(entity.TagTypeMachine), code)
			delResourceTagPaths(int8(entity.TagTypeAuthCert), code)
		}
	})

	root := func() *dto.ResourceTag {
		return &dto.ResourceTag{
			Type: entity.TagTypeMachine, Code: "mc_1", Name: "机器",
			Children: []*dto.ResourceTag{{Type: entity.TagTypeAuthCert, Code: "cert_1", Name: "root"}},
		}
	}
	saveResourceTag(t, app, ctx, root(), "default/")
	before := allTagsByCodePath(t, app, ctx)
	defaultRoot := before["default/1|mc_1/"]
	defaultCert := before["default/1|mc_1/5|cert_1/"]

	// default/ → other/ + third/：旧分支配排序第一的新根（other）复用行，多出的 third 分支新增
	saveResourceTag(t, app, ctx, root(), "other/", "third/")
	afterAdd := allTagsByCodePath(t, app, ctx)
	if got := afterAdd["other/1|mc_1/"]; got == nil || got.Id != defaultRoot.Id {
		t.Fatalf("paired new root must reuse old id: %#v", got)
	}
	if got := afterAdd["other/1|mc_1/5|cert_1/"]; got == nil || got.Id != defaultCert.Id {
		t.Fatalf("paired new cert must reuse old id: %#v", got)
	}
	extraRoot := afterAdd["third/1|mc_1/"]
	extraCert := afterAdd["third/1|mc_1/5|cert_1/"]
	if extraRoot == nil || extraCert == nil {
		t.Fatalf("extra branch nodes missing: %v", mapKeysOfTags(afterAdd))
	}
	if extraRoot.Id == defaultRoot.Id || extraCert.Id == defaultCert.Id {
		t.Fatalf("extra branch must be inserted as new rows: %#v", extraRoot)
	}
	if deleted := softDeletedTagPaths(t, app, ctx); len(deleted) != 0 {
		t.Fatalf("pairing move and adding branch must not soft delete rows: %v", deleted)
	}

	// 仅保留 third/：多出的 other 分支（配对复用行）整体软删，third 保留分支不动
	saveResourceTag(t, app, ctx, root(), "third/")
	afterDrop := allTagsByCodePath(t, app, ctx)
	if afterDrop["other/1|mc_1/"] != nil || afterDrop["other/1|mc_1/5|cert_1/"] != nil {
		t.Fatalf("dropped branch must disappear: %v", mapKeysOfTags(afterDrop))
	}
	if got := afterDrop["third/1|mc_1/"]; got == nil || got.Id != extraRoot.Id {
		t.Fatalf("retained third root must keep id: %#v", got)
	}
	if got := afterDrop["third/1|mc_1/5|cert_1/"]; got == nil || got.Id != extraCert.Id {
		t.Fatalf("retained third cert must keep id: %#v", got)
	}
	softDeleted := softDeletedTagPaths(t, app, ctx)
	wantDeleted := []string{"other/1|mc_1/", "other/1|mc_1/5|cert_1/"}
	if len(softDeleted) != 2 || softDeleted[0] != wantDeleted[0] || softDeleted[1] != wantDeleted[1] {
		t.Fatalf("soft deleted tags = %v, want dropped branch %v", softDeleted, wantDeleted)
	}
}

// TestSaveResourceTagRejectsNonTagParent 资源根只能挂在普通标签下：父路径指向资源节点等投影节点时
// 必须 fail-closed 拒绝，且不能落出任何新节点。
func TestSaveResourceTagRejectsNonTagParent(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	insertPlainTags(t, app, ctx, "default")
	t.Cleanup(func() {
		delResourceTagPaths(int8(entity.TagTypeRedis), "redis_1")
		delResourceTagPaths(int8(entity.TagTypeRedis), "redis_2")
	})

	saveResourceTag(t, app, ctx, &dto.ResourceTag{Type: entity.TagTypeRedis, Code: "redis_1", Name: "redis-1"}, "default/")
	before := allTagsByCodePath(t, app, ctx)

	err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"default/3|redis_1/"},
		ResourceTag:        &dto.ResourceTag{Type: entity.TagTypeRedis, Code: "redis_2", Name: "redis-2"},
	})
	if err == nil {
		t.Fatal("expected error when attaching resource under a resource node")
	}
	after := allTagsByCodePath(t, app, ctx)
	if len(after) != len(before) || after["default/3|redis_1/3|redis_2/"] != nil {
		t.Fatalf("rejected save must not create nodes: before=%v after=%v", mapKeysOfTags(before), mapKeysOfTags(after))
	}
}

// TestToTagsSupportsMultiLevel 资源标签树不设固定层级：toTags 递归展开任意层资源节点，
// 每层 codePath 按 type|code/ 协议逐层追加。
func TestToTagsSupportsMultiLevel(t *testing.T) {
	resourceTag := &dto.ResourceTag{
		Type: entity.TagTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
		Children: []*dto.ResourceTag{{
			Type: entity.TagTypeAuthCert, Code: "certa", Name: "root",
			Children: []*dto.ResourceTag{{
				Type: entity.TagTypeDb, Code: "db_1", Name: "订单库",
				Children: []*dto.ResourceTag{{
					Type: entity.TagTypeMachine, Code: "tbl_1", Name: "订单表",
					Children: []*dto.ResourceTag{{
						Type: entity.TagTypeMachine, Code: "col_1", Name: "金额列",
					}},
				}},
			}},
		}},
	}
	gotPaths := make([]string, 0)
	for _, tag := range (&tagTreeAppImpl{}).toTags([]*entity.TagTree{{CodePath: "default/"}}, resourceTag) {
		gotPaths = append(gotPaths, tag.CodePath)
	}
	wantPaths := []string{
		"default/2|db_inst_1/",
		"default/2|db_inst_1/5|certa/",
		"default/2|db_inst_1/5|certa/22|db_1/",
		"default/2|db_inst_1/5|certa/22|db_1/1|tbl_1/",
		"default/2|db_inst_1/5|certa/22|db_1/1|tbl_1/1|col_1/",
	}
	if !reflect.DeepEqual(gotPaths, wantPaths) {
		t.Fatalf("multi-level codePaths = %v, want %v", gotPaths, wantPaths)
	}
}

// TestToTagsMatchesDbTagTreeFixture 投影层输出的 ResourceTag 树经 toTags 展开后，
// 与现有 db 标签树夹具（实例 → 凭证 → 库）的 codePath 集合逐项一致：
// SaveResourceTag 的 codePath 集合 diff 增删必须为空（不会误删/重建授权节点）。
func TestToTagsMatchesDbTagTreeFixture(t *testing.T) {
	wantCodePaths := []string{
		"default/2|db_inst_1/",
		"default/2|db_inst_1/5|certa/",
		"default/2|db_inst_1/5|certa/22|db_1/",
		"default/2|db_inst_1/5|certa/22|db_2/",
		"default/2|db_inst_1/5|certb/",
		"default/2|db_inst_1/5|certb/22|db_3/",
		"default/2|db_inst_1/5|certc/",
	}
	resourceTag := &dto.ResourceTag{
		Type: entity.TagTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
		Children: []*dto.ResourceTag{
			{Type: entity.TagTypeAuthCert, Code: "certa", Name: "root", Children: []*dto.ResourceTag{
				{Type: entity.TagTypeDb, Code: "db_1", Name: "订单库"},
				{Type: entity.TagTypeDb, Code: "db_2", Name: "user center"},
			}},
			{Type: entity.TagTypeAuthCert, Code: "certb", Name: "certb", Children: []*dto.ResourceTag{
				{Type: entity.TagTypeDb, Code: "db_3", Name: "analytics"},
			}},
			{Type: entity.TagTypeAuthCert, Code: "certc", Name: "certc"},
		},
	}
	parentTags := []*entity.TagTree{{CodePath: "default/"}}
	tags := (&tagTreeAppImpl{}).toTags(parentTags, resourceTag)
	gotPaths := make([]string, 0, len(tags))
	for _, tag := range tags {
		gotPaths = append(gotPaths, tag.CodePath)
	}
	added, deleted, _ := collx.ArrayCompare(gotPaths, wantCodePaths)
	if len(added) != 0 || len(deleted) != 0 {
		t.Fatalf("SaveResourceTag diff must be empty: added=%v deleted=%v", added, deleted)
	}

	// 名称口径：根名、凭证显示名优先用户名、库名
	wantNames := map[string]string{
		"default/2|db_inst_1/":                 "主库实例",
		"default/2|db_inst_1/5|certa/":         "root",
		"default/2|db_inst_1/5|certa/22|db_1/": "订单库",
		"default/2|db_inst_1/5|certb/":         "certb",
		"default/2|db_inst_1/5|certc/":         "certc",
	}
	for _, tag := range tags {
		if want, ok := wantNames[tag.CodePath]; ok && tag.Name != want {
			t.Errorf("name at %s = %q, want %q", tag.CodePath, tag.Name, want)
		}
	}
}

// TestListVisibleByQueryScoped /tag-trees/query 对外查询必须按账号标签可见性收敛：
// 普通账号只能看到授权路径链上的节点（自身/祖先/后代），兄弟凭证/库/根标签不可见；
// 管理员与无登录账号(系统内部调用)不裁剪。
func TestListVisibleByQueryScoped(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	seed := []*entity.TagTree{
		{Type: entity.TagTypeTag, Code: "roota", CodePath: "roota/", Name: "根A"},
		{Type: entity.TagTypeTag, Code: "suba", CodePath: "roota/suba/", Name: "子标签A"},
		{Type: entity.TagTypeDbInstance, Code: "inst1", CodePath: "roota/2|inst1/", Name: "实例1"},
		{Type: entity.TagTypeAuthCert, Code: "c1", CodePath: "roota/2|inst1/5|c1/", Name: "u1"},
		{Type: entity.TagTypeDb, Code: "db1", CodePath: "roota/2|inst1/5|c1/22|db1/", Name: "库1"},
		{Type: entity.TagTypeAuthCert, Code: "c2", CodePath: "roota/2|inst1/5|c2/", Name: "u2"},
		{Type: entity.TagTypeDb, Code: "db2", CodePath: "roota/2|inst1/5|c2/22|db2/", Name: "库2"},
		{Type: entity.TagTypeTag, Code: "rootb", CodePath: "rootb/", Name: "根B"},
	}
	for _, tag := range seed {
		if err := app.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", tag.CodePath, err)
		}
	}

	const accId uint64 = 9311
	const emptyAccId uint64 = 9312
	t.Cleanup(func() {
		delAccountTagPaths(accId)
		delAccountTagPaths(emptyAccId)
	})
	if err := saveAccountTagPaths(accId, []string{"roota/2|inst1/5|c1/22|db1/"}); err != nil {
		t.Fatalf("seed account cache: %v", err)
	}
	if err := saveAccountTagPaths(emptyAccId, []string{}); err != nil {
		t.Fatalf("seed empty account cache: %v", err)
	}
	userCtx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accId, Username: "u"})
	emptyCtx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: emptyAccId, Username: "u0"})

	queryPaths := func(c context.Context, cond *entity.TagTreeQuery) []string {
		t.Helper()
		list, err := app.ListVisibleByQuery(c, cond)
		if err != nil {
			t.Fatalf("ListVisibleByQuery: %v", err)
		}
		paths := make([]string, 0, len(list))
		for _, tag := range list {
			paths = append(paths, tag.CodePath)
		}
		sort.Strings(paths)
		return paths
	}

	wantVisible := []string{
		"roota/",
		"roota/2|inst1/",
		"roota/2|inst1/5|c1/",
		"roota/2|inst1/5|c1/22|db1/",
	}
	if got := queryPaths(userCtx, &entity.TagTreeQuery{}); len(got) != len(wantVisible) {
		t.Fatalf("user visible paths = %v, want %v", got, wantVisible)
	} else {
		for i := range wantVisible {
			if got[i] != wantVisible[i] {
				t.Fatalf("user visible paths = %v, want %v", got, wantVisible)
			}
		}
	}
	if got := queryPaths(userCtx, &entity.TagTreeQuery{Codes: []string{"c2"}}); len(got) != 0 {
		t.Fatalf("user query sibling cert = %v, want empty", got)
	}
	if got := queryPaths(userCtx, &entity.TagTreeQuery{CodePaths: []string{"roota/2|inst1/5|c2/22|db2/"}}); len(got) != 0 {
		t.Fatalf("user query sibling db by path = %v, want empty", got)
	}
	if got := queryPaths(userCtx, &entity.TagTreeQuery{Codes: []string{"db1", "c2", "rootb"}}); len(got) != 1 || got[0] != "roota/2|inst1/5|c1/22|db1/" {
		t.Fatalf("user query mixed codes = %v, want only granted db1", got)
	}

	if got := queryPaths(emptyCtx, &entity.TagTreeQuery{}); len(got) != 0 {
		t.Fatalf("account without grants = %v, want empty", got)
	}
	// 管理员与无登录系统调用不裁剪
	if got := queryPaths(ctx, &entity.TagTreeQuery{}); len(got) != len(seed) {
		t.Fatalf("admin paths = %d, want %d", len(got), len(seed))
	}
	if got := queryPaths(context.Background(), &entity.TagTreeQuery{}); len(got) != len(seed) {
		t.Fatalf("system paths = %d, want %d", len(got), len(seed))
	}
}

// TestListVisibleByQueryCaseInsensitive 写入钩子把 code 与 codePath 归一为小写；
// 账号授权路径大小写与标签行不同依旧能命中，保持原大小写不敏感匹配语义。
func TestListVisibleByQueryCaseInsensitive(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()
	mixed := &entity.TagTree{Type: entity.TagTypeTag, Code: "RootMix", CodePath: "RootMix/", Name: "混合大小写"}
	if err := app.Insert(ctx, mixed); err != nil {
		t.Fatalf("insert mixed tag: %v", err)
	}
	child := &entity.TagTree{Type: entity.TagTypeTag, Code: "Child", CodePath: "RootMix/Child/", Name: "子"}
	if err := app.Insert(ctx, child); err != nil {
		t.Fatalf("insert child tag: %v", err)
	}
	if mixed.Code != "rootmix" || mixed.CodePath != "rootmix/" || child.Code != "child" || child.CodePath != "rootmix/child/" {
		t.Fatalf("identity code/codePath not normalized to lowercase: %q %q %q %q", mixed.Code, mixed.CodePath, child.Code, child.CodePath)
	}

	const accId uint64 = 9321
	t.Cleanup(func() { delAccountTagPaths(accId) })
	if err := saveAccountTagPaths(accId, []string{"RootMix/"}); err != nil {
		t.Fatalf("seed account cache: %v", err)
	}
	userCtx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accId, Username: "u"})
	list, err := app.ListVisibleByQuery(userCtx, &entity.TagTreeQuery{})
	if err != nil {
		t.Fatalf("ListVisibleByQuery: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("visible rows = %d, want 2: %#v", len(list), list)
	}
}

// TestMinimalTagCodePaths 冗余授权路径被更短前缀覆盖后应剔除，减少可见性 SQL 的 OR 条件。
func TestMinimalTagCodePaths(t *testing.T) {
	got := minimalTagCodePaths([]string{"roota/sub/", "roota/", "rootb/", "roota/sub/x/", "", "roota/"})
	want := []string{"roota/", "rootb/"}
	if !slices.Equal(got, want) {
		t.Fatalf("minimalTagCodePaths = %v, want %v", got, want)
	}
}

// TestGovernLookupIgnoresOperatorVisibility 治理关联查询不得按操作者的标签可见性收窄。
//
// 治理回答的是「这个资源被怎么管」，是资源属性；若按谁在操作来过滤标签路径，
// 当资源同时挂在操作者看不到的标签下、而策略恰好打在那个标签上时，这次操作就静默不受治理。
// 这里用源码结构守：治理入口既不取登录账号，也不调可见性过滤
func TestGovernLookupIgnoresOperatorVisibility(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(".", "tag_tree_relate.go"))
	require.NoError(t, err)
	source := string(content)

	start := strings.Index(source, "func (tr *tagTreeRelateAppImpl) GetGovernRelateIds")
	require.Greater(t, start, -1, "找不到治理关联查询实现")
	body := source[start : strings.Index(source[start:], "\n}")+start]

	require.NotContains(t, body, "GetLoginAccount", "治理查询不应关心谁在操作")
	require.NotContains(t, body, "filterCodePaths", "治理查询不应按标签可见性收窄")
	require.NotContains(t, body, "AdminId", "不应为超管开特例：非超管同样要看到全部治理配置")
	require.Contains(t, body, "GetAllPath()", "祖先标签路径仍要展开，否则打在分组上的策略匹配不到")
}

// TestNoStaleRelateApiLeft 旧的按可见性过滤的关联查询不能留成第二入口：
// 留着就会有人在新调用点顺手选错，把治理查询写成受可见性影响的那条
func TestNoStaleRelateApiLeft(t *testing.T) {
	for _, file := range []string{"tag_tree_relate.go", "../../flow/application/procdef.go", "../../machine/application/machine_trigger.go"} {
		content, err := os.ReadFile(filepath.Clean(file))
		require.NoError(t, err)
		require.NotContains(t, string(content), "GetRelateIds(", filepath.Clean(file)+" 仍引用已废弃的关联查询入口")
	}
}
