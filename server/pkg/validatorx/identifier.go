package validatorx

import "regexp"

// SQL 标识符白名单：列名、表名等标识符无法参数化、会直接拼入 SQL 片段，
// 统一在公共校验包维护匹配规则，避免各模块各自复制正则
const (
	// IdentifierPattern 单段标识符：字母或下划线开头，后续仅字母数字下划线
	IdentifierPattern = `^[A-Za-z_][A-Za-z0-9_]*$`
	// QualifiedIdentifierPattern 单段或“表.列”两段的标识符
	QualifiedIdentifierPattern = `^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)?$`
)

var (
	identifierRegexp          = regexp.MustCompile(IdentifierPattern)
	qualifiedIdentifierRegexp = regexp.MustCompile(QualifiedIdentifierPattern)
)

// IsIdentifier 是否为合法的单段 SQL 标识符
func IsIdentifier(s string) bool {
	return identifierRegexp.MatchString(s)
}

// IsQualifiedIdentifier 是否为合法的单段或“a.b”两段 SQL 标识符
func IsQualifiedIdentifier(s string) bool {
	return qualifiedIdentifierRegexp.MatchString(s)
}
