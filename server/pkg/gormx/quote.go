package gormx

import (
	"strings"

	"gorm.io/gorm"
)

// QuoteIdent 用当前连接的 GORM 方言给标识符加引用符，仅用于保留字列名（key/table 等）不得不
// 拼进原生 SQL 文本、又无法用占位符或 clause.Column 表达标识符的场景。
//
// 实现直接委托给 GORM Dialector.QuoteTo：MySQL/SQLite 得到反引号、PostgreSQL 得到双引号，
// 新接入方言自动获得其原生引用规则，这里不按方言名写 if 分支。
func QuoteIdent(db *gorm.DB, ident string) string {
	if db == nil || db.Config == nil || db.Dialector == nil {
		return ident
	}
	var b strings.Builder
	db.Dialector.QuoteTo(&b, ident)
	return b.String()
}
