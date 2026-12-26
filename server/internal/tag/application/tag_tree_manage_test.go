package application

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
)

// fakeTagTreeRelate 提供账号标签路径与删除记录，覆盖权限边界与标签级联清理
type fakeTagTreeRelate struct {
	TagTreeRelate
	accountPaths map[uint64][]string
	deleteConds  []any
}

func (f *fakeTagTreeRelate) GetTagPathsByAccountId(_ context.Context, accountId uint64) ([]string, error) {
	return f.accountPaths[accountId], nil
}

func (f *fakeTagTreeRelate) GetTeamAccountIdsByTagIds(_ context.Context, _ []uint64) ([]uint64, error) {
	return nil, nil
}

func (f *fakeTagTreeRelate) DeleteByCond(_ context.Context, cond any) error {
	f.deleteConds = append(f.deleteConds, cond)
	return nil
}

func adminCtx() context.Context {
	return contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: consts.AdminId, Username: "admin"})
}

// anyMatchTagTree 模拟 CanAccess 的可变参数「任一命中即放行」语义，用于验证多路径归属必须逐个校验
type anyMatchTagTree struct {
	TagTree
	allowed map[string]bool
}

func (f *anyMatchTagTree) CanAccess(_ context.Context, _ uint64, paths ...string) error {
	for _, path := range paths {
		if f.allowed[path] {
			return nil
		}
	}
	return errorx.NewBiz("no permission")
}

func TestRelateTagRequiresEveryTagPath(t *testing.T) {
	relate := &tagTreeRelateAppImpl{tagTreeApp: &anyMatchTagTree{allowed: map[string]bool{"teama/": true}}}
	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 9104, Username: "u9104"})
	// 「有权 A + 无权 B」组合不得因 A 命中而放行关联 B 路径
	if err := relate.RelateTag(ctx, entity.TagRelateTypeTeam, 1, "teama/", "teamb/"); err == nil {
		t.Fatal("relate tag must reject any unauthorized path")
	}
}

func TestSaveTagUpdateBoundaries(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()

	teama := &entity.TagTree{Type: entity.TagTypeTag, Code: "teama", CodePath: "teama/", Name: "A"}
	teamb := &entity.TagTree{Type: entity.TagTypeTag, Code: "teamb", CodePath: "teamb/", Name: "B"}
	sub := &entity.TagTree{Type: entity.TagTypeTag, Code: "sub", CodePath: "teama/sub/", Name: "子"}
	for _, tag := range []*entity.TagTree{teama, teamb, sub} {
		if err := app.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", tag.CodePath, err)
		}
	}

	const accId uint64 = 9101
	delAccountTagPaths(accId)
	t.Cleanup(func() { delAccountTagPaths(accId) })
	app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{accId: {"teama/"}}}
	userCtx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accId, Username: "u9101"})

	// 名称必填（空白名属于业务规则，长度上限由 API 表单 binding 约束）
	if err := app.SaveTag(userCtx, "teama/", &entity.TagTree{Name: "   "}); err == nil || !strings.Contains(err.Error(), "名称") {
		t.Fatalf("blank name err = %v, want name empty error", err)
	}

	// 越权新建：无权父标签必须拒绝
	if err := app.SaveTag(userCtx, "teamb/", &entity.TagTree{Name: "bad"}); err == nil || !strings.Contains(err.Error(), "无权") {
		t.Fatalf("create under unauthorized parent err = %v, want no-permission error", err)
	}

	// 越权更新：无权修改他人标签必须拒绝
	if err := app.SaveTag(userCtx, "", &entity.TagTree{Id: teamb.Id, Name: "hacked"}); err == nil || !strings.Contains(err.Error(), "无权修改") {
		t.Fatalf("update unauthorized tag err = %v, want no-permission-update error", err)
	}
	if got, _ := app.GetById(ctx, teamb.Id); got.Name != "B" {
		t.Fatalf("unauthorized update must not change tag: %#v", got)
	}

	// 合法更新：请求体夹带的 Type/Code/CodePath 不得生效，只改展示字段
	if err := app.SaveTag(userCtx, "", &entity.TagTree{
		Id:       sub.Id,
		Name:     "子-改",
		Remark:   "备注",
		Type:     entity.TagTypeMachine,
		Code:     "hack",
		CodePath: "teamb/",
	}); err != nil {
		t.Fatalf("update own tag: %v", err)
	}
	updated, err := app.GetById(ctx, sub.Id)
	if err != nil {
		t.Fatalf("reload updated tag: %v", err)
	}
	if updated.Name != "子-改" || updated.Remark != "备注" ||
		updated.Type != entity.TagTypeTag || updated.Code != "sub" || updated.CodePath != "teama/sub/" {
		t.Fatalf("update must only touch name/remark, got %#v", updated)
	}

	// 清空备注：空串必须真实写入（不能因零值被忽略）
	if err := app.SaveTag(userCtx, "", &entity.TagTree{Id: sub.Id, Name: "子-改2"}); err != nil {
		t.Fatalf("clear remark: %v", err)
	}
	cleared, err := app.GetById(ctx, sub.Id)
	if err != nil {
		t.Fatalf("reload cleared tag: %v", err)
	}
	if cleared.Remark != "" || cleared.Name != "子-改2" {
		t.Fatalf("remark must be cleared, got %#v", cleared)
	}
}

