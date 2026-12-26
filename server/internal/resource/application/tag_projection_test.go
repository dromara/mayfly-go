package application

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// projFuncProvider 用函数闭包实现 TagNodeProvider，便于在每个用例里精确控制节点组装与报错
type projFuncProvider struct {
	fn func(ctx context.Context, r *entity.Resource, host *TagNodeHost) error
}

func (p *projFuncProvider) BuildNodes(ctx context.Context, r *entity.Resource, host *TagNodeHost) error {
	if p.fn == nil {
		return nil
	}
	return p.fn(ctx, r, host)
}

func projValidTypeDef(typ int8, prefix string) TypeDef {
	return TypeDef{
		Type: typ, ModelVersion: 1, Label: "tag.proj", CodePrefix: prefix,
		AttrSets:      []string{AttrSetHost},
		IdentityAttrs: []string{AttrHost},
		Perm:          Perm{Save: "resource:proj:save", Delete: "resource:proj:del"},
	}
}

func TestProjectResourceTagsGuards(t *testing.T) {
	baseRoot := func() *TreeNodeDescriptor {
		return &TreeNodeDescriptor{Type: 7, Code: "res_1", Name: "root"}
	}
	baseExpected := TreeNodeDescriptor{Type: 7, Code: "res_1", Name: "root"}
	withChild := func(child *TreeNodeDescriptor) *TreeNodeDescriptor {
		root := baseRoot()
		root.Children = []*TreeNodeDescriptor{child}
		return root
	}

	tests := []struct {
		name        string
		root        *TreeNodeDescriptor
		expected    TreeNodeDescriptor
		parentPaths []string
		wantErr     string
	}{
		{
			name:    "nil root",
			root:    nil,
			wantErr: "resource tag root is nil",
		},
		{
			name: "root tampered by provider",
			root: func() *TreeNodeDescriptor {
				r := baseRoot()
				r.Name = "hijacked"
				return r
			}(),
			expected: baseExpected,
			wantErr:  "root modified by tag node provider",
		},
		{
			name:     "node type zero",
			root:     withChild(&TreeNodeDescriptor{Type: 0, Code: "c1", Name: "c1"}),
			expected: baseExpected,
			wantErr:  "invalid resource tag node type 0",
		},
		{
			name:     "node type negative",
			root:     withChild(&TreeNodeDescriptor{Type: -1, Code: "c1", Name: "c1"}),
			expected: baseExpected,
			wantErr:  "invalid resource tag node type -1",
		},
		{
			name:     "node type unregistered",
			root:     withChild(&TreeNodeDescriptor{Type: 99, Code: "c1", Name: "c1"}),
			expected: baseExpected,
			wantErr:  "invalid resource tag node type 99",
		},
		{
			name:     "empty code",
			root:     withChild(&TreeNodeDescriptor{Type: 22, Code: "", Name: "db"}),
			expected: baseExpected,
			wantErr:  "code cannot be empty",
		},
		{
			name:     "code contains slash",
			root:     withChild(&TreeNodeDescriptor{Type: 22, Code: "a/b", Name: "db"}),
			expected: baseExpected,
			wantErr:  "cannot contain '/' or '|'",
		},
		{
			name:     "code contains pipe",
			root:     withChild(&TreeNodeDescriptor{Type: 22, Code: "a|b", Name: "db"}),
			expected: baseExpected,
			wantErr:  "cannot contain '/' or '|'",
		},
		{
			name:     "code exceeds 50 runes",
			root:     withChild(&TreeNodeDescriptor{Type: 22, Code: strings.Repeat("数", 51), Name: "db"}),
			expected: baseExpected,
			wantErr:  "length 51 exceeds limit 50",
		},
		{
			name:     "name exceeds 50 runes",
			root:     withChild(&TreeNodeDescriptor{Type: 22, Code: "db_1", Name: strings.Repeat("名", 51)}),
			expected: baseExpected,
			wantErr:  "length 51 exceeds limit 50",
		},
		{
			name: "duplicate sibling",
			root: func() *TreeNodeDescriptor {
				r := baseRoot()
				r.Children = []*TreeNodeDescriptor{
					{Type: 5, Code: "cert1", Name: "u1"},
					{Type: 5, Code: "cert1", Name: "u2"},
				}
				return r
			}(),
			expected: baseExpected,
			wantErr:  "duplicate resource tag node",
		},
		{
			// 编码归一后再做同级唯一判定：仅大小写不同也落成同一 codePath，必须拒绝
			name: "duplicate sibling case-insensitive",
			root: func() *TreeNodeDescriptor {
				r := baseRoot()
				r.Children = []*TreeNodeDescriptor{
					{Type: 5, Code: "Cert1", Name: "u1"},
					{Type: 5, Code: "cert1", Name: "u2"},
				}
				return r
			}(),
			expected: baseExpected,
			wantErr:  "duplicate resource tag node",
		},
		{
			name: "node reused or cyclic",
			root: func() *TreeNodeDescriptor {
				r := baseRoot()
				c1 := &TreeNodeDescriptor{Type: 5, Code: "cert1", Name: "u1"}
				c1.Children = []*TreeNodeDescriptor{c1}
				r.Children = []*TreeNodeDescriptor{c1}
				return r
			}(),
			expected: baseExpected,
			wantErr:  "is shared or cyclic",
		},
		{
			name: "depth exceeds safety limit",
			root: func() *TreeNodeDescriptor {
				r := baseRoot()
				cur := r
				for i := 0; i <= maxProjectedTagNodeDepth; i++ {
					child := &TreeNodeDescriptor{Type: 22, Code: fmt.Sprintf("n%d", i), Name: "n"}
					cur.Children = []*TreeNodeDescriptor{child}
					cur = child
				}
				return r
			}(),
			expected: baseExpected,
			wantErr:  fmt.Sprintf("exceeds safety limit %d", maxProjectedTagNodeDepth),
		},
		{
			// 父标签 685 runes(684 中文 + "/") + 资源根 8 + 子节点 8 = 701 runes > 700
			name:        "codePath exceeds 700 runes",
			root:        withChild(&TreeNodeDescriptor{Type: 5, Code: "cert1", Name: "u1"}),
			expected:    baseExpected,
			parentPaths: []string{strings.Repeat("中", 684) + "/"},
			wantErr:     "codePath length 701 exceeds limit 700",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := projectResourceTags(tc.root, tc.expected, tc.parentPaths)
			if err == nil {
				t.Fatalf("expected error containing %q, got tag=%+v", tc.wantErr, got)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestProjectResourceTagsBoundariesAndShape(t *testing.T) {
	// 父标签 684 runes(683 中文 + "/"，UTF-8 字节数 2050) + 资源根 8 + 子节点 8 = 700 runes：
	// 按 Unicode 字符数计数（对齐 varchar），恰好等于上限应放行
	parentAtLimit := strings.Repeat("中", 683) + "/"
	root := &TreeNodeDescriptor{
		Type: 7, Code: "res_1", Name: "root",
		Children: []*TreeNodeDescriptor{
			{Type: 5, Code: "cert1", Name: "u1"},
		},
	}
	got, err := projectResourceTags(root, TreeNodeDescriptor{Type: 7, Code: "res_1", Name: "root"}, []string{parentAtLimit})
	if err != nil {
		t.Fatalf("700-rune codePath must pass: %v", err)
	}
	want := &tagdto.ResourceTag{
		Type: tagentity.TagType(7), Code: "res_1", Name: "root",
		Children: []*tagdto.ResourceTag{
			{Type: tagentity.TagTypeAuthCert, Code: "cert1", Name: "u1"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projected tree mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	// code 恰 50 runes 且 Name 为空：有效显示名回落 code，≤50 放行；投影保留原 Name（由 toTags 回落 code）
	fifty := strings.Repeat("库", 50)
	emptyNameRoot := &TreeNodeDescriptor{
		Type: 7, Code: "res_1", Name: "root",
		Children: []*TreeNodeDescriptor{{Type: 22, Code: fifty, Name: ""}},
	}
	got, err = projectResourceTags(emptyNameRoot, TreeNodeDescriptor{Type: 7, Code: "res_1", Name: "root"}, []string{"tag/"})
	if err != nil {
		t.Fatalf("50-rune code with empty name must pass: %v", err)
	}
	if len(got.Children) != 1 || got.Children[0].Code != fifty || got.Children[0].Name != "" {
		t.Fatalf("unexpected projected child: %#v", got.Children)
	}

	// 空父标签路径（本次是清除标签关联）：跳过 codePath 长度判断，整树仍受其余守卫约束
	longRoot := &TreeNodeDescriptor{
		Type: 2, Code: "db_inst_1", Name: "主库实例",
		Children: []*TreeNodeDescriptor{
			{Type: 5, Code: "cert1", Name: "u1", Children: []*TreeNodeDescriptor{
				{Type: 22, Code: "db_1", Name: "订单库"},
			}},
		},
	}
	got, err = projectResourceTags(longRoot, TreeNodeDescriptor{Type: 2, Code: "db_inst_1", Name: "主库实例"}, nil)
	if err != nil {
		t.Fatalf("empty parentPaths must skip codePath length check: %v", err)
	}
	if got.Children[0].Children[0].Code != "db_1" {
		t.Fatalf("unexpected deep projection: %#v", got)
	}

	// 空 children 投影为 nil（SaveResourceTag 空子树语义）
	leafOnly, err := projectResourceTags(
		&TreeNodeDescriptor{Type: 7, Code: "res_1", Name: "root"},
		TreeNodeDescriptor{Type: 7, Code: "res_1", Name: "root"}, nil)
	if err != nil {
		t.Fatalf("leaf-only projection: %v", err)
	}
	wantLeaf := &tagdto.ResourceTag{Type: tagentity.TagType(7), Code: "res_1", Name: "root"}
	if !reflect.DeepEqual(leafOnly, wantLeaf) || leafOnly.Children != nil {
		t.Fatalf("leaf-only projection = %#v, want %#v with nil children", leafOnly, wantLeaf)
	}
}

// TestProjectResourceTagsSupportsMultiLevel 资源子树不设固定业务层级：6 层（含资源根）合法树整棵投影。
func TestProjectResourceTagsSupportsMultiLevel(t *testing.T) {
	root := &TreeNodeDescriptor{Type: 2, Code: "db_inst_1", Name: "主库实例"}
	nodes := []*TreeNodeDescriptor{
		{Type: 5, Code: "certA", Name: "root"},
		{Type: 22, Code: "db_1", Name: "订单库"},
		{Type: 22, Code: "table_1", Name: "订单表"},
		{Type: 22, Code: "col_1", Name: "金额列"},
		{Type: 22, Code: "leaf_1", Name: "叶子"},
	}
	cur := root
	for _, child := range nodes {
		cur.Children = []*TreeNodeDescriptor{child}
		cur = child
	}

	got, err := projectResourceTags(root, TreeNodeDescriptor{Type: 2, Code: "db_inst_1", Name: "主库实例"}, []string{"default/"})
	if err != nil {
		t.Fatalf("multi-level projection must pass: %v", err)
	}
	curGot := got
	for i, want := range nodes {
		if len(curGot.Children) != 1 {
			t.Fatalf("level %d node (%d,%q) children = %d, want 1", i+1, curGot.Type, curGot.Code, len(curGot.Children))
		}
		curGot = curGot.Children[0]
		if curGot.Type != tagentity.TagType(want.Type) || curGot.Code != want.Code || curGot.Name != want.Name {
			t.Fatalf("level %d node = (%d,%q,%q), want (%d,%q,%q)", i+1, curGot.Type, curGot.Code, curGot.Name, want.Type, want.Code, want.Name)
		}
	}
	if len(curGot.Children) != 0 {
		t.Fatalf("leaf must have no children, got %d", len(curGot.Children))
	}
}

func TestBuildCertNodeDescriptors(t *testing.T) {
	if got := BuildCertNodeDescriptors(nil); got != nil {
		t.Fatalf("nil certs must yield nil, got %#v", got)
	}
	certs := []*tagentity.ResourceAuthCert{
		{Code: "cert1", Username: "root"},
		{Code: "cert2"},
		nil,
		{Code: "", Username: "anonymous"},
	}
	got := BuildCertNodeDescriptors(certs)
	want := []*TreeNodeDescriptor{
		{Type: int8(tagentity.TagTypeAuthCert), Code: "cert1", Name: "root"},
		{Type: int8(tagentity.TagTypeAuthCert), Code: "cert2", Name: "cert2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cert descriptors mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	// 公共引用行：有解析结果时用被引用公共凭证的可读名，不展示内部引用编码；未命中时回落原口径
	pubRefCerts := []*tagentity.ResourceAuthCert{
		{Code: "ref1", Username: "pubcode", Ciphertext: "pubcode", CiphertextType: tagentity.AuthCertCiphertextTypePublic},
		{Code: "ref2", Username: "missing", Ciphertext: "missing", CiphertextType: tagentity.AuthCertCiphertextTypePublic},
	}
	got = buildCertNodeDescriptors(pubRefCerts, map[string]string{"pubcode": "共享用户"})
	want = []*TreeNodeDescriptor{
		{Type: int8(tagentity.TagTypeAuthCert), Code: "ref1", Name: "共享用户"},
		{Type: int8(tagentity.TagTypeAuthCert), Code: "ref2", Name: "missing"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("public ref cert descriptors mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestTagNodeHostFindChild(t *testing.T) {
	if (*TagNodeHost)(nil).FindChild(5, "cert1") != nil {
		t.Fatal("nil host must return nil")
	}
	if (&TagNodeHost{}).FindChild(5, "cert1") != nil {
		t.Fatal("nil root must return nil")
	}
	first := &TreeNodeDescriptor{Type: 5, Code: "cert1", Name: "u1"}
	second := &TreeNodeDescriptor{Type: 5, Code: "cert2", Name: "u2"}
	host := &TagNodeHost{Root: &TreeNodeDescriptor{
		Type: 2, Code: "db_inst", Name: "inst",
		Children: []*TreeNodeDescriptor{nil, first, second},
	}}
	if got := host.FindChild(5, "cert1"); got != first {
		t.Fatalf("FindChild(5, cert1) = %#v, want first child", got)
	}
	if got := host.FindChild(22, "cert2"); got != nil {
		t.Fatalf("FindChild must match type and code, got %#v", got)
	}
	if got := host.FindChild(5, "missing"); got != nil {
		t.Fatalf("FindChild missing code must return nil, got %#v", got)
	}

	// TreeNodeDescriptor 定位原语：直接子命中 / 不限层递归命中 / 不含自身 / 环上终止
	first.Children = []*TreeNodeDescriptor{{Type: 22, Code: "db_1", Name: "db"}}
	if got := host.Root.FindChild(22, "db_1"); got != nil {
		t.Fatalf("FindChild must not recurse, got %#v", got)
	}
	if got := host.Root.FindDescendant(22, "db_1"); got == nil || got.Code != "db_1" {
		t.Fatalf("FindDescendant(22, db_1) = %#v, want nested node", got)
	}
	if got := host.Root.FindDescendant(5, "cert1"); got != first {
		t.Fatalf("FindDescendant(5, cert1) = %#v, want first child", got)
	}
	if got := host.Root.FindDescendant(7, "res_1"); got != nil {
		t.Fatalf("FindDescendant must not include self, got %#v", got)
	}
	cyclic := &TreeNodeDescriptor{Type: 5, Code: "cyc", Name: "c"}
	cyclic.Children = []*TreeNodeDescriptor{cyclic}
	if got := cyclic.FindDescendant(22, "none"); got != nil {
		t.Fatalf("FindDescendant on cyclic tree must terminate with nil, got %#v", got)
	}
}

func TestOrderedTagNodeProvidersTieBreakByKey(t *testing.T) {
	rt := &typeRuntime{tagNodeProviders: []*tagNodeProviderReg{
		{key: "p_b", order: 10},
		{key: "p_c", order: 20},
		{key: "p_a", order: 10},
	}}
	got := orderedTagNodeProviders(rt)
	if len(got) != 3 || got[0].key != "p_a" || got[1].key != "p_b" || got[2].key != "p_c" {
		t.Fatalf("ordered keys mismatch: %+v", got)
	}
}

func TestBuildResourceTagTreeProviderOrderingAndErrors(t *testing.T) {
	ctx := context.Background()
	r := &entity.Resource{ResourcePublic: entity.ResourcePublic{Type: 7, Code: "res_1", Name: "root"}}
	certs := []*tagentity.ResourceAuthCert{{Code: "cert1", Username: "u1"}}

	var callOrder []string
	rt := &typeRuntime{}
	mkOption := func(key string, order int) TypeOption {
		return WithTagNodeProvider(key, order, func() TagNodeProvider {
			return &projFuncProvider{fn: func(_ context.Context, _ *entity.Resource, host *TagNodeHost) error {
				callOrder = append(callOrder, key)
				host.Root.Children = append(host.Root.Children, &TreeNodeDescriptor{
					Type: 22, Code: "db_" + key, Name: key,
				})
				return nil
			}}
		})
	}
	for _, opt := range []TypeOption{mkOption("p30", 30), mkOption("p10", 10), mkOption("p20", 20)} {
		opt(rt)
	}
	got, err := buildResourceTagTree(ctx, rt, r, certs, nil, []string{"tag/"})
	if err != nil {
		t.Fatalf("buildResourceTagTree: %v", err)
	}
	if !reflect.DeepEqual(callOrder, []string{"p10", "p20", "p30"}) {
		t.Fatalf("provider call order = %v, want [p10 p20 p30]", callOrder)
	}
	want := &tagdto.ResourceTag{
		Type: tagentity.TagType(7), Code: "res_1", Name: "root",
		Children: []*tagdto.ResourceTag{
			{Type: tagentity.TagTypeAuthCert, Code: "cert1", Name: "u1"},
			{Type: tagentity.TagTypeDb, Code: "db_p10", Name: "p10"},
			{Type: tagentity.TagTypeDb, Code: "db_p20", Name: "p20"},
			{Type: tagentity.TagTypeDb, Code: "db_p30", Name: "p30"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("aggregated tree mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	// factory 懒实例化：多次组装只实例化一次
	factoryCalls := 0
	lazyRt := &typeRuntime{}
	WithTagNodeProvider("lazy", 10, func() TagNodeProvider {
		factoryCalls++
		return &projFuncProvider{}
	})(lazyRt)
	if _, err := buildResourceTagTree(ctx, lazyRt, r, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := buildResourceTagTree(ctx, lazyRt, r, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 1 {
		t.Fatalf("provider factory calls = %d, want 1", factoryCalls)
	}

	// provider 报错：错误包装 provider key 并保留原始错误链
	sentinel := errors.New("dbs query failed")
	errRt := &typeRuntime{}
	WithTagNodeProvider("db.dbs", 10, func() TagNodeProvider {
		return &projFuncProvider{fn: func(context.Context, *entity.Resource, *TagNodeHost) error {
			return sentinel
		}}
	})(errRt)
	_, err = buildResourceTagTree(ctx, errRt, r, nil, nil, []string{"tag/"})
	if err == nil || !strings.Contains(err.Error(), `tag node provider "db.dbs"`) || !errors.Is(err, sentinel) {
		t.Fatalf("provider error = %v, want key-prefixed wrapped sentinel", err)
	}

	// provider 替换 host.Root 指针属于篡改根身份：必须 fail-closed，而不是静默忽略
	replaceRt := &typeRuntime{}
	WithTagNodeProvider("replace_root", 10, func() TagNodeProvider {
		return &projFuncProvider{fn: func(_ context.Context, _ *entity.Resource, host *TagNodeHost) error {
			host.Root = &TreeNodeDescriptor{Type: 7, Code: "hijack", Name: "hijack"}
			return nil
		}}
	})(replaceRt)
	_, err = buildResourceTagTree(ctx, replaceRt, r, nil, nil, []string{"tag/"})
	if err == nil || !strings.Contains(err.Error(), "root replaced by tag node provider") {
		t.Fatalf("replace root error = %v, want fail-closed guard", err)
	}
}

func TestSyncTagsSaveShapeAndGuardBeforeRename(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// 无凭证 / 无 provider：空 children 投影为 nil，SaveResourceTag 入参为仅含根节点的 ResourceTag
	req := createReq(7, "plain", "10.0.0.1", 1)
	req.Tags = []string{"default/"}
	vo, err := env.app.Save(ctx, req)
	if err != nil {
		t.Fatalf("create plain: %v", err)
	}
	saved := env.tag.saved[len(env.tag.saved)-1]
	if saved.ResourceTag.Children != nil {
		t.Fatalf("empty children must project to nil, got %#v", saved.ResourceTag.Children)
	}
	wantRoot := &tagdto.ResourceTag{Code: vo.Code, Type: tagentity.TagType(7), Name: "plain"}
	if !reflect.DeepEqual(saved.ResourceTag, wantRoot) {
		t.Fatalf("saved root = %#v, want %#v", saved.ResourceTag, wantRoot)
	}
	if !reflect.DeepEqual(saved.ParentTagCodePaths, []string{"default/"}) {
		t.Fatalf("parent tag paths = %v, want [default/]", saved.ParentTagCodePaths)
	}

	// 多 provider 按 order 聚合：内置凭证在前，provider 按 (order, key) 升序追加
	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.milvus", CodePrefix: "milvus_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:milvus:save", Delete: "resource:milvus:del"},
		Capabilities: Capabilities{UsesAuthCert: true},
	},
		WithTagNodeProvider("second", 20, func() TagNodeProvider {
			return &projFuncProvider{fn: func(_ context.Context, _ *entity.Resource, host *TagNodeHost) error {
				host.Root.Children = append(host.Root.Children, &TreeNodeDescriptor{Type: 22, Code: "db_second", Name: "second"})
				return nil
			}}
		}),
		WithTagNodeProvider("first", 10, func() TagNodeProvider {
			return &projFuncProvider{fn: func(_ context.Context, _ *entity.Resource, host *TagNodeHost) error {
				host.Root.Children = append(host.Root.Children, &TreeNodeDescriptor{Type: 22, Code: "db_first", Name: "first"})
				return nil
			}}
		}),
	)
	vo2, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Name: "m1", Host: "10.0.0.5", Tags: []string{"default/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert2", Username: "u2", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("create with providers: %v", err)
	}
	got := env.tag.saved[len(env.tag.saved)-1].ResourceTag
	want := &tagdto.ResourceTag{
		Code: vo2.Code, Type: tagentity.TagType(9), Name: "m1",
		Children: []*tagdto.ResourceTag{
			{Code: "cert2", Type: tagentity.TagTypeAuthCert, Name: "u2"},
			{Code: "db_first", Type: tagentity.TagTypeDb, Name: "first"},
			{Code: "db_second", Type: tagentity.TagTypeDb, Name: "second"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("provider aggregated tree mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	// 投影守卫先于投影写者：改名超长使守卫失败，不得保存标签、资源改名事务回滚
	kreq := &dto.SaveReq{
		Type: 8, Name: "k1", Host: "10.0.0.1:9092", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert1", Username: "u1", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	}
	kvo, err := env.app.Save(ctx, kreq)
	if err != nil {
		t.Fatalf("create kafka: %v", err)
	}
	env.tag.paths[kvo.Code] = []string{"tag/"}
	savedBefore := len(env.tag.saved)
	upd := &dto.SaveReq{Type: 8, Code: kvo.Code, Name: strings.Repeat("名", 51), Host: "10.0.0.1:9092"}
	if _, err := env.app.Save(ctx, upd); err == nil || !strings.Contains(err.Error(), "exceeds limit 50") {
		t.Fatalf("guard failure err = %v, want name length error", err)
	}
	if len(env.tag.saved) != savedBefore {
		t.Fatalf("SaveResourceTag must not run on guard failure, calls=%d", len(env.tag.saved))
	}
	detail, err := env.app.GetByCode(ctx, kvo.Code)
	if err != nil {
		t.Fatalf("read kafka after rolled back rename: %v", err)
	}
	if detail.Name != "k1" {
		t.Fatalf("rename must roll back with guard failure, got name %q", detail.Name)
	}
}

func TestProviderErrorRollsBackResourceSave(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	boom := errors.New("provider boom")
	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.milvus", CodePrefix: "milvus_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm: Perm{Save: "resource:milvus:save", Delete: "resource:milvus:del"},
	}, WithTagNodeProvider("boom.key", 10, func() TagNodeProvider {
		return &projFuncProvider{fn: func(context.Context, *entity.Resource, *TagNodeHost) error {
			return boom
		}}
	}))

	_, err := env.app.Save(ctx, &dto.SaveReq{Type: 9, Name: "m1", Host: "10.0.0.5", Tags: []string{"tag/"}})
	if err == nil || !strings.Contains(err.Error(), `tag node provider "boom.key"`) || !errors.Is(err, boom) {
		t.Fatalf("save error = %v, want wrapped provider error with key", err)
	}
	var count int64
	if err := env.db.Model(&entity.Resource{}).Where("type = ?", 9).Count(&count).Error; err != nil {
		t.Fatalf("count resources: %v", err)
	}
	if count != 0 {
		t.Fatalf("resource row must be rolled back on provider error, rows=%d", count)
	}
	if len(env.tag.saved) != 0 {
		t.Fatalf("SaveResourceTag must not be called on provider error, calls=%d", len(env.tag.saved))
	}
}

func TestRegistryTagNodeProviderRegistration(t *testing.T) {
	resetRegistryForTest()
	t.Cleanup(resetRegistryForTest)

	expectPanic := func(name, wantSubstr string, fn func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil {
				t.Fatalf("%s: expected panic containing %q, got none", name, wantSubstr)
			}
			if msg := fmt.Sprint(r); !strings.Contains(msg, wantSubstr) {
				t.Fatalf("%s: panic = %q, want substring %q", name, msg, wantSubstr)
			}
		}()
		fn()
	}
	noopFactory := func() TagNodeProvider { return &projFuncProvider{} }
	validDef := func(typ int8, prefix string) TypeDef { return projValidTypeDef(typ, prefix) }

	expectPanic("empty key", "tag node provider key cannot be empty", func() {
		RegisterType(validDef(1, "proj1_"), WithTagNodeProvider("", 10, noopFactory))
	})
	expectPanic("blank key", "tag node provider key cannot be empty", func() {
		RegisterType(validDef(1, "proj1_"), WithTagNodeProvider("   ", 10, noopFactory))
	})
	expectPanic("zero order", "order must be > 0", func() {
		RegisterType(validDef(1, "proj1_"), WithTagNodeProvider("k", 0, noopFactory))
	})
	expectPanic("negative order", "order must be > 0", func() {
		RegisterType(validDef(1, "proj1_"), WithTagNodeProvider("k", -10, noopFactory))
	})
	expectPanic("nil factory", "factory cannot be nil", func() {
		RegisterType(validDef(1, "proj1_"), WithTagNodeProvider("k", 10, nil))
	})
	expectPanic("duplicate key", "duplicate tag node provider key", func() {
		RegisterType(validDef(1, "proj1_"),
			WithTagNodeProvider("dup", 10, noopFactory),
			WithTagNodeProvider("dup", 20, noopFactory))
	})
	expectPanic("duplicate order", "duplicate tag node provider order", func() {
		RegisterType(validDef(1, "proj1_"),
			WithTagNodeProvider("a", 10, noopFactory),
			WithTagNodeProvider("b", 10, noopFactory))
	})

	// 注册期只校验静态元数据，不实例化 factory；注册后按 (order, key) 升序排列
	factoryCalls := 0
	RegisterType(validDef(1, "proj1_"),
		WithTagNodeProvider("p30", 30, func() TagNodeProvider { factoryCalls++; return &projFuncProvider{} }),
		WithTagNodeProvider("p10", 10, func() TagNodeProvider { factoryCalls++; return &projFuncProvider{} }),
		WithTagNodeProvider("p20", 20, func() TagNodeProvider { factoryCalls++; return &projFuncProvider{} }),
	)
	if factoryCalls != 0 {
		t.Fatalf("provider factory must not be invoked during RegisterType, calls=%d", factoryCalls)
	}
	rt, err := getRuntime(1)
	if err != nil {
		t.Fatalf("getRuntime(1): %v", err)
	}
	keys := make([]string, 0, len(rt.tagNodeProviders))
	for _, reg := range rt.tagNodeProviders {
		keys = append(keys, reg.key)
	}
	if !reflect.DeepEqual(keys, []string{"p10", "p20", "p30"}) {
		t.Fatalf("registered provider keys order = %v, want [p10 p20 p30]", keys)
	}
	r := &entity.Resource{ResourcePublic: entity.ResourcePublic{Type: 1, Code: "res_1", Name: "root"}}
	if _, err := buildResourceTagTree(context.Background(), rt, r, nil, nil, []string{"tag/"}); err != nil {
		t.Fatalf("build tree: %v", err)
	}
	if factoryCalls != 3 {
		t.Fatalf("factory calls after first use = %d, want 3", factoryCalls)
	}
	if _, err := buildResourceTagTree(context.Background(), rt, r, nil, nil, []string{"tag/"}); err != nil {
		t.Fatalf("build tree again: %v", err)
	}
	if factoryCalls != 3 {
		t.Fatalf("provider factory must be lazy once, calls=%d", factoryCalls)
	}

	// 摘要：有 provider 的类型输出 tagNodes(key@order,...)，无 provider 的类型不输出
	RegisterType(validDef(2, "proj2_"))
	summary := RegistrySummary()
	var hooksType1, hooksType2 []string
	for _, s := range summary {
		switch s.Type {
		case 1:
			hooksType1 = s.Hooks
		case 2:
			hooksType2 = s.Hooks
		}
	}
	if !containsString(hooksType1, "tagNodes(p10@10,p20@20,p30@30)") {
		t.Fatalf("type 1 hooks = %v, want tagNodes(p10@10,p20@20,p30@30)", hooksType1)
	}
	for _, h := range hooksType2 {
		if strings.HasPrefix(h, "tagNodes") {
			t.Fatalf("type 2 without providers must not expose tagNodes hook, got %q", h)
		}
	}
}

func TestTagProjectionGoldenFixtures(t *testing.T) {
	// db 形状（实例 → 凭证 → 库）：投影输出必须与期望 ResourceTag 结构逐字一致
	dbRoot := &TreeNodeDescriptor{
		Type: 2, Code: "db_inst_1", Name: "主库实例",
		Children: []*TreeNodeDescriptor{
			{Type: 5, Code: "certA", Name: "root", Children: []*TreeNodeDescriptor{
				{Type: 22, Code: "db_1", Name: "订单库"},
				{Type: 22, Code: "db_2", Name: "user center"},
			}},
			{Type: 5, Code: "certB", Name: "certB", Children: []*TreeNodeDescriptor{
				{Type: 22, Code: "db_3", Name: "analytics"},
			}},
			{Type: 5, Code: "certC", Name: "certC"},
		},
	}
	gotDb, err := projectResourceTags(dbRoot, TreeNodeDescriptor{Type: 2, Code: "db_inst_1", Name: "主库实例"}, []string{"default/"})
	if err != nil {
		t.Fatalf("project db fixture: %v", err)
	}
	wantDb := &tagdto.ResourceTag{
		Type: tagentity.TagTypeDbInstance, Code: "db_inst_1", Name: "主库实例",
		Children: []*tagdto.ResourceTag{
			// 投影守卫统一小写资源段编码（与 toTags 落库口径一致），输入 certA 归一为 certa
			{Type: tagentity.TagTypeAuthCert, Code: "certa", Name: "root", Children: []*tagdto.ResourceTag{
				{Type: tagentity.TagTypeDb, Code: "db_1", Name: "订单库"},
				{Type: tagentity.TagTypeDb, Code: "db_2", Name: "user center"},
			}},
			{Type: tagentity.TagTypeAuthCert, Code: "certb", Name: "certB", Children: []*tagdto.ResourceTag{
				{Type: tagentity.TagTypeDb, Code: "db_3", Name: "analytics"},
			}},
			{Type: tagentity.TagTypeAuthCert, Code: "certc", Name: "certC"},
		},
	}
	if !reflect.DeepEqual(gotDb, wantDb) {
		t.Fatalf("db golden projection mismatch:\n got: %#v\nwant: %#v", gotDb, wantDb)
	}
	if gotDb.Children[2].Children != nil {
		t.Fatalf("cert without dbs must keep nil children, got %#v", gotDb.Children[2].Children)
	}

	// 机器形状（机器 → 凭证）：核心内置 BuildCertNodeDescriptors 输出必须与期望 ResourceTag 结构逐字一致
	certs := []*tagentity.ResourceAuthCert{
		{Code: "cert1", Username: "root"},
		{Code: "cert2"},
	}
	machineRoot := &TreeNodeDescriptor{
		Type: 1, Code: "machine_abc", Name: "生产机",
		Children: BuildCertNodeDescriptors(certs),
	}
	gotMachine, err := projectResourceTags(machineRoot, TreeNodeDescriptor{Type: 1, Code: "machine_abc", Name: "生产机"}, []string{"default/"})
	if err != nil {
		t.Fatalf("project machine fixture: %v", err)
	}
	wantMachine := &tagdto.ResourceTag{
		Type: tagentity.TagTypeMachine, Code: "machine_abc", Name: "生产机",
		Children: []*tagdto.ResourceTag{
			{Type: tagentity.TagTypeAuthCert, Code: "cert1", Name: "root"},
			{Type: tagentity.TagTypeAuthCert, Code: "cert2", Name: "cert2"},
		},
	}
	if !reflect.DeepEqual(gotMachine, wantMachine) {
		t.Fatalf("machine golden projection mismatch:\n got: %#v\nwant: %#v", gotMachine, wantMachine)
	}
	for i, child := range gotMachine.Children {
		if child.Children != nil {
			t.Fatalf("machine cert child[%d] must keep nil children, got %#v", i, child.Children)
		}
	}
}

// TestSyncTagsSupportsMultiLevelProviderTree provider 可在任意层挂载子节点（不限于固定三层）：
// 资源保存时整棵资源子树原样投影给 SaveResourceTag；往深层继续挂载走 FindDescendant 定位。
func TestSyncTagsSupportsMultiLevelProviderTree(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.milvus", CodePrefix: "milvus_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:milvus:save", Delete: "resource:milvus:del"},
		Capabilities: Capabilities{UsesAuthCert: true},
	},
		WithTagNodeProvider("multi.level", 10, func() TagNodeProvider {
			return &projFuncProvider{fn: func(_ context.Context, _ *entity.Resource, host *TagNodeHost) error {
				cert := host.FindChild(int8(tagentity.TagTypeAuthCert), "cert_m")
				if cert == nil {
					return errors.New("auth cert node not found")
				}
				cert.Children = append(cert.Children, &TreeNodeDescriptor{
					Type: int8(tagentity.TagTypeDb), Code: "db_m", Name: "订单库",
					Children: []*TreeNodeDescriptor{{
						Type: int8(tagentity.TagTypeDb), Code: "tbl_m", Name: "订单表",
						Children: []*TreeNodeDescriptor{{
							Type: int8(tagentity.TagTypeDb), Code: "col_m", Name: "金额列",
						}},
					}},
				})
				dbNode := host.Root.FindDescendant(int8(tagentity.TagTypeDb), "db_m")
				if dbNode == nil {
					return errors.New("db node not found")
				}
				dbNode.Children = append(dbNode.Children, &TreeNodeDescriptor{Type: int8(tagentity.TagTypeDb), Code: "view_m", Name: "视图"})
				return nil
			}}
		}),
	)

	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Name: "m1", Host: "10.0.0.5", Tags: []string{"default/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert_m", Username: "u1", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("save with multi-level provider: %v", err)
	}
	if len(env.tag.saved) == 0 {
		t.Fatal("SaveResourceTag must be called")
	}
	got := env.tag.saved[len(env.tag.saved)-1]
	if !reflect.DeepEqual(got.ParentTagCodePaths, []string{"default/"}) {
		t.Fatalf("parent tag paths = %v, want [default/]", got.ParentTagCodePaths)
	}
	want := &tagdto.ResourceTag{
		Code: vo.Code, Type: tagentity.TagType(9), Name: "m1",
		Children: []*tagdto.ResourceTag{{
			Type: tagentity.TagTypeAuthCert, Code: "cert_m", Name: "u1",
			Children: []*tagdto.ResourceTag{{
				Type: tagentity.TagTypeDb, Code: "db_m", Name: "订单库",
				Children: []*tagdto.ResourceTag{
					{
						Type: tagentity.TagTypeDb, Code: "tbl_m", Name: "订单表",
						Children: []*tagdto.ResourceTag{{
							Type: tagentity.TagTypeDb, Code: "col_m", Name: "金额列",
						}},
					},
					{Type: tagentity.TagTypeDb, Code: "view_m", Name: "视图"},
				},
			}},
		}},
	}
	if !reflect.DeepEqual(got.ResourceTag, want) {
		t.Fatalf("multi-level projected tree mismatch:\n got: %#v\nwant: %#v", got.ResourceTag, want)
	}
}

// TestProviderTypeReprojectsOnFieldChange 挂有 TagNodeProvider 的类型，provider 可依赖资源任意字段：
// 仅改动该字段（名称/标签/凭证均未变）也必须重投影子树；无实质变更的再次保存不重建。
func TestProviderTypeReprojectsOnFieldChange(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.milvus", CodePrefix: "milvus_",
		AttrSets:      []string{AttrSetHost},
		Attrs:         []AttrDef{{Key: "db", Label: "redis.db", DataType: entity.AttrTypeString}},
		IdentityAttrs: []string{AttrHost},
		Perm:          Perm{Save: "resource:milvus:save", Delete: "resource:milvus:del"},
	}, WithTagNodeProvider("dep.attr", 10, func() TagNodeProvider {
		return &projFuncProvider{fn: func(_ context.Context, r *entity.Resource, host *TagNodeHost) error {
			dbName := fmt.Sprintf("%v", r.Extra["db"])
			host.Root.Children = append(host.Root.Children, &TreeNodeDescriptor{
				Type: int8(tagentity.TagTypeDb), Code: "db_" + dbName, Name: dbName,
			})
			return nil
		}}
	}))

	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Name: "m1", Host: "10.0.0.5", Tags: []string{"default/"}, Extra: map[string]any{"db": "v1"},
	})
	if err != nil {
		t.Fatalf("create provider resource: %v", err)
	}
	if len(env.tag.saved) != 1 {
		t.Fatalf("create must project once, calls=%d", len(env.tag.saved))
	}

	env.tag.paths[vo.Code] = []string{"default/"}
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Code: vo.Code, Name: "m1", Host: "10.0.0.5", Extra: map[string]any{"db": "v2"},
	}); err != nil {
		t.Fatalf("update provider field: %v", err)
	}
	if len(env.tag.saved) != 2 {
		t.Fatalf("provider field change must reproject, calls=%d", len(env.tag.saved))
	}
	got := env.tag.saved[1].ResourceTag
	if len(got.Children) != 1 || got.Children[0].Code != "db_v2" || got.Children[0].Name != "v2" {
		t.Fatalf("projected children = %#v, want db_v2", got.Children)
	}

	// 同值再次保存：diff 为空，跳过重投影
	if _, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Code: vo.Code, Name: "m1", Host: "10.0.0.5", Extra: map[string]any{"db": "v2"},
	}); err != nil {
		t.Fatalf("no-op update: %v", err)
	}
	if len(env.tag.saved) != 2 {
		t.Fatalf("no-op update must skip projection, calls=%d", len(env.tag.saved))
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
