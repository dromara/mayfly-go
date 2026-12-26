package dbi

import (
	"fmt"
	"io"
)

// DumpTxnWrapper 导出（dump）辅助方法：在数据行插入前后写方言特定的包装语句。
// 各库差异大（如 pg 不输出 BEGIN/COMMIT、mssql/dm 需 set identity_insert），故抽象为可选覆写点。
type DumpTxnWrapper interface {
	// BeforeInsert 每表数据插入开始前的前置输出
	BeforeInsert(writer io.Writer, tableName string) error

	// BeforeInsertSQL 生成每批insert语句前的前置语句（如mssql/dm的set identity_insert on）
	// - tableName为裸表名，由各方言helper自行quote（避免调用方使用源方言引用符）
	// - columns用于判断表是否含自增列（对无自增列的表set identity_insert会报错）
	BeforeInsertSQL(tableName string, columns []Column) string

	// AfterInsert 每表数据插入完成后的收尾输出
	AfterInsert(writer io.Writer, tableName string, columns []Column) error
}

// DefaultDumpTxnWrapper DumpTxnWrapper 默认实现：标准 BEGIN/COMMIT 包装，无前置语句。
type DefaultDumpTxnWrapper struct {
}

func (dd *DefaultDumpTxnWrapper) BeforeInsert(writer io.Writer, tableName string) error {
	_, err := writer.Write([]byte("BEGIN;\n"))
	return err
}

func (dd *DefaultDumpTxnWrapper) BeforeInsertSQL(tableName string, columns []Column) string {
	return ""
}

func (dd *DefaultDumpTxnWrapper) AfterInsert(writer io.Writer, tableName string, columns []Column) error {
	_, err := writer.Write([]byte("COMMIT;\n"))
	return err
}

// NoopDumpTxnWrapper 无事务包装实现：不输出 BEGIN/COMMIT，也无前置语句（导入方自管事务的方言共用）。
type NoopDumpTxnWrapper struct {
	DefaultDumpTxnWrapper
}

func (w *NoopDumpTxnWrapper) BeforeInsert(io.Writer, string) error { return nil }

func (w *NoopDumpTxnWrapper) AfterInsert(io.Writer, string, []Column) error { return nil }

// IdentityInsertDumpTxnWrapper 自增列插入包装：不输出 BEGIN/COMMIT，
// 含自增列的表在每批插入前后包 set identity_insert on/off（dm / mssql 共用）。
type IdentityInsertDumpTxnWrapper struct {
	NoopDumpTxnWrapper
	// Quoter 表名引用符：dm 用 DefaultQuoter，mssql 用方括号 quoter
	Quoter Quoter
}

var _ DumpTxnWrapper = (*IdentityInsertDumpTxnWrapper)(nil)

// NewIdentityInsertDumpTxnWrapper 创建自增列 dump 包装器。
func NewIdentityInsertDumpTxnWrapper(quoter Quoter) *IdentityInsertDumpTxnWrapper {
	return &IdentityInsertDumpTxnWrapper{Quoter: quoter}
}

// BeforeInsertSQL 仅含自增列的表才需要 set identity_insert on，否则方言报错。
func (w *IdentityInsertDumpTxnWrapper) BeforeInsertSQL(tableName string, columns []Column) string {
	if !HasIdentityColumn(columns) {
		return ""
	}
	return fmt.Sprintf("set identity_insert %s on;\n", w.Quoter.QuoteIdent(tableName))
}

// AfterInsert 与 BeforeInsertSQL 成对输出 off，否则会话保持 on 状态，后续含自增表的 on 语句会报错。
func (w *IdentityInsertDumpTxnWrapper) AfterInsert(writer io.Writer, tableName string, columns []Column) error {
	if !HasIdentityColumn(columns) {
		return nil
	}
	_, err := fmt.Fprintf(writer, "set identity_insert %s off;\n", w.Quoter.QuoteIdent(tableName))
	return err
}

// HasIdentityColumn 判断表是否包含自增列。
func HasIdentityColumn(columns []Column) bool {
	for _, col := range columns {
		if col.AutoIncrement {
			return true
		}
	}
	return false
}