func TestSaveResourceTagNormalizesParentsAndEscapesLike(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()

	for _, tag := range []*entity.TagTree{
		{Type: entity.TagTypeTag, Code: "default", CodePath: "default/", Name: "默认"},
		{Type: entity.TagTypeTag, Code: "other", CodePath: "other/", Name: "其他"},
	} {
		if err := app.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", tag.CodePath, err)
		}
	}

	codes := []string{"r_1", "rx1", "p%q", "pzzq"}
	t.Cleanup(func() {
		for _, code := range codes {
			delResourceTagPaths(int8(entity.TagTypeDbInstance), code)
		}
	})
	// 重复/带空白/空项父路径归一后等价于单个 "default/"，不应误报父标签数量不一致
	for _, code := range codes {
		child := &dto.ResourceTag{Type: entity.TagTypeAuthCert, Code: "certa", Name: "root"}
		if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
			ParentTagCodePaths: []string{" default/ ", "default/", "", "   "},
			ResourceTag:        &dto.ResourceTag{Type: entity.TagTypeDbInstance, Code: code, Name: code, Children: []*dto.ResourceTag{child}},
		}); err != nil {
			t.Fatalf("save resource %s with duplicated parents: %v", code, err)
		}
	}
	nodes := allTagsByCodePath(t, app, ctx)
	for _, code := range codes {
		rootPath := "default/2|" + code + "/"
		if nodes[rootPath] == nil || nodes[rootPath+"5|certa/"] == nil {
			t.Fatalf("resource %s subtree missing after save: %v", code, mapKeysOfTags(nodes))
		}
	}

	// 子树前缀 LIKE 必须按字面匹配：移动 r_1 不得把 rx1（"_" 通配）的节点当作旧子树删掉
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"other/"},
		ResourceTag:        &dto.ResourceTag{Type: entity.TagTypeDbInstance, Code: "r_1", Name: "r_1"},
	}); err != nil {
		t.Fatalf("move r_1: %v", err)
	}
	nodes = allTagsByCodePath(t, app, ctx)
	if nodes["other/2|r_1/"] == nil || nodes["default/2|r_1/"] != nil {
		t.Fatalf("r_1 must move to other: %v", mapKeysOfTags(nodes))
	}
	if nodes["default/2|rx1/"] == nil || nodes["default/2|rx1/5|certa/"] == nil {
		t.Fatalf("prefix LIKE must not touch sibling resource rx1: %v", mapKeysOfTags(nodes))
	}

	// 空父路径删除 p%q：% 同样按字面匹配，不得误删 pzzq 的子树
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ResourceTag: &dto.ResourceTag{Type: entity.TagTypeDbInstance, Code: "p%q", Name: "p%q"},
	}); err != nil {
		t.Fatalf("delete p%%q: %v", err)
	}
	nodes = allTagsByCodePath(t, app, ctx)
	if nodes["default/2|p%q/"] != nil || nodes["default/2|p%q/5|certa/"] != nil {
		t.Fatalf("p%%q subtree must be removed: %v", mapKeysOfTags(nodes))
	}
	if nodes["default/2|pzzq/"] == nil || nodes["default/2|pzzq/5|certa/"] == nil {
		t.Fatalf("prefix LIKE must not treat %% as wildcard: %v", mapKeysOfTags(nodes))
	}
}

