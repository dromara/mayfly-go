package application

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/domain/entity"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
)

// 标签投影层：把核心内置凭证节点与各 TagNodeProvider 组装的描述符树，
// 统一校验后投影为 tag 领域 ResourceTag 树（权限节点只由后端 provider + 投影守卫决定）。

// maxProjectedTagNodeDepth 递归安全上限（防御性护栏，不是业务层级限制）：
// 标签树不设固定业务层数，资源子树可按需任意层展开；真实深度由 codePath ≤ TagTreeCodePathMaxLen(700)
// 自然约束（资源段最短 `1|a/` 4 字符）。本上限只兜底父标签路径为空（跳过 codePath 长度校验）
// 或 provider 构造异常深链时耗尽调用栈。
const maxProjectedTagNodeDepth = 256

// BuildCertNodeDescriptors 把有效凭证集合转成标签子树的凭证节点（显示名优先用户名，回落凭证名）。
//
// 凭证节点的 code/name 口径只有一处实现，各类型 provider 复用，避免「实例 → 凭证」子树的
// 节点命名在类型之间分叉。
func BuildCertNodeDescriptors(certs []*tagentity.ResourceAuthCert) []*TreeNodeDescriptor {
	return buildCertNodeDescriptors(certs, nil)
}

// buildCertNodeDescriptors 带公共引用显示名解析的凭证节点构建：publicNames 的 key 为被引用
// 公共凭证编码（小写），命中时优先用作显示名，避免把内部引用编码展示到标签树。
func buildCertNodeDescriptors(certs []*tagentity.ResourceAuthCert, publicNames map[string]string) []*TreeNodeDescriptor {
	if len(certs) == 0 {
		return nil
	}
	out := make([]*TreeNodeDescriptor, 0, len(certs))
	for _, ac := range certs {
		if ac == nil || ac.Code == "" {
			continue
		}
		display := strings.TrimSpace(ac.Username)
		if ac.CiphertextType == tagentity.AuthCertCiphertextTypePublic {
			refCode := strings.TrimSpace(ac.Ciphertext)
			if refCode == "" {
				refCode = strings.TrimSpace(ac.Username)
			}
			if name := publicNames[strings.ToLower(refCode)]; name != "" {
				display = name
			}
		}
		if display == "" {
			display = ac.Code
		}
		out = append(out, &TreeNodeDescriptor{
			Type: int8(tagentity.TagTypeAuthCert),
			Code: ac.Code,
			Name: display,
		})
	}
	return out
}

// orderedTagNodeProviders 返回按 (order, key) 升序排列的 provider 引用（不复制 lazy，保证 factory 只实例化一次）。
func orderedTagNodeProviders(rt *typeRuntime) []*tagNodeProviderReg {
	if rt == nil || len(rt.tagNodeProviders) == 0 {
		return nil
	}
	refs := make([]*tagNodeProviderReg, len(rt.tagNodeProviders))
	copy(refs, rt.tagNodeProviders)
	sortTagNodeProviders(refs)
	return refs
}

// buildResourceTagTree 构建资源标签子树：核心内置凭证节点 + 各 TagNodeProvider 聚合，
// 随后执行投影守卫并转换为 tag 领域 ResourceTag 树。任一步失败返回错误（资源保存事务整体回滚）。
// publicNames 为公共引用凭证（编码 -> 被引用公共凭证可读名），用于替换凭证节点的显示名。
func buildResourceTagTree(ctx context.Context, rt *typeRuntime, r *entity.Resource, certs []*tagentity.ResourceAuthCert, publicNames map[string]string, parentPaths []string) (*tagdto.ResourceTag, error) {
	root := &TreeNodeDescriptor{Type: r.Type, Code: r.Code, Name: r.Name}
	expectedRoot := TreeNodeDescriptor{Type: r.Type, Code: r.Code, Name: r.Name}
	root.Children = buildCertNodeDescriptors(certs, publicNames)
	host := &TagNodeHost{Root: root}
	for _, reg := range orderedTagNodeProviders(rt) {
		p := reg.provider.get()
		if p == nil {
			continue
		}
		if err := p.BuildNodes(ctx, r, host); err != nil {
			return nil, fmt.Errorf("tag node provider %q: %w", reg.key, err)
		}
	}
	// provider 只能向 host.Root 下追加节点，替换根指针属于契约违约：与修改根字段一样 fail-closed
	if host.Root != root {
		return nil, errorx.NewBiz("resource tag root replaced by tag node provider")
	}
	return projectResourceTags(host.Root, expectedRoot, parentPaths)
}

// projectResourceTags 把 provider 组装后的描述符树投影为 tag 领域 ResourceTag 树，并执行投影守卫（fail-closed）。
//
// 守卫项：
//  1. 根身份不可篡改（root 的 Type/Code/Name 必须与 expectedRoot 一致）；
//  2. 节点 Type > 0 且 consts.IsResourceType 已登记；
//  3. 节点 Code 非空、不含 "/" 与 "|"、Unicode 字符数 ≤ TagTreeCodeMaxLen；
//  4. 有效显示名（Name 空回落 Code）Unicode 字符数 ≤ TagTreeNameMaxLen；
//  5. 同一父节点下 (Type, Code) 不得重复；
//  6. 同一节点指针不得在树中多处复用或指回祖先（防环与防重复 codePath 分支），递归深度 ≤ maxProjectedTagNodeDepth；
//     不设固定业务层级：状态与编码合法的前提下，资源子树可任意层展开；
//  7. 对每个父标签路径逐层 AppendResource 累加后 codePath 最大 Unicode 字符数 ≤ TagTreeCodePathMaxLen
//     （父标签路径列表为空表示本次是清除关联，跳过长度判断）。
//
// 空 children 投影为 nil（SaveResourceTag 空子树语义）。
func projectResourceTags(root *TreeNodeDescriptor, expectedRoot TreeNodeDescriptor, parentPaths []string) (*tagdto.ResourceTag, error) {
	if root == nil {
		return nil, errorx.NewBiz("resource tag root is nil")
	}
	if root.Type != expectedRoot.Type || root.Code != expectedRoot.Code || root.Name != expectedRoot.Name {
		return nil, errorx.NewBizf(
			"resource tag root modified by tag node provider: got (type=%d code=%q name=%q), want (type=%d code=%q name=%q)",
			root.Type, root.Code, root.Name, expectedRoot.Type, expectedRoot.Code, expectedRoot.Name)
	}
	return projectTagNode(root, 0, parentPaths, make(map[*TreeNodeDescriptor]struct{}))
}

