package dbi

import (
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// stubDialect 测试用完整Dialect实现（复用DefaultDialect的Quoter等默认实现，仅补齐剩余接口方法）
type stubDialect struct {
	DefaultDialect
}

func (d *stubDialect) CopyTable(copy *DbCopyTable) error { return nil }
func (d *stubDialect) GetSQLGenerator() SQLGenerator     { return nil }
func (d *stubDialect) GetSQLParser() sqlparser.SQLParser { return d.DefaultDialect.GetSQLParser() }
func (d *stubDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(tokenizer.StdConfig)
}

var _ Dialect = (*stubDialect)(nil)

func newStubDialect() *stubDialect { return &stubDialect{} }