func TestDeleteProtectsNonLeafTags(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()

	root := &entity.TagTree{Type: entity.TagTypeTag, Code: "root", CodePath: "root/", Name: "根"}
	child := &entity.TagTree{Type: entity.TagTypeTag, Code: "child", CodePath: "root/child/", Name: "子"}
	holder := &entity.TagTree{Type: entity.TagTypeTag, Code: "holder", CodePath: "holder/", Name: "含资源"}
	for _, tag := range []*entity.TagTree{root, child, holder} {
		if err := app.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", tag.CodePath, err)
		}
	}
	t.Cleanup(func() {
		delResourceTagPaths(int8(entity.TagTypeDbInstance), "inst_x")
	})

	// 普通子标签存在时不允许删除父标签
	if err := app.Delete(ctx, root.Id); err == nil || !strings.Contains(err.Error(), "子节点") {
		t.Fatalf("delete non-leaf plain tag err = %v, want has-children error", err)
	}
	if got := allTagsByCodePath(t, app, ctx); got["root/child/"] == nil || got["root/"] == nil {
		t.Fatal("rejected delete must keep parent and child")
	}

	// 挂有资源投影节点的普通标签同样不允许经标签管理级联删除（需经投影器移除资源节点）
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"holder/"},
		ResourceTag:        &dto.ResourceTag{Type: entity.TagTypeDbInstance, Code: "inst_x", Name: "实例"},
	}); err != nil {
		t.Fatalf("save resource under holder: %v", err)
	}
	if err := app.Delete(ctx, holder.Id); err == nil || !strings.Contains(err.Error(), "子节点") {
		t.Fatalf("delete tag holding resource node err = %v, want has-children error", err)
	}
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ResourceTag: &dto.ResourceTag{Type: entity.TagTypeDbInstance, Code: "inst_x", Name: "实例"},
	}); err != nil {
		t.Fatalf("remove resource node: %v", err)
	}
	if err := app.Delete(ctx, holder.Id); err != nil {
		t.Fatalf("delete empty plain tag: %v", err)
	}

	// 叶子先删后父标签可正常删除
	if err := app.Delete(ctx, child.Id); err != nil {
		t.Fatalf("delete leaf child: %v", err)
	}
	if err := app.Delete(ctx, root.Id); err != nil {
		t.Fatalf("delete root after leaf removed: %v", err)
	}
	remaining := allTagsByCodePath(t, app, ctx)
	for _, path := range []string{"root/", "root/child/", "holder/", "holder/2|inst_x/"} {
		if remaining[path] != nil {
			t.Fatalf("tag %s must be deleted, remaining=%v", path, mapKeysOfTags(remaining))
		}
	}
}

