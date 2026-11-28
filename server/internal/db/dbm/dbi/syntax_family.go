package dbi

import "sync"

var (
	syntaxFamilyMu sync.RWMutex
	syntaxFamilies = make(map[DbType]string)
)

// RegisterSyntaxFamily 登记数据库的语法兼容族。精确 DbType 仍保留厂商/版本身份，
// 兼容族只用于判断 SQL 语法能否安全复用，不替代精确身份。
func RegisterSyntaxFamily(dbType DbType, family string) {
	if dbType == "" || family == "" {
		return
	}
	syntaxFamilyMu.Lock()
	defer syntaxFamilyMu.Unlock()
	if previous, ok := syntaxFamilies[dbType]; ok && previous != family {
		panic("dbi: duplicate syntax family registration for " + string(dbType))
	}
	syntaxFamilies[dbType] = family
}

// SameSyntaxFamily 判断两个数据库是否声明了同一语法兼容族；未登记时退化为精确身份比较。
func SameSyntaxFamily(left, right DbType) bool {
	if left == right {
		return true
	}
	syntaxFamilyMu.RLock()
	defer syntaxFamilyMu.RUnlock()
	leftFamily, leftOK := syntaxFamilies[left]
	rightFamily, rightOK := syntaxFamilies[right]
	return leftOK && rightOK && leftFamily == rightFamily
}
