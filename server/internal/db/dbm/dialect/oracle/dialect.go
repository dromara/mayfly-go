package oracle

import (
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
)

var _ dbi.Dialect = (*OracleDialect)(nil)

var oracleQuoter = dbi.Quoter{
	IdentQuoting: oracle.Config.IdentQuoting,
	IsReserved:   dbi.AlwaysReserve,
}

type OracleDialect struct {
	dbi.DefaultDialect

	di *dbi.DbInfo
}

func (od *OracleDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{
		DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: od.Quoter},
		Dialect:             od,
		version:             od.di.Version,
	}
}

func (od *OracleDialect) GetSQLParser() sqlparser.SQLParser {
	return new(oracle.OracleParser)
}

func (od *OracleDialect) Quoter() dbi.Quoter {
	return oracleQuoter
}

// GetSQLSplitter oracle切割器：q'[..]' 替代引用字面量 + PL-SQL 过程块感知（反斜杠为普通字符）
func (od *OracleDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(oracle.Config)
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*oracle.OracleParser)(nil)