func TestSaveResourceTagPlacementOwnerRequiresEveryNewParent(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()

	teama := &entity.TagTree{Type: entity.TagTypeTag, Code: "teama", CodePath: "teama/", Name: "A"}
	teamb := &entity.TagTree{Type: entity.TagTypeTag, Code: "teamb", CodePath: "teamb/", Name: "B"}
	for _, tag := range []*entity.TagTree{teama, teamb} {
		if err := app.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", tag.CodePath, err)
		}
	}

	const accA uint64 = 9102
	const accDeep uint64 = 9103
	delAccountTagPaths(accA)
	delAccountTagPaths(accDeep)
	delResourceTagPaths(int8(entity.TagTypeDbInstance), "inst_owner")
	t.Cleanup(func() {
		delAccountTagPaths(accA)
		delAccountTagPaths(accDeep)
		delResourceTagPaths(int8(entity.TagTypeDbInstance), "inst_owner")
	})
	app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{
		accA:    {"teama/"},
		accDeep: {"teama/2|inst_owner/"}, // 仅授权到资源节点自身
	}}
	userA := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accA, Username: "uA"})
	deepUser := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accDeep, Username: "uDeep"})

	root := func(name string) *dto.ResourceTag {
		return &dto.ResourceTag{
			Type: entity.TagTypeDbInstance, Code: "inst_owner", Name: name,
			Children: []*dto.ResourceTag{{Type: entity.TagTypeAuthCert, Code: "cert1", Name: "root"}},
		}
	}

	// 混合有权 + 无权父路径：任一父路径无权即整体拒绝，且拒绝前不得产生任何标签节点
	if err := app.SaveResourceTag(userA, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/", "teamb/"},
		ResourceTag:        root("实例"),
	}); err == nil {
		t.Fatal("mixed accessible and inaccessible parent paths must be rejected")
	}
	if after := allTagsByCodePath(t, app, ctx); after["teama/2|inst_owner/"] != nil || after["teamb/2|inst_owner/"] != nil {
		t.Fatalf("rejected save must not create any tag node: %v", mapKeysOfTags(after))
	}

	// 仅有权父路径：保存成功
	if err := app.SaveResourceTag(userA, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/"},
		ResourceTag:        root("实例"),
	}); err != nil {
		t.Fatalf("save under authorized parent: %v", err)
	}

	// 仅授权到更深资源节点的账号：保留既有挂载无需重复归属校验，可正常重投影（改名+新增子节点）
	if err := app.SaveResourceTag(deepUser, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/"},
		ResourceTag:        root("实例-改名"),
	}); err != nil {
		t.Fatalf("deep-only account must be allowed to keep existing mount: %v", err)
	}
	nodes := allTagsByCodePath(t, app, ctx)
	if nodes["teama/2|inst_owner/"] == nil || nodes["teama/2|inst_owner/"].Name != "实例-改名" {
		t.Fatalf("existing mount must be reconciled in place: %#v", nodes["teama/2|inst_owner/"])
	}

	// 但不得新增自己无权访问的父标签路径（既有挂载豁免不等于新增父路径可越权）
	if err := app.SaveResourceTag(deepUser, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/", "teamb/"},
		ResourceTag:        root("实例-越权"),
	}); err == nil {
		t.Fatal("deep-only account must not add unauthorized new parent path")
	}
	if after := allTagsByCodePath(t, app, ctx); after["teamb/2|inst_owner/"] != nil || after["teama/2|inst_owner/"].Name != "实例-改名" {
		t.Fatalf("rejected new parent must not mutate tags: %#v", after["teama/2|inst_owner/"])
	}
}

