package application

import (
	"reflect"
	"testing"

	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
)

// TestBuildTypePathFilter_PureTagAccount 纯标签路径的账号，查询 machine(1)/authcert(5) 类型资源
// 应生成 tag1/1|%/  与 tag1/%/1|%/  两个模糊匹配条件
func TestBuildTypePathFilter_PureTagAccount(t *testing.T) {
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{"tag1/"},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
		false,
	)

	wantLikes := []string{"tag1/1|%/5|%/", "tag1/%/1|%/5|%/"}
	if !reflect.DeepEqual(likes, wantLikes) {
		t.Fatalf("codePathLikes = %v, want %v", likes, wantLikes)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}
	// 非GetAllChildren模式，应追加类型路径的最后一段类型(授权凭证)
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeAuthCert {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeAuthCert)
	}
}

// TestBuildTypePathFilter_ResourceLeafAccount 账号拥有到授权凭证的资源标签路径，
// 查询其父级类型链(machine/authcert)时应直接使用原始路径匹配
func TestBuildTypePathFilter_ResourceLeafAccount(t *testing.T) {
	accountTag := "tag1/1|m1/5|ac1/"
	likes, needFilter, _ := buildTypePathFilter(
		[]string{accountTag},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
		false,
	)

	// accountMatchPath = tag1/1|%/ 是 codePathLike = tag1/1|%/5|%/ 的前缀，即拥有更深层级，直接使用原始路径
	if !reflect.DeepEqual(likes, []string{accountTag}) {
		t.Fatalf("codePathLikes = %v, want [%v]", likes, accountTag)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}
}

// TestBuildTypePathFilter_NeedFilter 账号拥有的路径比查询类型路径更深时
// (账号: tag1/1|m1/，查询: machine 类型)，应使用实际匹配路径查询，并对结果二次过滤防止越权
func TestBuildTypePathFilter_NeedFilter(t *testing.T) {
	accountTag := "tag1/1|m1/5|ac1/"
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{accountTag},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine)},
		false,
	)

	// codePathLike = tag1/1|%/  为账号路径的祖先，使用实际匹配codePath: tag1/1|m1/
	if !reflect.DeepEqual(likes, []string{"tag1/1|m1/"}) {
		t.Fatalf("codePathLikes = %v, want [tag1/1|m1/]", likes)
	}
	wantFilter := map[string][]string{"tag1/1|m1/": {accountTag}}
	if !reflect.DeepEqual(needFilter, wantFilter) {
		t.Fatalf("needFilter = %v, want %v", needFilter, wantFilter)
	}
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeMachine {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeMachine)
	}
}

// TestBuildTypePathFilter_GetAllChildren GetAllChildren模式不追加类型过滤
func TestBuildTypePathFilter_GetAllChildren(t *testing.T) {
	_, _, appendTypes := buildTypePathFilter(
		[]string{"tag1/"},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
		true,
	)
	if len(appendTypes) != 0 {
		t.Fatalf("GetAllChildren时appendTypes应为空, got %v", appendTypes)
	}
}

// TestBuildTypePathFilter_MultiLevelTypePath 类型链不限于两段：4 层类型路径生成完整的 4 段模糊匹配
func TestBuildTypePathFilter_MultiLevelTypePath(t *testing.T) {
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{"tag1/"},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeDbInstance, entity.TagTypeAuthCert, entity.TagTypeDb, entity.TagTypeMachine)},
		false,
	)

	wantLikes := []string{"tag1/2|%/5|%/22|%/1|%/", "tag1/%/2|%/5|%/22|%/1|%/"}
	if !reflect.DeepEqual(likes, wantLikes) {
		t.Fatalf("codePathLikes = %v, want %v", likes, wantLikes)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeMachine {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeMachine)
	}
}

// TestBuildTypePathFilter_MultiLevelAncestorAccount 账号只授权到 2 层资源，查询 4 层类型链：
// 账号路径祖先覆盖更深的类型链，直接用账号原路径匹配
func TestBuildTypePathFilter_MultiLevelAncestorAccount(t *testing.T) {
	accountTag := "tag1/2|instA/5|certB/"
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{accountTag},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeDbInstance, entity.TagTypeAuthCert, entity.TagTypeDb, entity.TagTypeMachine)},
		false,
	)

	if !reflect.DeepEqual(likes, []string{accountTag}) {
		t.Fatalf("codePathLikes = %v, want [%v]", likes, accountTag)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeMachine {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeMachine)
	}
}

