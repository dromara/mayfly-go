package mysql

import (
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/pkg/errorx"
)

var (
	mysqlQuoter = dbi.Quoter{
		IdentQuoting: mysql.Config.IdentQuoting,
		IsReserved:   dbi.AlwaysReserve,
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
	newTableName := dbi.CopyTableNewName(tableName)

	// 复制表结构创建表
	if _, err := md.di.Exec(fmt.Sprintf("create table %s like %s", quote(newTableName), quote(tableName))); err != nil {
		return err
	}

	// 数据复制必须在本次请求内完成，失败时不能把“已建表”冒充“复制成功”。
	if copy.CopyData {
		columns, err := md.di.Metadata().GetColumns(tableName)
		if err != nil {
			return err
		}
		columnNames := mysqlInsertableColumns(columns, quote)
		if len(columnNames) == 0 {
			return errorx.NewBizf("table [%s] has no insertable columns", tableName)
		}
		columnList := strings.Join(columnNames, ", ")
		if _, err := md.di.Exec(fmt.Sprintf("insert into %s (%s) select %s from %s",
			quote(newTableName), columnList, columnList, quote(tableName))); err != nil {
			return err
		}
	}
	return nil
}

// mysqlInsertableColumns 返回可显式插入的列名清单：生成列（VIRTUAL/STORED GENERATED）的值由目标表按表达式重算，
// 不可显式插入（MySQL 报 Error 3105），必须从 INSERT ... SELECT 的列清单剔除；显式列清单也避免列序/数量失配。
func mysqlInsertableColumns(columns []dbi.Column, quote func(string) string) []string {
	columnNames := make([]string, 0, len(columns))
	for _, column := range columns {
		if column.IsGenerated {
			continue
		}
		columnNames = append(columnNames, quote(column.ColumnName))
	}
	return columnNames
}

func (md *MysqlDialect) Quoter() dbi.Quoter {
	return mysqlQuoter
}

func (md *MysqlDialect) GetSQLParser() sqlparser.SQLParser {
	return new(mysql.MysqlParser)
}

// GetSQLSplitter mysql切割器：反斜杠转义 + # 行注释 + 反引号标识符 + 存储程序块感知
func (md *MysqlDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(mysql.Config)
}

func (md *MysqlDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: md.Quoter}, Dialect: md}
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*mysql.MysqlParser)(nil)
