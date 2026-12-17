package mssql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	mssqlparser "mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
)

var (
	mssqlQuoter = dbi.Quoter{
		IdentQuoting: mssqlparser.Config.IdentQuoting,
		IsReserved:   dbi.AlwaysReserve,
	}
)

var _ dbi.Dialect = (*MssqlDialect)(nil)
var _ dbi.TableRefFormatter = (*MssqlDialect)(nil)

type MssqlDialect struct {
	dbi.DefaultDialect

	di *dbi.DbInfo
}

// GetSQLParser 语法与标准SQL最接近，沿用pgsql解析器（见 sqlparser/mssql）。
// 但分页改写需使用 SQL Server 的 OFFSET-FETCH 语法，故由其包装一层。
func (md *MssqlDialect) GetSQLParser() sqlparser.SQLParser {
	// 唯一入口是类型零值：各方言不再暴露第二个「带 sql 的构造函数」，
	// 避免两套 Parse 形态并存（历史上 mssql 是 NewParser() 无参、其他方言是 NewParser(sql)）
	return new(mssqlparser.MssqlParser)
}

func (md *MssqlDialect) CopyTable(copy *dbi.DbCopyTable) error {
	msMetadata := md.di.Metadata()
	schema := md.di.Schema

	// 生成新表名,为老表明+_copy_时间戳
	newTableName := dbi.CopyTableNewName(copy.TableName)

	// 复制建表语句
	ddl, err := md.CopyTableDDL(copy.TableName, newTableName)
	if err != nil {
		return err
	}

	// 执行建表
	if _, err = md.di.Exec(ddl); err != nil {
		return err
	}
	if !copy.CopyData {
		return nil
	}

	columns, err := msMetadata.GetColumns(copy.TableName)
	if err != nil {
		return err
	}
	quote := md.Quoter().QuoteIdent
	columnNames := make([]string, 0, len(columns))
	hasIdentity := false
	for _, column := range columns {
		// 计算列/生成列不可显式插入；目标建表语句按同一规则重建为计算列
		if dbi.PreservableGeneratedColumn(column, DbTypeMssql) {
			continue
		}
		if column.AutoIncrement {
			hasIdentity = true
		}
		columnNames = append(columnNames, quote(column.ColumnName))
	}
	if len(columnNames) == 0 {
		return errorx.NewBizf("table [%s] has no insertable columns", copy.TableName)
	}
	columnSQL := strings.Join(columnNames, ",")
	targetRef := md.FormatTableRef(schema, newTableName)
	sourceRef := md.FormatTableRef(schema, copy.TableName)
	insertSQL := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s", targetRef, columnSQL, columnSQL, sourceRef)
	if !hasIdentity {
		_, err = md.di.Exec(insertSQL)
		return err
	}
	return md.execWithIdentityInsert(targetRef, insertSQL)
}

// execWithIdentityInsert 在同一连接会话内执行 SET IDENTITY_INSERT ON → INSERT → OFF。
// IDENTITY_INSERT 是会话级开关，而连接来自连接池、跨 Exec 可能落到不同连接，
// 必须在同一 *sql.Conn 上执行；无论写入成败都要关闭开关，避免会话状态泄漏给后续请求。
func (md *MssqlDialect) execWithIdentityInsert(tableRef, insertSQL string) error {
	conn, err := md.di.GetDb().Conn(context.Background())
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			logx.Errorf("close mssql connection failed: %v", closeErr)
		}
	}()
	ctx := context.Background()
	onSQL := "SET IDENTITY_INSERT " + tableRef + " ON"
	offSQL := "SET IDENTITY_INSERT " + tableRef + " OFF"
	if _, err := conn.ExecContext(ctx, onSQL); err != nil {
		return err
	}
	_, insertErr := conn.ExecContext(ctx, insertSQL)
	if _, offErr := conn.ExecContext(ctx, offSQL); offErr != nil {
		if insertErr != nil {
			return errors.Join(insertErr, offErr)
		}
		return offErr
	}
	return insertErr
}

func (md *MssqlDialect) CopyTableDDL(tableName string, newTableName string) (string, error) {
	if newTableName == "" {
		newTableName = tableName
	}
	metadata := md.di.Metadata()
	// 查询表名和表注释, 设置表注释
	tbs, err := metadata.GetTables(tableName)
	if err != nil {
		logx.Errorf("failed to get table, %s", tableName)
		return "", err
	}
	if len(tbs) < 1 {
		logx.Errorf("failed to get table, %s", tableName)
		return "", errorx.NewBizf("table [%s] not found", tableName)
	}
	tabInfo := &dbi.Table{
		TableName:    newTableName,
		TableComment: tbs[0].TableComment,
	}

	// 查询列信息
	columns, err := metadata.GetColumns(tableName)
	if err != nil {
		logx.Errorf("failed to get columns, %s", tableName)
		return "", err
	}

	sqlGener := md.GetSQLGenerator()
	sqlArr := sqlGener.GenTableDDL(*tabInfo, columns, true)

	// 设置索引
	indexes, err := metadata.GetTableIndex(tableName)
	if err != nil {
		logx.Errorf("failed to get indexes, %s", tableName)
		return "", err
	}
	indexDDL, err := sqlGener.GenIndexDDL(*tabInfo, indexes)
	if err != nil {
		return "", err
	}
	sqlArr = append(sqlArr, indexDDL...)
	return strings.Join(sqlArr, ";"), nil
}

func (md *MssqlDialect) Quoter() dbi.Quoter {
	return mssqlQuoter
}

// FormatTableRef 表引用的手写 SQL 形式：带连接默认架构前缀 [schema].[table]；schema 为空退化为 [table]。
func (md *MssqlDialect) FormatTableRef(schema, table string) string {
	quote := md.Quoter().QuoteIdent
	if schema != "" {
		return quote(schema) + "." + quote(table)
	}
	return quote(table)
}

func (md *MssqlDialect) GetDumpTxnWrapper() dbi.DumpTxnWrapper {
	return new(DumpTxnWrapper)
}

// GetSQLSplitter T-SQL切割器：[标识符]（]] 为转义右括号）、# 为临时表前缀而非注释符、BEGIN..END 块感知
func (md *MssqlDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(mssqlparser.Config)
}

func (md *MssqlDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: md.Quoter}, di: md.di}
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*mssqlparser.MssqlParser)(nil)