// projectTagNode 递归校验并投影单个节点（depth 自资源根 0 起算；visited 记录已入树节点指针）
func projectTagNode(node *TreeNodeDescriptor, depth int, parentCodePaths []string, visited map[*TreeNodeDescriptor]struct{}) (*tagdto.ResourceTag, error) {
	if node == nil {
		return nil, errorx.NewBiz("resource tag node is nil")
	}
	if depth > maxProjectedTagNodeDepth {
		return nil, errorx.NewBizf(
			"resource tag node depth %d exceeds safety limit %d (type=%d code=%q)",
			depth, maxProjectedTagNodeDepth, node.Type, node.Code)
	}
	// 资源段编码协议统一小写（与 toTags 落库口径一致）：先归一再做守卫与同级唯一判定，
	// 避免仅大小写不同的同一编码绕过唯一检查后落成同一 codePath
	node.Code = strings.ToLower(strings.TrimSpace(node.Code))
	// 节点指针复用或指回祖先会无限递归，并把同一 codePath 分支重复展开进标签树
	if _, dup := visited[node]; dup {
		return nil, errorx.NewBizf("resource tag node (%d,%q) is shared or cyclic", node.Type, node.Code)
	}
	visited[node] = struct{}{}
	if err := validateProjectedNode(node); err != nil {
		return nil, err
	}
	codePaths := appendProjectedCodePaths(parentCodePaths, node.Type, node.Code)
	for _, cp := range codePaths {
		if n := utf8.RuneCountInString(cp); n > tagentity.TagTreeCodePathMaxLen {
			return nil, errorx.NewBizf(
				"resource tag node codePath length %d exceeds limit %d (type=%d code=%q)",
				n, tagentity.TagTreeCodePathMaxLen, node.Type, node.Code)
		}
	}
	tag := &tagdto.ResourceTag{
		Code: node.Code,
		Type: tagentity.TagType(node.Type),
		Name: node.Name,
	}
	if len(node.Children) == 0 {
		return tag, nil
	}
	seen := make(map[projectedNodeKey]bool, len(node.Children))
	children := make([]*tagdto.ResourceTag, 0, len(node.Children))
	for _, child := range node.Children {
		if child == nil {
			return nil, errorx.NewBizf("resource tag node (%d,%q) has nil child", node.Type, node.Code)
		}
		child.Code = strings.ToLower(strings.TrimSpace(child.Code))
		key := projectedNodeKey{Type: child.Type, Code: child.Code}
		if seen[key] {
			return nil, errorx.NewBizf(
				"duplicate resource tag node (%d,%q) under (%d,%q)",
				child.Type, child.Code, node.Type, node.Code)
		}
		seen[key] = true
		childTag, err := projectTagNode(child, depth+1, codePaths, visited)
		if err != nil {
			return nil, err
		}
		children = append(children, childTag)
	}
	tag.Children = children
	return tag, nil
}

type projectedNodeKey struct {
	Type int8
	Code string
}

// validateProjectedNode 校验节点类型、编码与有效显示名约束
func validateProjectedNode(node *TreeNodeDescriptor) error {
	if node.Type <= 0 || !consts.IsResourceType(node.Type) {
		return errorx.NewBizf("invalid resource tag node type %d (code=%q)", node.Type, node.Code)
	}
	if node.Code == "" {
		return errorx.NewBizf("resource tag node code cannot be empty (type=%d)", node.Type)
	}
	if strings.ContainsAny(node.Code, "/|") {
		return errorx.NewBizf("resource tag node code %q cannot contain '/' or '|'", node.Code)
	}
	if n := utf8.RuneCountInString(node.Code); n > tagentity.TagTreeCodeMaxLen {
		return errorx.NewBizf(
			"resource tag node code %q length %d exceeds limit %d",
			node.Code, n, tagentity.TagTreeCodeMaxLen)
	}
	name := node.Name
	if name == "" {
		name = node.Code
	}
	if n := utf8.RuneCountInString(name); n > tagentity.TagTreeNameMaxLen {
		return errorx.NewBizf(
			"resource tag node name %q length %d exceeds limit %d",
			name, n, tagentity.TagTreeNameMaxLen)
	}
	return nil
}

// appendProjectedCodePaths 按 tag 协议把当前节点的资源段追加到每条父标签路径后；
// 父标签路径为空（本次是清除标签关联）时返回空切片，后续长度检查自然跳过。
func appendProjectedCodePaths(parentPaths []string, tagType int8, code string) []string {
	if len(parentPaths) == 0 {
		return nil
	}
	out := make([]string, 0, len(parentPaths))
	for _, parent := range parentPaths {
		out = append(out, string(tagentity.CodePath(parent).AppendResource(tagentity.TagType(tagType), code)))
	}
	return out
}