func TestListTagPathCacheWritesAfterCommit(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := context.Background()
	const typ int8 = 2
	const code = "cache_tx_1"
	const rollbackCode = "cache_tx_rb_1"
	delResourceTagPaths(typ, code)
	delResourceTagPaths(typ, rollbackCode)
	t.Cleanup(func() {
		delResourceTagPaths(typ, code)
		delResourceTagPaths(typ, rollbackCode)
	})

	wantPath := "default/2|cache_tx_1/"
	err := app.Tx(ctx, func(txCtx context.Context) error {
		if err := app.Insert(txCtx, &entity.TagTree{Type: entity.TagType(typ), Code: code, CodePath: wantPath, Name: "n"}); err != nil {
			return err
		}
		paths, err := app.ListTagPathByTypeAndCode(txCtx, typ, code)
		if err != nil {
			return err
		}
		if len(paths) != 1 || paths[0] != wantPath {
			return fmt.Errorf("paths in tx = %v, want [%s]", paths, wantPath)
		}
		if cached, ok := getResourceTagPaths(typ, code); ok {
			return fmt.Errorf("cache must not be written before commit: %v", cached)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("tx read paths: %v", err)
	}
	cached, ok := getResourceTagPaths(typ, code)
	if !ok || len(cached) != 1 || cached[0] != wantPath {
		t.Fatalf("cache after commit = %v, ok=%v, want [%s]", cached, ok, wantPath)
	}

	// 回滚事务：读到的未提交结果不得进入短缓存
	err = app.Tx(ctx, func(txCtx context.Context) error {
		if err := app.Insert(txCtx, &entity.TagTree{Type: entity.TagType(typ), Code: rollbackCode, CodePath: "default/2|cache_tx_rb_1/", Name: "rb"}); err != nil {
			return err
		}
		if _, err := app.ListTagPathByTypeAndCode(txCtx, typ, rollbackCode); err != nil {
			return err
		}
		return errors.New("rollback")
	})
	if err == nil || err.Error() != "rollback" {
		t.Fatalf("rollback tx err = %v, want rollback", err)
	}
	if cached, ok := getResourceTagPaths(typ, rollbackCode); ok {
		t.Fatalf("rolled-back tx must not write cache: %v", cached)
	}
}

// TestGetAccountTagsEscapesLikeWildcards 账号授权路径中的 _ % ! 必须按字面匹配：
// 同一机器下存在 cert_1 与 certx1 两个凭证时，只授权 cert_1 不得泄漏兄弟分支 certx1
func TestGetAccountTagsEscapesLikeWildcards(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()

	team := &entity.TagTree{Type: entity.TagTypeTag, Code: "teama", CodePath: "teama/", Name: "团队A"}
	if err := app.Insert(ctx, team); err != nil {
		t.Fatalf("insert team tag: %v", err)
	}

	const cert1Path = "teama/1|mc_1/5|cert_1/"
	const certx1Path = "teama/1|mc_1/5|certx1/"
	t.Cleanup(func() {
		delResourceTagPaths(int8(entity.TagTypeMachine), "mc_1")
		delResourceTagPaths(int8(entity.TagTypeAuthCert), "cert_1")
		delResourceTagPaths(int8(entity.TagTypeAuthCert), "certx1")
	})
	// 同一机器下两个凭证 cert_1 / certx1："_" 若未转义会匹配到兄弟凭证
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/"},
		ResourceTag: &dto.ResourceTag{
			Type: entity.TagTypeMachine, Code: "mc_1", Name: "机器_1",
			Children: []*dto.ResourceTag{
				{Type: entity.TagTypeAuthCert, Code: "cert_1", Name: "cert_1"},
				{Type: entity.TagTypeAuthCert, Code: "certx1", Name: "certx1"},
			},
		},
	}); err != nil {
		t.Fatalf("save machine tree: %v", err)
	}

	const accId uint64 = 9105
	delAccountTagPaths(accId)
	t.Cleanup(func() { delAccountTagPaths(accId) })
	// 只授权到 cert_1 节点
	app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{
		accId: {cert1Path},
	}}

	codePathsOf := func(tags dto.SimpleTagTrees) []string {
		out := make([]string, 0, len(tags))
		for _, tag := range tags {
			out = append(out, tag.CodePath)
		}
		return out
	}

	// 1) TypePaths 查询：SQL LIKE 模式必须按字面匹配，不得把兄弟凭证 certx1 带出来
	got := app.GetAccountTags(ctx, accId, &entity.TagTreeQuery{
		TypePaths: []entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
	})
	if paths := codePathsOf(got); len(paths) != 1 || paths[0] != cert1Path {
		t.Fatalf("TypePaths account tags = %v, want only %s", paths, cert1Path)
	}

	// 2) 字面前缀查询：同样不得被 "_" 通配串到兄弟分支
	got = app.GetAccountTags(ctx, accId, &entity.TagTreeQuery{
		CodePathPrefixes: []string{cert1Path},
	})
	if paths := codePathsOf(got); len(paths) != 1 || paths[0] != cert1Path {
		t.Fatalf("prefix account tags = %v, want only %s", paths, cert1Path)
	}

	// 3) 查询无权兄弟路径：空结果（不得因通配误判有权）
	got = app.GetAccountTags(ctx, accId, &entity.TagTreeQuery{
		CodePathPrefixes: []string{certx1Path},
	})
	if len(got) != 0 {
		t.Fatalf("unauthorized sibling must yield no tags, got %v", codePathsOf(got))
	}

	// 4) GetAllChildren + needFilter 二次过滤：同样只保留被授予的 cert_1 节点
	got = app.GetAccountTags(ctx, accId, &entity.TagTreeQuery{
		TypePaths:      []entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine)},
		GetAllChildren: true,
	})
	if paths := codePathsOf(got); len(paths) != 1 || paths[0] != cert1Path {
		t.Fatalf("GetAllChildren account tags = %v, want only %s", paths, cert1Path)
	}

	// 5) 授权到整台机器时，两个凭证均在授权范围内
	delAccountTagPaths(accId)
	app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{
		accId: {"teama/1|mc_1/"},
	}}
	got = app.GetAccountTags(ctx, accId, &entity.TagTreeQuery{
		TypePaths: []entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
	})
	if paths := codePathsOf(got); len(paths) != 2 {
		t.Fatalf("machine-scoped account tags = %v, want both certs", paths)
	}
}

