package clickhouse

import (
	"fmt"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	sqlparserch "mayfly-go/internal/db/dbm/sqlparser/clickhouse"
)

var _ dbi.Dialect = (*ClickHouseDialect)(nil)
var _ dbi.DeleteReconcileCapability = (*ClickHouseDialect)(nil)

type ClickHouseDialect struct {
	di *dbi.DbInfo
}

func (cd *ClickHouseDialect) Quoter() dbi.Quoter {
	return dbi.Quoter{
		IdentQuoting: sqlparserch.Config.IdentQuoting,
		IsReserved:   dbi.AlwaysReserve,
	}
}

func (cd *ClickHouseDialect) GetDumpTxnWrapper() dbi.DumpTxnWrapper {
	return new(dbi.DefaultDumpTxnWrapper)
}

// SupportsDeleteReconciliation ClickHouse 的 DELETE（ALTER TABLE ... DELETE）是异步 mutation，
// 不能保证语句返回即生效与影响行数可观测，不支持数据同步的删除对账语义。
func (cd *ClickHouseDialect) SupportsDeleteReconciliation() bool {
	return false
}

// GetSQLParser 使用 ClickHouse 自己的解析器：反引号引用符与 # / -- 行注释按 ClickhouseConfig
// 词法化（曾复用 pg 配置，导致 `col` 形态的表名列名提取失真）
func (cd *ClickHouseDialect) GetSQLParser() sqlparser.SQLParser {
	return new(sqlparserch.ClickhouseParser)
}

// GetSQLSplitter clickhouse 切割器：# 与 -- 均为行注释（-- 不要求后随空白），反引号为标识符引用符
func (cd *ClickHouseDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(sqlparserch.Config)
}

func (cd *ClickHouseDialect) CopyTable(copy *dbi.DbCopyTable) error {
	quote := cd.Quoter().QuoteIdent
	tableName := copy.TableName

	// 生成新表名，为老表名+_copy_时间戳
	newTableName := dbi.CopyTableNewName(tableName)

	// clickhouse不支持create table like，使用create table as复制表结构与引擎（不复制数据）
	if _, err := cd.di.Exec(fmt.Sprintf("create table %s as %s", quote(newTableName), quote(tableName))); err != nil {
		return err
	}

	if copy.CopyData {
		if _, err := cd.di.Exec(fmt.Sprintf("insert into %s select * from %s", quote(newTableName), quote(tableName))); err != nil {
			return err
		}
	}
	return nil
}

func (cd *ClickHouseDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: cd.Quoter}, dialect: cd}
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*sqlparserch.ClickhouseParser)(nil)
