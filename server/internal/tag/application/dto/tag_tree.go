package dto

import (
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/utils/collx"
	"sort"
	"strings"
)

// 保存资源标签参数
type SaveResourceTag struct {
	ParentTagCodePaths []string // 关联标签，空数组则为删除该资源绑定的标签

	ResourceTag *ResourceTag // 资源标签信息
}

type ResourceTag struct {
	Code string
	Type entity.TagType
	Name string

	Children []*ResourceTag // 子资源标签
}

type DelResourceTag struct {
	Id           uint64
	ResourceCode string
	ResourceType entity.TagType
}

type SimpleTagTree struct {
	Id       uint64         `json:"id"`
	Type     entity.TagType `json:"type"`     // 类型： -1.普通标签； 其他值则为对应的资源类型
	Code     string         `json:"code"`     // 标识编码, 若类型不为-1，则为对应资源编码
	CodePath string         `json:"codePath"` // 标识路径，tag1/tag2/tagType1|tagCode/tagType2|yyycode/，非普通标签类型段含有标签类型
	Name     string         `json:"name"`     // 名称
	Remark   string         `json:"remark"`
	Root     bool           `json:"-" gorm:"-"`
}

func (pt *SimpleTagTree) IsRoot() bool {
	return entity.CodePath(pt.CodePath).IsRoot()
}

// GetParentPath 获取父标签路径, 如CodePath = test/test1/test2/  -> test/test1/
func (pt *SimpleTagTree) GetParentPath() string {
	return string(entity.CodePath(pt.CodePath).GetParent(0))
}

type SimpleTagTrees []*SimpleTagTree

// GetCodes 获取code数组
func (ts SimpleTagTrees) GetCodes() []string {
	// resouce code去重
	code2Resource := collx.ArrayToMap[*SimpleTagTree, string](ts, func(val *SimpleTagTree) string {
		return val.Code
	})

	return collx.MapKeys(code2Resource)
}

// GetCodePaths 获取codePath数组
func (ts SimpleTagTrees) GetCodePaths() []string {
	// codepath去重
	codepath2Resource := collx.ArrayToMap[*SimpleTagTree, string](ts, func(val *SimpleTagTree) string {
		return val.CodePath
	})

	return collx.MapKeys(codepath2Resource)
}

// GetAuthCertHosts 从账号可见标签节点提取授权凭证可见范围：凭证编码 -> 宿主资源编码列表（小写去重升序）。
// 凭证节点直接挂于宿主资源节点下，宿主编码取 codePath 倒数第二段（AuthCertHostCode）。
func (ts SimpleTagTrees) GetAuthCertHosts() map[string][]string {
	sets := make(map[string]map[string]struct{})
	for _, tag := range ts {
		if tag == nil || tag.Type != entity.TagTypeAuthCert || tag.Code == "" {
			continue
		}
		hostCode := entity.AuthCertHostCode(tag.CodePath)
		if hostCode == "" {
			continue
		}
		code := strings.ToLower(tag.Code)
		if sets[code] == nil {
			sets[code] = make(map[string]struct{})
		}
		sets[code][hostCode] = struct{}{}
	}
	out := make(map[string][]string, len(sets))
	for code, set := range sets {
		hosts := make([]string, 0, len(set))
		for host := range set {
			hosts = append(hosts, host)
		}
		sort.Strings(hosts)
		out[code] = hosts
	}
	return out
}
