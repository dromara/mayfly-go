package entity

import (
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
)

type TypePath string

// ToTagTypes 转为路径对应的TagType数组
func (t TypePath) ToTagTypes() []TagType {
	return collx.ArrayMap(strings.Split(string(t), CodePathSeparator), func(val string) TagType { return TagType(cast.ToInt8(val)) })
}

// NewTypePaths
func NewTypePaths(types ...TagType) TypePath {
	return TypePath(strings.Join(collx.ArrayMap[TagType, string](types, func(val TagType) string { return cast.ToString(int8(val)) }), CodePathSeparator))
}

type TagTreeQuery struct {
	model.PageParam
	model.Model

	Ids           []uint64
	Types         []TagType
	TypePaths     []TypePath // 类型路径。如 machineType/authcertType，即获取机器下的授权凭证
	Codes         []string
	CodePaths     []string // 标识路径
	Name          string   `json:"name"` // 名称
	CodePathLikes []string // codePath 模糊匹配模式（可含 % 通配符，内部按模式直接匹配）
	// CodePathPrefixes codePath 字面前缀（自动转义 LIKE 通配符，按字面匹配前缀）
	CodePathPrefixes []string
	// VisibleChainPaths 可见链约束：仅返回与这些授权路径位于同一路径链上的节点（自身/祖先/后代），
	// 由 ListVisibleByQuery 注入并下推到 SQL，不对外暴露
	VisibleChainPaths []string

	GetAllChildren bool // 是否获取所有子节点
}

// CodePathPrefixLikeExpr codePath 字面前缀查询表达式（配合 ESCAPE '!' 按字面匹配）：
// code_path 规范小写，前缀匹配直接命中 idx_tag_code_path
const CodePathPrefixLikeExpr = "code_path LIKE ? ESCAPE '!'"

// likeLiteralEscaper 把字面片段转义为 SQL LIKE（ESCAPE '!'）字面量
var likeLiteralEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// EscapeLikeLiteral 转义 LIKE 模式中的字面片段（保护 _ % ! 不被打成通配/转义符）
func EscapeLikeLiteral(v string) string {
	return likeLiteralEscaper.Replace(v)
}

// CodePathPrefixPattern 把 codePath 前缀转为 LIKE 模式（小写化 + 字面通配符转义 + 末尾前缀通配 %）
func CodePathPrefixPattern(prefix string) string {
	return strings.ToLower(EscapeLikeLiteral(prefix)) + "%"
}

type TeamQuery struct {
	model.PageParam
	model.Model

	Name string `json:"name" form:"name"` // 团队名称
}
