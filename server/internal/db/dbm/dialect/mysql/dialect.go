package mysql

import (
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"time"
)

var (
	mysqlQuoter = dbi.Quoter{
		Prefix:     '`',
		Suffix:     '`',
		IsReserved: dbi.AlwaysReserve,
	}
)

var _ dbi.Dialect = (*MysqlDialect)(nil)

type MysqlDialect struct {
	dbi.DefaultDialect

	di *dbi.DbInfo
}

func (md *MysqlDialect) CopyTable(copy *dbi.DbCopyTable) error {
	quote := md.Quoter().QuoteIdent
	tableName := copy.TableName

	// 生成新表名,为老表明+_copy_时间戳
	newTableName := tableName + "_copy_" + time.Now().Format("20060102150405")

	// 复制表结构创建表
	if _, err := md.di.Exec(fmt.Sprintf("create table %s like %s", quote(newTableName), quote(tableName))); err != nil {
		return err
	}

	// 数据复制必须在本次请求内完成，失败时不能把“已建表”冒充“复制成功”。
	if copy.CopyData {
		if _, err := md.di.Exec(fmt.Sprintf("insert into %s select * from %s", quote(newTableName), quote(tableName))); err != nil {
			return err
		}
	}
	return nil
}

func (md *MysqlDialect) Quoter() dbi.Quoter {
	return mysqlQuoter
}

func (md *MysqlDialect) GetSQLParser() sqlparser.SQLParser {
	return new(mysql.MysqlParser)
}

// GetSQLSplitter mysql切割器：反斜杠转义 + # 行注释 + 反引号标识符 + 存储程序块感知
func (md *MysqlDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(tokenizer.MysqlConfig)
}

func (md *MysqlDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: md.Quoter}, Dialect: md}
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*mysql.MysqlParser)(nil)
