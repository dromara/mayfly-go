package entity

import (
	"fmt"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
	"gorm.io/gorm"
)

// t_tag_tree 列宽约束（投影守卫直接引用，避免 50/700 等魔法数字散落）
const (
	// TagTreeCodeMaxLen code 列最大 Unicode 字符数
	TagTreeCodeMaxLen = 50
	// TagTreeNameMaxLen name 列最大 Unicode 字符数
	TagTreeNameMaxLen = 50
	// TagTreeRemarkMaxLen remark 列最大 Unicode 字符数
	TagTreeRemarkMaxLen = 255
	// TagTreeCodePathMaxLen code_path 列最大 Unicode 字符数
	TagTreeCodePathMaxLen = 700
)

// 标签树
type TagTree struct {
	model.Model

	Type     TagType `json:"type" gorm:"not null;default:-1;comment:类型： -1.普通标签； 1机器  2db 3redis 4mongo"`        // 类型： -1.普通标签； 其他值则为对应的资源类型
	Code     string  `json:"code" gorm:"not null;size:50;index:idx_tag_code;comment:标识符"`                        // 标识编码, 若类型不为-1，则为对应资源编码
	CodePath string  `json:"codePath" gorm:"not null;size:700;index:idx_tag_code_path,length:255;comment:标识符路径"` // 标识路径，tag1/tag1/tagType1|tagCode/tagType2|yyycode/，非普通标签类型段含有标签类型
	Name     string  `json:"name" gorm:"size:50;comment:名称"`                                                     // 名称
	Remark   string  `json:"remark" gorm:"size:255;"`                                                            // 备注说明
}

// BeforeSave 将标识码与标识路径归一为小写：小写是 code_path 协议的唯一规范形态，
// 前缀检索直接命中 idx_tag_code_path，不再维护小写派生列
func (t *TagTree) BeforeSave(*gorm.DB) error {
	if t.Code != "" {
		t.Code = strings.ToLower(t.Code)
	}
	if t.CodePath != "" {
		t.CodePath = strings.ToLower(t.CodePath)
	}
	return nil
}

type TagType int8

const (
	// 标识路径分隔符
	CodePathSeparator = "/"
	// 标签路径资源段分隔符
	CodePathResourceSeparator = "|"

	TagTypeTag        TagType = -1
	TagTypeMachine    TagType = TagType(consts.ResourceTypeMachine)
	TagTypeDbInstance TagType = TagType(consts.ResourceTypeDbInstance) // 数据库实例
	TagTypeEsInstance TagType = TagType(consts.ResourceTypeEsInstance) // es实例
	TagTypeRedis      TagType = TagType(consts.ResourceTypeRedis)
	TagTypeMongo      TagType = TagType(consts.ResourceTypeMongo)
	TagTypeAuthCert   TagType = TagType(consts.ResourceTypeAuthCert) // 授权凭证类型
	TagTypeContainer  TagType = TagType(consts.ResourceTypeContainer)
	TagTypeMqKafka    TagType = TagType(consts.ResourceTypeMqKafka)
	TagTypeMilvus     TagType = TagType(consts.ResourceTypeMilvus)

	TagTypeDb TagType = TagType(consts.ResourceTypeDbName) // 数据库名
)

// 资源关联的标签信息
type ResourceTag struct {
	TagId    uint64 `json:"tagId" gorm:"-"`
	CodePath string `json:"codePath" gorm:"-"` // 标签路径
}

func (r *ResourceTag) SetTagInfo(rt ResourceTag) {
	r.CodePath = rt.CodePath
	r.TagId = rt.TagId
}

// 资源标签列表
type ResourceTags struct {
	Tags []ResourceTag `json:"tags" gorm:"-"`
}

func (r *ResourceTags) SetTagInfo(rt ResourceTag) {
	if r.Tags == nil {
		r.Tags = make([]ResourceTag, 0)
	}
	r.Tags = append(r.Tags, rt)
}

// CodePath 标签编号路径 如: tag1/tag2/resourceType1|xxxcode/resourceType2|yyycode/
type CodePath string

// GetTag 获取标签段路径，不获取对应资源相关路径
func (codePath CodePath) GetTag() CodePath {
	// 以 资源分隔符"|" 符号对字符串进行分割
	parts := strings.Split(string(codePath), CodePathResourceSeparator)
	if len(parts) < 2 {
		return codePath
	}

	// 从分割后的第一个子串中提取所需部分
	substringBeforeNumber := parts[0]

	// 找到最后一个 "/" 的位置
	lastSlashIndex := strings.LastIndex(substringBeforeNumber, CodePathSeparator)

	// 如果找到最后一个 "/" 符号，则截取子串
	if lastSlashIndex != -1 {
		return CodePath(substringBeforeNumber[:lastSlashIndex+1])
	}

	return codePath
}

// GetParent 获取父标签编号路径, 如CodePath = test/test1/test2/  -> parentLevel = 0 => test/test1/  parentLevel = 1 => test/
// 空路径或向上层级越过根路径时返回空串
func (cp CodePath) GetParent(parentLevel int) CodePath {
	// 去除末尾的斜杠
	codePath := strings.TrimSuffix(string(cp), CodePathSeparator)
	if codePath == "" {
		return ""
	}
	if parentLevel < 0 {
		parentLevel = 0
	}

	paths := strings.Split(codePath, CodePathSeparator)
	// 保留段数 = 总段数 - (parentLevel + 1)；无剩余段说明已越过根路径
	keep := len(paths) - parentLevel - 1
	if keep <= 0 {
		return ""
	}
	return CodePath(strings.Join(paths[:keep], CodePathSeparator) + CodePathSeparator)
}

