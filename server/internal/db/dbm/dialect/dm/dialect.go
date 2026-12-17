package dm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/dm"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
)

var _ dbi.Dialect = (*DMDialect)(nil)

// dmIdentifierLimit 达梦标识符最大字节数（超长会被服务端拒绝或截断）。
const dmIdentifierLimit = 128

var dmQuoter = dbi.Quoter{
	IdentQuoting: dm.Config.IdentQuoting,
	IsReserved:   dbi.AlwaysReserve,
}

type DMDialect struct {
	dbi.DefaultDialect

	di *dbi.DbInfo
}

func (dd *DMDialect) CopyTable(copy *dbi.DbCopyTable) error {
	tableName := copy.TableName
	metadata := dd.di.Metadata()

	// 生成新表名,为老表明+_copy_时间戳
	newTableName := dbi.CopyTableNewName(tableName)

	// 按元数据 + 方言生成器直接产出新表 DDL（与 GetTableDDL 同源），
	// 避免对原 DDL 做字符串替换与按 ";" 朴素切割（引号/字面量/注释中的分号均可能破坏语句）
	tbs, err := metadata.GetTables(tableName)
	if err != nil {
		return err
	}
	if len(tbs) == 0 {
		return errorx.NewBizf("table [%s] not found", tableName)
	}
	columns, err := metadata.GetColumns(tableName)
	if err != nil {
		return err
	}
	indexes, err := metadata.GetTableIndex(tableName)
	if err != nil {
		return err
	}
	newTable := dbi.Table{TableName: newTableName, TableComment: tbs[0].TableComment}
	gen := dd.GetSQLGenerator()
	statements := gen.GenTableDDL(newTable, columns, false)
	for i := range indexes {
		// DM/Oracle 索引名在 schema 内唯一：复制表必须重命名索引，否则与原表索引冲突；
		// 新表名+旧索引名可能超过达梦 128 字节标识符上限，按统一规则截断并追加原名哈希后缀防碰撞
		indexes[i].IndexName = dmCopyIndexName(newTableName, indexes[i].IndexName)
	}
	indexDDL, err := gen.GenIndexDDL(newTable, indexes)
	if err != nil {
		return err
	}
	statements = append(statements, indexDDL...)
	for _, stmt := range statements {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := dd.di.Exec(stmt); err != nil {
			return err
		}
	}

	if !copy.CopyData {
		return nil
	}
	quote := dd.Quoter().QuoteIdent
	columnArr := make([]string, 0, len(columns))
	hasIdentity := false
	for _, column := range columns {
		if column.AutoIncrement {
			hasIdentity = true
		}
		columnArr = append(columnArr, quote(column.ColumnName))
	}
	if len(columnArr) == 0 {
		return errorx.NewBizf("table [%s] has no insertable columns", tableName)
	}
	columnStr := strings.Join(columnArr, ",")
	targetRef := quote(newTableName)
	sourceRef := quote(tableName)
	insertSQL := fmt.Sprintf("insert into %s (%s) select %s from %s", targetRef, columnStr, columnStr, sourceRef)
	if !hasIdentity {
		_, err = dd.di.Exec(insertSQL)
		return err
	}
	return dd.execWithIdentityInsert(targetRef, insertSQL)
}

// dmCopyIndexName 生成复制表的索引名：前缀新表名避免 schema 内冲突，并收敛到达梦标识符上限内。
func dmCopyIndexName(newTableName, oldIndexName string) string {
	return dbi.ShortIdentifier(newTableName+"_"+oldIndexName, dmIdentifierLimit)
}

// execWithIdentityInsert 在同一连接会话内执行 SET IDENTITY_INSERT ON → INSERT → OFF。
// IDENTITY_INSERT 是会话级开关，连接来自连接池、跨 Exec 可能落到不同连接；
// 统一在同一个 *sql.Conn 上执行，并在返回前还原开关，避免会话状态泄漏。
func (dd *DMDialect) execWithIdentityInsert(tableRef, insertSQL string) error {
	conn, err := dd.di.GetDb().Conn(context.Background())
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			logx.Errorf("close dm connection failed: %v", closeErr)
		}
	}()
	ctx := context.Background()
	onSQL := "set identity_insert " + tableRef + " on"
	offSQL := "set identity_insert " + tableRef + " off"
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

func (dd *DMDialect) GetDumpTxnWrapper() dbi.DumpTxnWrapper {
	return new(DumpTxnWrapper)
}

func (sd *DMDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{
		DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: sd.Quoter},
		Dialect:             sd,
	}
}

func (sd *DMDialect) GetSQLParser() sqlparser.SQLParser {
	return new(dm.DmParser)
}

func (sd *DMDialect) Quoter() dbi.Quoter {
	return dmQuoter
}

// GetSQLSplitter 达梦切割器：兼容 Oracle 的 q'[..]' 与 PL-SQL 过程块，双引号为标识符引用符，
// 反斜杠为普通字符（旧版沿用 mysql 语义的默认切割器，会错判 \' 与 "tbl"）
func (sd *DMDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(dm.Config)
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*dm.DmParser)(nil)