// TestBuildTypePathFilter_MultiLevelNeedFilter 账号授权到 4 层资源、查询 3 层类型链：
// 账号比查询更深，用前 3 层实际路径匹配并用 needFilter 二次过滤防越权
func TestBuildTypePathFilter_MultiLevelNeedFilter(t *testing.T) {
	accountTag := "tag1/2|instA/5|certB/22|dbC/1|tblD/"
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{accountTag},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeDbInstance, entity.TagTypeAuthCert, entity.TagTypeDb)},
		false,
	)

	if !reflect.DeepEqual(likes, []string{"tag1/2|instA/5|certB/22|dbC/"}) {
		t.Fatalf("codePathLikes = %v, want [tag1/2|instA/5|certB/22|dbC/]", likes)
	}
	wantFilter := map[string][]string{"tag1/2|instA/5|certB/22|dbC/": {accountTag}}
	if !reflect.DeepEqual(needFilter, wantFilter) {
		t.Fatalf("needFilter = %v, want %v", needFilter, wantFilter)
	}
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeDb {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeDb)
	}
}

// TestFilterCodePaths 账号路径与查询条件路径的双向前缀过滤
func TestFilterCodePaths(t *testing.T) {
	accountTagPaths := []string{"a/", "x/y/"}
	queryPaths := []string{"a/b/", "a/", "x/y/z/", "b/"}

	// 有权: a/ x/y/ ; 查询: a/b/ a/ x/y/z/ b/
	// a/b/ 是 a/ 的子集 -> 保留；a/ 与自身匹配 -> 保留；x/y/z/ 是 x/y/ 子集 -> 保留；b/ 无权 -> 剔除
	got := filterCodePaths(accountTagPaths, queryPaths)
	want := []string{"a/b/", "a/", "x/y/z/"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filterCodePaths = %v, want %v", got, want)
	}
}

// TestHasConflictPath 存在祖先/后代路径同时分配时判定为冲突，且与顺序无关
func TestHasConflictPath(t *testing.T) {
	if hasConflictPath([]string{"a/", "a/b/"}) != true {
		t.Fatal("a/ 与 a/b/ 同时存在应判定冲突")
	}
	// 父级路径在后时也应判定冲突(回归用例：原实现仅能检测父级在前的场景)
	if hasConflictPath([]string{"a/b/", "a/"}) != true {
		t.Fatal("a/b/ 与 a/ 同时存在应判定冲突(与顺序无关)")
	}
	if hasConflictPath([]string{"a/b/", "a/c/"}) != false {
		t.Fatal("平级路径不应判定冲突")
	}
	if hasConflictPath([]string{}) != false {
		t.Fatal("空数组不应判定冲突")
	}
}

// TestBuildTypePathFilter_EscapesLikeWildcards 账号路径中的 _ % ! 为字面字符，
// 生成的 SQL LIKE 模式必须转义（以 ! 为转义符），否则会匹配到兄弟分支
func TestBuildTypePathFilter_EscapesLikeWildcards(t *testing.T) {
	// 纯标签路径：team_100%!/ 转义为 team!_100!%!!/
	likes, needFilter, _ := buildTypePathFilter(
		[]string{"team_100%!/"},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
		false,
	)
	wantLikes := []string{"team!_100!%!!/1|%/5|%/", "team!_100!%!!/%/1|%/5|%/"}
	if !reflect.DeepEqual(likes, wantLikes) {
		t.Fatalf("pure tag likes = %v, want %v", likes, wantLikes)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}

	// 资源叶子路径：直接匹配时也需转义
	resourceLeaf := "team_1/1|mc_1/5|ac_1/"
	likes, needFilter, _ = buildTypePathFilter(
		[]string{resourceLeaf},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine, entity.TagTypeAuthCert)},
		false,
	)
	if !reflect.DeepEqual(likes, []string{"team!_1/1|mc!_1/5|ac!_1/"}) {
		t.Fatalf("resource leaf likes = %v, want [team!_1/1|mc!_1/5|ac!_1/]", likes)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}

	// 更深授权经 needFilter 二次过滤：SQL 模式需转义，needFilter key 保持原始字面路径供 HasPrefix 使用
	deep := "team_1/1|mc_1/5|ac_1/22|db_1/"
	likes, needFilter, _ = buildTypePathFilter(
		[]string{deep},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeMachine)},
		true,
	)
	if !reflect.DeepEqual(likes, []string{"team!_1/1|mc!_1/"}) {
		t.Fatalf("deep likes = %v, want [team!_1/1|mc!_1/]", likes)
	}
	wantFilter := map[string][]string{"team_1/1|mc_1/": {deep}}
	if !reflect.DeepEqual(needFilter, wantFilter) {
		t.Fatalf("needFilter = %v, want %v", needFilter, wantFilter)
	}
}