// TestGetAccountResourceCodesDeepGrant 细粒度授权（指定库/指定实例/指定机器凭证）下的可达资源解析：
// 单类型或非对齐类型链查询也必须按账号授权路径收敛，不得因层级更深而返回空或串到兄弟分支
func TestGetAccountResourceCodesDeepGrant(t *testing.T) {
	app := newTagWriterTestApp(t)
	ctx := adminCtx()

	team := &entity.TagTree{Type: entity.TagTypeTag, Code: "teama", CodePath: "teama/", Name: "团队A"}
	if err := app.Insert(ctx, team); err != nil {
		t.Fatalf("insert team tag: %v", err)
	}
	t.Cleanup(func() {
		delResourceTagPaths(int8(entity.TagTypeMachine), "mc_1")
		delResourceTagPaths(int8(entity.TagTypeAuthCert), "cert_1")
		delResourceTagPaths(int8(entity.TagTypeAuthCert), "certx1")
		delResourceTagPaths(int8(entity.TagTypeAuthCert), "dcred")
		delResourceTagPaths(int8(entity.TagTypeDbInstance), "inst_1")
		delResourceTagPaths(int8(entity.TagTypeDb), "db_1")
		delResourceTagPaths(int8(entity.TagTypeDb), "dbx1")
	})
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/"},
		ResourceTag: &dto.ResourceTag{
			Type: entity.TagTypeMachine, Code: "mc_1", Name: "机器1",
			Children: []*dto.ResourceTag{
				{Type: entity.TagTypeAuthCert, Code: "cert_1", Name: "cert_1"},
				{Type: entity.TagTypeAuthCert, Code: "certx1", Name: "certx1"},
			},
		},
	}); err != nil {
		t.Fatalf("save machine tree: %v", err)
	}
	if err := app.SaveResourceTag(ctx, &dto.SaveResourceTag{
		ParentTagCodePaths: []string{"teama/"},
		ResourceTag: &dto.ResourceTag{
			Type: entity.TagTypeDbInstance, Code: "inst_1", Name: "实例1",
			Children: []*dto.ResourceTag{
				{
					Type: entity.TagTypeAuthCert, Code: "dcred", Name: "dcred",
					Children: []*dto.ResourceTag{
						{Type: entity.TagTypeDb, Code: "db_1", Name: "库1"},
						{Type: entity.TagTypeDb, Code: "dbx1", Name: "库X1"},
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("save db tree: %v", err)
	}
	nodes := allTagsByCodePath(t, app, ctx)
	for _, p := range []string{
		"teama/1|mc_1/", "teama/1|mc_1/5|cert_1/", "teama/1|mc_1/5|certx1/",
		"teama/2|inst_1/", "teama/2|inst_1/5|dcred/",
		"teama/2|inst_1/5|dcred/22|db_1/", "teama/2|inst_1/5|dcred/22|dbx1/",
	} {
		if nodes[p] == nil {
			t.Fatalf("projected node missing: %s (all=%v)", p, mapKeysOfTags(nodes))
		}
	}

	const accDb uint64 = 9201
	const accInst uint64 = 9202
	const accCert uint64 = 9203
	const accMachineCert uint64 = 9204
	accIds := []uint64{accDb, accInst, accCert, accMachineCert}
	for _, id := range accIds {
		delAccountTagPaths(id)
	}
	t.Cleanup(func() {
		for _, id := range accIds {
			delAccountTagPaths(id)
		}
	})
	setAccount := func(id uint64, paths ...string) {
		delAccountTagPaths(id)
		app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{id: paths}}
	}
	assertCodes := func(name string, got, want []string) {
		t.Helper()
		g := append([]string(nil), got...)
		w := append([]string(nil), want...)
		sort.Strings(g)
		sort.Strings(w)
		if !reflect.DeepEqual(g, w) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}

	// 1) 指定库授权：单类型查库只回该库，不串兄弟库；祖先实例/凭证可回填
	setAccount(accDb, "teama/2|inst_1/5|dcred/22|db_1/")
	assertCodes("db-scoped db codes", app.GetAccountResourceCodes(ctx, accDb, "", entity.TagTypeDb), []string{"db_1"})
	assertCodes("db-scoped instance codes", app.GetAccountResourceCodes(ctx, accDb, "", entity.TagTypeDbInstance), []string{"inst_1"})
	assertCodes("db-scoped authcert codes", app.GetAccountResourceCodes(ctx, accDb, "", entity.TagTypeAuthCert), []string{"dcred"})
	assertCodes("db-scoped machine codes", app.GetAccountResourceCodes(ctx, accDb, "", entity.TagTypeMachine), nil)
	gotTags := app.GetAccountTags(ctx, accDb, &entity.TagTreeQuery{
		TypePaths: []entity.TypePath{entity.NewTypePaths(entity.TagTypeDbInstance, entity.TagTypeAuthCert, entity.TagTypeDb)},
	})
	if len(gotTags) != 1 || gotTags[0].CodePath != "teama/2|inst_1/5|dcred/22|db_1/" {
		t.Fatalf("db-scoped chain tags = %v", gotTags)
	}

	// 2) 指定实例授权：单类型查库应返回实例下全部库
	setAccount(accInst, "teama/2|inst_1/")
	assertCodes("instance-scoped db codes", app.GetAccountResourceCodes(ctx, accInst, "", entity.TagTypeDb), []string{"db_1", "dbx1"})

	// 3) 指定数据库凭证授权：单类型查库应返回该凭证下全部库
	setAccount(accCert, "teama/2|inst_1/5|dcred/")
	assertCodes("cert-scoped db codes", app.GetAccountResourceCodes(ctx, accCert, "", entity.TagTypeDb), []string{"db_1", "dbx1"})

	// 4) 指定机器凭证（账号）授权：只回该机器与该凭证，不串兄弟凭证，且触达不到数据库
	setAccount(accMachineCert, "teama/1|mc_1/5|cert_1/")
	assertCodes("machine-cert-scoped machine codes", app.GetAccountResourceCodes(ctx, accMachineCert, "", entity.TagTypeMachine), []string{"mc_1"})
	assertCodes("machine-cert-scoped cert codes", app.GetAccountResourceCodes(ctx, accMachineCert, "", entity.TagTypeAuthCert), []string{"cert_1"})
	assertCodes("machine-cert-scoped db codes", app.GetAccountResourceCodes(ctx, accMachineCert, "", entity.TagTypeDb), nil)

	// 5) 授权整台机器：其下全部凭证可达
	setAccount(accMachineCert, "teama/1|mc_1/")
	assertCodes("machine-scoped cert codes", app.GetAccountResourceCodes(ctx, accMachineCert, "", entity.TagTypeAuthCert), []string{"cert_1", "certx1"})
}

// TestSaveTagRootRequiresAdmin 非管理员不得在无父标签时自建根标签
func TestSaveTagRootRequiresAdmin(t *testing.T) {
	app := newTagWriterTestApp(t)
	const accId uint64 = 9210
	userCtx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accId, Username: "u9210"})
	delAccountTagPaths(accId)
	t.Cleanup(func() { delAccountTagPaths(accId) })
	app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{accId: {"teama/"}}}

	if err := app.SaveTag(userCtx, "", &entity.TagTree{Name: "孤儿根"}); err == nil || !strings.Contains(err.Error(), "非管理员") {
		t.Fatalf("non-admin root create err = %v, want admin-only error", err)
	}
	if nodes := allTagsByCodePath(t, app, adminCtx()); len(nodes) != 0 {
		t.Fatalf("rejected root create must not persist node: %v", mapKeysOfTags(nodes))
	}
}