// IsRoot 判断是否为单段根路径（普通标签仅一层，如 tag1/）
func (cp CodePath) IsRoot() bool {
	return len(cp.GetPathSections()) == 1
}

// GetPathSections 根据标签编号路径获取路径段落；空路径返回 nil
func (cp CodePath) GetPathSections() PathSections {
	codePath := string(cp)
	codePath = strings.TrimSuffix(codePath, CodePathSeparator)
	if codePath == "" {
		return nil
	}
	var sections PathSections

	codes := strings.Split(codePath, CodePathSeparator)
	path := ""
	for _, code := range codes {
		path += code + CodePathSeparator

		typeAndCode := strings.Split(code, CodePathResourceSeparator)
		var tagType TagType
		var tagCode string

		if len(typeAndCode) < 2 {
			tagType = TagTypeTag
			tagCode = typeAndCode[0]
		} else {
			tagType = TagType(cast.ToInt(typeAndCode[0]))
			tagCode = typeAndCode[1]
		}

		sections = append(sections, &PathSection{
			Type: tagType,
			Code: tagCode,
			Path: path,
		})
	}

	return sections
}

// GetCode 从codePath中提取指定标签类型的code
// 如：codePath = tag1/tag2/1|xxxcode/11|yyycode/,  tagType = 1 -> xxxcode,  tagType = 11 -> yyycode
func (cp CodePath) GetCode(tagType TagType) string {
	type2Section := collx.ArrayToMap(cp.GetPathSections(), func(section *PathSection) TagType {
		return section.Type
	})
	section := type2Section[tagType]
	if section == nil {
		return ""
	}
	return section.Code
}

// GetAllPath 根据codePath获取所有相关的标签codePath，如 test1/test2/ -> test1/  test1/test2/
func (cp CodePath) GetAllPath() []string {
	return collx.ArrayMap(cp.GetPathSections(), func(section *PathSection) string {
		return section.Path
	})
}

// CanAccess 判断该标签路径是否允许访问操作指定标签路径，即是否为指定标签路径的父级路径。cp通常为用户拥有的标签路径
//
//	cp = tag1/tag2/  codePath = tag1/tag2/test/  -> true
//	cp = tag1/tag2/  codePath = tag1/ -> false
//
// 空路径不构成任何前缀授权（避免空字符串成为匹配全部路径的前缀）
func (cp CodePath) CanAccess(codePath string) bool {
	if cp == "" || codePath == "" {
		return false
	}
	return strings.HasPrefix(codePath, string(cp))
}

// AppendResource 在路径末尾追加资源段（type|code/），资源段协议的统一构建入口，
// 避免各方以 Sprintf 手拼协议格式导致分隔符变更时多处遗漏
func (cp CodePath) AppendResource(tagType TagType, code string) CodePath {
	return CodePath(string(cp) + fmt.Sprintf("%d%s%s%s", tagType, CodePathResourceSeparator, code, CodePathSeparator))
}

// AppendTag 在路径末尾追加普通标签段（code/），与 AppendResource 共同收口路径协议拼接
func (cp CodePath) AppendTag(code string) CodePath {
	return CodePath(string(cp) + code + CodePathSeparator)
}

// PathSection 标签路径段
type PathSection struct {
	Type TagType `json:"type"` // 类型： -1.普通标签； 其他值则为对应的资源类型
	Code string  `json:"code"` // 编码, 若类型不为-1，则为对应资源编码
	Path string  `json:"path"` // 当前路径段对应的完整编号路径
}

type PathSections []*PathSection // 标签段数组

// ToCodePath 转为codePath；空段落返回空串
func (tps PathSections) ToCodePath() string {
	if len(tps) == 0 {
		return ""
	}
	return strings.Join(collx.ArrayMap(tps, func(tp *PathSection) string {
		if tp.Type == TagTypeTag {
			return tp.Code
		}
		return fmt.Sprintf("%d%s%s", tp.Type, CodePathResourceSeparator, tp.Code)
	}), CodePathSeparator) + CodePathSeparator
}

// AuthCertHostCode 从凭证标签节点 codePath 中提取宿主资源编码（倒数第二段编码，归一小写）。
// 凭证节点直接挂于宿主资源节点下；非凭证末段或缺少宿主段时返回空串。
func AuthCertHostCode(codePath string) string {
	sections := CodePath(codePath).GetPathSections()
	if len(sections) < 2 || sections[len(sections)-1].Type != TagTypeAuthCert {
		return ""
	}
	return strings.ToLower(sections[len(sections)-2].Code)
}

// GetCodesByCodePaths 从codePaths中提取指定标签类型的所有tagCode并去重
// 如：codePaths = tag1/tag2/1|xxxcode/11|yyycode/,  tagType = 1 -> xxxcode,  tagType = 11 -> yyycode
func GetCodesByCodePaths(tagType TagType, codePaths ...string) []string {
	var codes []string
	for _, codePath := range codePaths {
		code := CodePath(codePath).GetCode(tagType)
		if code == "" {
			continue
		}
		codes = append(codes, code)
	}

	return collx.ArrayDeduplicate[string](codes)
}