// TestBuildTypePathFilter_UnalignedTargetSection 账号只授权到指定库（深层资源），按单类型 [22] 查询时
// 应回填账号路径上的库节点，且不串到其它分支
func TestBuildTypePathFilter_UnalignedTargetSection(t *testing.T) {
	accountTag := "tag1/2|instA/5|certB/22|dbC/"
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{accountTag},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeDb)},
		false,
	)
	if !reflect.DeepEqual(likes, []string{accountTag}) {
		t.Fatalf("likes = %v, want [%s]", likes, accountTag)
	}
	wantFilter := map[string][]string{accountTag: {accountTag}}
	if !reflect.DeepEqual(needFilter, wantFilter) {
		t.Fatalf("needFilter = %v, want %v", needFilter, wantFilter)
	}
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeDb {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeDb)
	}
}

// TestBuildTypePathFilter_UnalignedAncestorSection 账号只授权到库，按凭证类型 [5] 查询时
// 应回填账号路径上的凭证祖先节点（供祖先浏览）
func TestBuildTypePathFilter_UnalignedAncestorSection(t *testing.T) {
	accountTag := "tag1/2|instA/5|certB/22|dbC/"
	likes, needFilter, _ := buildTypePathFilter(
		[]string{accountTag},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeAuthCert)},
		false,
	)
	wantPrefix := "tag1/2|instA/5|certB/"
	if !reflect.DeepEqual(likes, []string{wantPrefix}) {
		t.Fatalf("likes = %v, want [%s]", likes, wantPrefix)
	}
	wantFilter := map[string][]string{wantPrefix: {accountTag}}
	if !reflect.DeepEqual(needFilter, wantFilter) {
		t.Fatalf("needFilter = %v, want %v", needFilter, wantFilter)
	}
}

// TestBuildTypePathFilter_UnalignedDescendantChain 账号只授权到实例/凭证，按库类型 [22] 查询时
// 应沿账号路径向下用类型链匹配其可达的库节点
func TestBuildTypePathFilter_UnalignedDescendantChain(t *testing.T) {
	likes, needFilter, appendTypes := buildTypePathFilter(
		[]string{"tag1/2|instA/"},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeDb)},
		false,
	)
	wantLikes := []string{"tag1/2|instA/22|%/", "tag1/2|instA/%/22|%/"}
	if !reflect.DeepEqual(likes, wantLikes) {
		t.Fatalf("instance-scoped likes = %v, want %v", likes, wantLikes)
	}
	if len(needFilter) != 0 {
		t.Fatalf("needFilter should be empty, got %v", needFilter)
	}
	if len(appendTypes) != 1 || appendTypes[0] != entity.TagTypeDb {
		t.Fatalf("appendTypes = %v, want [%v]", appendTypes, entity.TagTypeDb)
	}

	likes, _, _ = buildTypePathFilter(
		[]string{"tag1/2|instA/5|certB/"},
		[]entity.TypePath{entity.NewTypePaths(entity.TagTypeDb)},
		false,
	)
	wantLikes = []string{"tag1/2|instA/5|certB/22|%/", "tag1/2|instA/5|certB/%/22|%/"}
	if !reflect.DeepEqual(likes, wantLikes) {
		t.Fatalf("cert-scoped likes = %v, want %v", likes, wantLikes)
	}
}