// TestSaveResourceTagRejectsUnauthorizedMountRemoval 资源换分组时，不能借写资源越权摘除自己无权的旧挂载；
// 同时拥有新旧挂载权限时允许迁移。
func TestSaveResourceTagRejectsUnauthorizedMountRemoval(t *testing.T) {
	app := newTagWriterTestApp(t)
	admin := adminCtx()
	for _, code := range []string{"teama", "teamb"} {
		if err := app.Insert(admin, &entity.TagTree{Type: entity.TagTypeTag, Code: code, CodePath: code + "/", Name: code}); err != nil {
			t.Fatalf("insert tag %s: %v", code, err)
		}
	}
	root := &dto.ResourceTag{Type: entity.TagTypeDbInstance, Code: "inst_mount", Name: "实例"}
	if err := app.SaveResourceTag(admin, &dto.SaveResourceTag{ParentTagCodePaths: []string{"teama/", "teamb/"}, ResourceTag: root}); err != nil {
		t.Fatalf("admin save two mounts: %v", err)
	}
	const accA uint64 = 9211
	const accBoth uint64 = 9212
	delAccountTagPaths(accA)
	delAccountTagPaths(accBoth)
	t.Cleanup(func() {
		delAccountTagPaths(accA)
		delAccountTagPaths(accBoth)
	})
	app.tagTreeRelateApp = &fakeTagTreeRelate{accountPaths: map[uint64][]string{
		accA:    {"teama/"},
		accBoth: {"teama/", "teamb/"},
	}}
	userA := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accA, Username: "uA"})
	userBoth := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: accBoth, Username: "uBoth"})

	// 只拥有 teama/ 的账号尝试只保留 teama/ 挂载（摘除 teamb/）：拒绝且不落库
	if err := app.SaveResourceTag(userA, &dto.SaveResourceTag{ParentTagCodePaths: []string{"teama/"}, ResourceTag: root}); err == nil || !strings.Contains(err.Error(), "无权") {
		t.Fatalf("unauthorized mount removal err = %v, want no-permission error", err)
	}
	nodes := allTagsByCodePath(t, app, admin)
	if nodes["teamb/2|inst_mount/"] == nil || nodes["teama/2|inst_mount/"] == nil {
		t.Fatalf("rejected removal must keep both mounts: %v", mapKeysOfTags(nodes))
	}

	// 拥有两个分组权限的账号可正常摘除 teamb/ 挂载
	if err := app.SaveResourceTag(userBoth, &dto.SaveResourceTag{ParentTagCodePaths: []string{"teama/"}, ResourceTag: root}); err != nil {
		t.Fatalf("authorized mount removal: %v", err)
	}
	nodes = allTagsByCodePath(t, app, admin)
	if nodes["teama/2|inst_mount/"] == nil || nodes["teamb/2|inst_mount/"] != nil {
		t.Fatalf("authorized removal must drop teamb mount: %v", mapKeysOfTags(nodes))
	}
}
