package dbi

import (
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"time"
)

const (
	// -1. 无操作
	DuplicateStrategyNone = -1
	// 1. 忽略
	DuplicateStrategyIgnore = 1
	// 2. 更新
	DuplicateStrategyUpdate = 2
)

type DbCopyTable struct {
	Id        uint64 `json:"id"`
	Db        string `json:"db" `
	TableName string `json:"tableName"`
	CopyData  bool   `json:"copyData"` // 是否复制数据
}

// CopyTableNewName 复制表的新表名约定（源表名+_copy_时间戳）。
// 方言执行与 API 侧策略探针共用本函数，避免命名约定出现第二份实现；
// 时间戳后缀不影响策略结论（判定事实是语句类型与源表）
func CopyTableNewName(srcTable string) string {
	return srcTable + "_copy_" + time.Now().Format("20060102150405")
}

// SQLDialect SQL 文本层方言契约：标识符引用、解析/切割器、导出辅助等纯语法相关能力。
// Dialect 在此基础上再叠加表级操作（CopyTable、GetSQLGenerator）。
type SQLDialect interface {

	// Quoter sql关键字引用处理，如 table -> `table`、table -> "table"
	Quoter() Quoter

	// GetDumpTxnWrapper 导出辅助（各库 dump 包装差异）
	GetDumpTxnWrapper() DumpTxnWrapper

	// GetSQLParser 获取sql解析器
	GetSQLParser() sqlparser.SQLParser

	// GetSQLSplitter 获取sql切割器
	GetSQLSplitter() sqlparser.SQLSplitter
}

// Dialect 数据库方言：SQL 文本层能力（SQLDialect）+ 表级 SQL 生成/拷贝。
// 用于生成 sql、批量插入等各个数据库方言不一致的实现方式
type Dialect interface {
	SQLDialect

	// CopyTable 拷贝表
	CopyTable(copy *DbCopyTable) error

	// GetSQLGenerator 获取sql生成器
	GetSQLGenerator() SQLGenerator
}

// DefaultDialect SQLDialect 默认实现，若需要覆盖则由各个数据库 dialect 实现去覆盖重写
type DefaultDialect struct {
}

var _ (SQLDialect) = (*DefaultDialect)(nil)

func (dx *DefaultDialect) Quoter() Quoter {
	return DefaultQuoter
}

func (dd *DefaultDialect) GetDumpTxnWrapper() DumpTxnWrapper {
	return new(DefaultDumpTxnWrapper)
}

// GetSQLParser 获取默认sql解析器。
// dbi为通用层，不得依赖任何具体方言解析器（依赖倒置）：各方言必须显式覆写本方法
// 选择自身解析器（语法相近的方言可复用其它方言解析器，如mssql/sqlite沿用pgsql）；
// 未覆写时返回nil，调用处fail-fast暴露，避免新方言静默用错解析器
//
// 返回的 SQLParser 可能同时实现可选能力接口（PaginationRewriter / StatementClassifier），
// 调用方可通过 sqlparser.GetPaginationRewriter / GetStatementClassifier 检测。
func (pd *DefaultDialect) GetSQLParser() sqlparser.SQLParser {
	return nil
}

func (pd *DefaultDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return nil
}

// ImportBatchGuard 可选能力：方言可声明某条语句必须与紧随其后的语句在同一事务内执行，
// 批级导入提交不能落在两者之间（例如 PG 的 pg_advisory_xact_lock 与其后的 setval 构成
// 事务级临界区，跨提交拆开会释放咨询锁使并发校正失去保护）。
// 未实现该接口的方言按普通语句处理。
type ImportBatchGuard interface {
	// KeepImportBatchOpen 当前语句执行后是否不得立刻结束当前导入批次
	KeepImportBatchOpen(stmt string) bool
}

// TableRefFormatter 可选能力接口：方言如何把表名渲染为手写 SQL 中的完整引用形式。
// 多数方言只需 Quoter().QuoteIdent(table)；SQL Server 还需当前连接默认架构前缀
// （[schema].[table]），否则手写语句与生成语句可能指向不同架构下的同名表。
// 应用层经 QuoteTableRef 统一获取，不按 DbType 硬编码分支（开闭原则）。
type TableRefFormatter interface {
	// FormatTableRef 按方言规则返回带连接默认架构（schema）的表引用；schema 为空时退化为仅表名
	FormatTableRef(schema, table string) string
}

// QuoteTableRef 返回表在手写 SQL（冲突键探测/删除对账/数据校验等）中的引用形式。
// 方言实现 TableRefFormatter 时按其规则结合当前连接 schema 生成，否则退化为标识符引用。
func QuoteTableRef(conn *DbConn, table string) string {
	if conn == nil || conn.Info == nil {
		return table
	}
	dialect := conn.GetDialect()
	if formatter, ok := dialect.(TableRefFormatter); ok {
		return formatter.FormatTableRef(conn.Info.Schema, table)
	}
	return dialect.Quoter().QuoteIdent(table)
}

// DialectConfigOf 返回方言的 SQL 词法能力表（与解析/切割共用同一份 tokenizer.DialectConfig）。
// 方言或切割器缺失时回退标准 SQL 能力表，供按原词扫描的上层判定保持可用。
func DialectConfigOf(dialect SQLDialect) tokenizer.DialectConfig {
	if dialect == nil {
		return tokenizer.StdConfig
	}
	splitter := dialect.GetSQLSplitter()
	if splitter == nil {
		return tokenizer.StdConfig
	}
	return splitter.Config()
}