// TestCodePathCanAccess 标签路径前缀权限判定，需保证不误匹配相似前缀
func TestCodePathCanAccess(t *testing.T) {
	cp := entity.CodePath("tag1/tag2/")
	if !cp.CanAccess("tag1/tag2/test/") {
		t.Fatal("拥有父级路径应可访问子路径")
	}
	if cp.CanAccess("tag1/") {
		t.Fatal("子路径不应反向授权父路径")
	}
	if cp.CanAccess("tag1/tag2x/") {
		t.Fatal("相似前缀不应误匹配")
	}
}

// type=0 的空/非法类型链不生成任何匹配条件（历史会拼出 0|%/ 恒不命中的模糊条件）
func TestBuildTypePathFilterSkipsInvalidTypeChain(t *testing.T) {
	likes, needFilter, appendTypes := buildTypePathFilter([]string{"tag1/"}, []entity.TypePath{entity.TypePath("0"), entity.TypePath("")}, false)
	if len(likes) != 0 || len(needFilter) != 0 || len(appendTypes) != 0 {
		t.Fatalf("invalid type chain must produce no filter: likes=%v needFilter=%v appendTypes=%v", likes, needFilter, appendTypes)
	}
}

// TestFilterByNeedFilterDeterministicUnion 多键命中时只要任一对应授权路径放行即保留，
// 不得依赖 map 遍历顺序把结果判成偶发丢失。
func TestFilterByNeedFilterDeterministicUnion(t *testing.T) {
	tags := []*dto.SimpleTagTree{
		{CodePath: "tag1/1|m1/5|ac1/22|db1/"},
		{CodePath: "tag1/1|m1/5|ac2/22|db2/"},
		{CodePath: "other/1|m2/5|ac3/22|db3/"},
	}
	otherGrant := "tag1/1|m1/5|ac0/22|db0/"
	needFilter := map[string][]string{
		"tag1/1|m1/":              {otherGrant},
		"tag1/1|m1/5|ac1/22|db1/": {"tag1/1|m1/5|ac1/22|db1/"},
		"tag1/1|m1/5|ac2/":        {otherGrant},
	}
	got := filterByNeedFilter(tags, needFilter)
	paths := make([]string, 0, len(got))
	for _, tag := range got {
		paths = append(paths, tag.CodePath)
	}
	want := []string{"tag1/1|m1/5|ac1/22|db1/", "other/1|m2/5|ac3/22|db3/"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("filterByNeedFilter = %v, want %v", paths, want)
	}
}

// TestCodePathBranchMatched 浏览型鉴权的双向前缀判定：
// 祖先授权与后代授权都算同一条分支，兄弟分支与相似前缀不得误放行
func TestCodePathBranchMatched(t *testing.T) {
	instance := []string{"tag1/2|instA/"}
	// 祖先方向：勾了标签/实例本身
	if !codePathBranchMatched([]string{"tag1/"}, instance) {
		t.Fatal("拥有父级标签应可浏览其下实例")
	}
	if !codePathBranchMatched(instance, instance) {
		t.Fatal("同一路径应放行")
	}
	// 后代方向：只勾了该实例下某个库记录（v1.12.5 后只判祖先会让这种账号展不开库列表）
	if !codePathBranchMatched([]string{"tag1/2|instA/5|acB/22|dbC/"}, instance) {
		t.Fatal("授权落在该实例子树内时应可浏览库列表")
	}
	// 反向不得无限上溯：只有另一个实例的授权时，不能枚举本实例
	if codePathBranchMatched([]string{"tag1/2|instA/5|acB/22|dbC/"}, []string{"tag1/2|instZ/"}) {
		t.Fatal("无关实例的授权不应互相命中")
	}
	if codePathBranchMatched([]string{"tag1/2|instA2/"}, instance) {
		t.Fatal("相似实例码不应误匹配")
	}
	if codePathBranchMatched(nil, instance) || codePathBranchMatched([]string{"tag1/"}, nil) {
		t.Fatal("任一侧无路径时必须判定为无权（fail-closed）")
	}
}
