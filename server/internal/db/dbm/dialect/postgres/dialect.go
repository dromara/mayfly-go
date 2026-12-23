package postgres

import (
	"fmt"
	"math"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"

	"mayfly-go/pkg/errorx"

	"github.com/spf13/cast"
)

var _ dbi.Dialect = (*PgsqlDialect)(nil)
var _ dbi.ImportBatchGuard = (*PgsqlDialect)(nil)

var pgQuoter = dbi.Quoter{
	IdentQuoting: pgsql.Config.IdentQuoting,
	IsReserved:   dbi.AlwaysReserve,
}

type PgsqlDialect struct {
	dbi.DefaultDialect

	di *dbi.DbInfo
}

func (pd *PgsqlDialect) CopyTable(copy *dbi.DbCopyTable) error {
	tableName := copy.TableName
	// 生成新表名,为老表明+_copy_时间戳
	newTableName := dbi.CopyTableNewName(tableName)

	// 结构复制：LIKE INCLUDING ALL 覆盖列定义/默认值/NOT NULL/check/PK/unique/索引/identity/生成列/列注释/存储参数，
	// 其中索引与约束名由 PostgreSQL 自动分配不冲突的新名称（已验证表达式/部分/INCLUDE/DESC 索引一并保留）。
	// INCLUDING ALL 不复制表级注释与 serial 序列绑定，外键也不在 LIKE 复制范围内，均由下方单独补齐；
	// 触发器语义绑定源表且可能产生重复副作用，CopyTable 在所有方言均有意不复制触发器。
	if err := pd.copyPgTableStructure(tableName, newTableName); err != nil {
		return err
	}

	identityCols, err := pd.listPgIdentityColumns(tableName)
	if err != nil {
		return err
	}

	if copy.CopyData {
		if err := pd.copyPgTableData(tableName, newTableName, len(identityCols) > 0); err != nil {
			return err
		}
	}

	// 源表的 serial 默认值会被 LIKE 原样复制为 nextval(源序列)，必须改绑到新建的独立序列；
	// identity 列 LIKE INCLUDING ALL 已创建独立新序列，但起点为 1，需同步到源表最大值之后。
	if err := pd.syncPgAutoIncrementSequences(tableName, newTableName, identityCols); err != nil {
		return err
	}
	return pd.copyPgForeignKeys(tableName, newTableName)
}

// copyPgTableStructure 校验源表存在、执行 LIKE INCLUDING ALL 建表并补齐表级注释（LIKE INCLUDING ALL 只复制列注释）。
func (pd *PgsqlDialect) copyPgTableStructure(tableName, newTableName string) error {
	quote := pd.Quoter().QuoteIdent
	_, rows, err := pd.di.Query(`SELECT COALESCE(obj_description(c.oid), '') AS "tableComment"
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = $1 AND c.relkind IN ('r', 'p')`, tableName)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errorx.NewBizf("table [%s] not found", tableName)
	}

	if _, err := pd.di.Exec(fmt.Sprintf("create table %s (like %s including all)", quote(newTableName), quote(tableName))); err != nil {
		return err
	}
	if comment := cast.ToString(rows[0]["tableComment"]); comment != "" {
		if _, err := pd.di.Exec(fmt.Sprintf("comment on table %s is '%s'", quote(newTableName), dbi.QuoteEscape(comment))); err != nil {
			return err
		}
	}
	return nil
}

// copyPgTableData 使用显式可插入列清单复制数据：生成列由目标表表达式重新计算，不可显式插入；
// 若目标含 identity 列，GENERATED ALWAYS 列必须通过 OVERRIDING SYSTEM VALUE 才能写入源值。
func (pd *PgsqlDialect) copyPgTableData(tableName, newTableName string, hasIdentity bool) error {
	columns, err := pd.di.Metadata().GetColumns(tableName)
	if err != nil {
		return err
	}
	quote := pd.Quoter().QuoteIdent
	columnNames := make([]string, 0, len(columns))
	for _, column := range columns {
		if column.IsGenerated {
			continue
		}
		columnNames = append(columnNames, quote(column.ColumnName))
	}
	if len(columnNames) == 0 {
		return errorx.NewBizf("table [%s] has no insertable columns", tableName)
	}
	colList := strings.Join(columnNames, ", ")
	override := ""
	if hasIdentity {
		override = " overriding system value"
	}
	_, err = pd.di.Exec(fmt.Sprintf("insert into %s (%s)%s select %s from %s", quote(newTableName), colList, override, colList, quote(tableName)))
	return err
}

// listPgIdentityColumns 返回源表的 identity 列（GENERATED ALWAYS/BY DEFAULT AS IDENTITY）。
// attidentity 自 PG10 引入，老兼容内核（Vastbase/Gauss/Kingbase 等 PG9.x 系）缺列时按无 identity 处理。
func (pd *PgsqlDialect) listPgIdentityColumns(tableName string) ([]string, error) {
	_, rows, err := pd.di.Query(`SELECT a.attname AS "columnName"
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = $1
  AND a.attnum > 0 AND NOT a.attisdropped AND a.attidentity <> ''
ORDER BY a.attnum`, tableName)
	if err != nil {
		if isPgCapabilityError(err) {
			return nil, nil
		}
		return nil, err
	}
	columns := make([]string, 0, len(rows))
	for _, row := range rows {
		if name := cast.ToString(row["columnName"]); name != "" {
			columns = append(columns, name)
		}
	}
	return columns, nil
}

// syncPgAutoIncrementSequences 重置新表的自增序列起点：
//   - serial 列：源列默认值是 nextval(源序列)，复制后必须创建独立新序列并改绑默认值（仅处理真正由序列 OWNED BY 的 serial 列，
//     自定义 nextval 共享序列保持原样共享）；
//   - identity 列：LIKE INCLUDING ALL 已自动创建新序列，但起点为 1，需 RESTART 到源表最大值之后，
//     否则复制完数据后的下一条插入会撞主键。
func (pd *PgsqlDialect) syncPgAutoIncrementSequences(tableName, newTableName string, identityCols []string) error {
	quote := pd.Quoter().QuoteIdent
	_, serialRows, err := pd.di.Query(`SELECT a.attname AS "columnName"
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE n.nspname = current_schema() AND c.relname = $1
  AND a.attnum > 0 AND NOT a.attisdropped
  AND pg_get_expr(d.adbin, d.adrelid) LIKE 'nextval%'
  AND pg_get_serial_sequence(quote_ident(n.nspname) || '.' || quote_ident(c.relname), a.attname) IS NOT NULL
ORDER BY a.attnum`, tableName)
	if err != nil {
		return err
	}
	for _, row := range serialRows {
		colName := cast.ToString(row["columnName"])
		if colName == "" {
			continue
		}
		startValue, err := pd.pgNextSequenceStart(tableName, colName)
		if err != nil {
			return err
		}
		// PostgreSQL 标识符上限为 63 字节；剪短并追加哈希后缀避免长表名/列名导致截断冲突
		newSeqName := dbi.ShortIdentifier(fmt.Sprintf("%s_%s_copy_seq", newTableName, colName), 63)
		if _, err := pd.di.Exec(fmt.Sprintf("CREATE SEQUENCE %s START %d INCREMENT 1", quote(newSeqName), startValue)); err != nil {
			return err
		}
		if _, err := pd.di.Exec(fmt.Sprintf("ALTER SEQUENCE %s OWNED BY %s.%s", quote(newSeqName), quote(newTableName), quote(colName))); err != nil {
			return err
		}
		// nextval 参数是字符串字面量，其内容会被 PostgreSQL 当作对象名再解析一次，须先按标识符引用再按字面量转义
		if _, err := pd.di.Exec(fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT nextval('%s')", quote(newTableName), quote(colName), dbi.QuoteEscape(quote(newSeqName)))); err != nil {
			return err
		}
	}

	for _, colName := range identityCols {
		restartValue, err := pd.pgNextSequenceStart(tableName, colName)
		if err != nil {
			return err
		}
		if _, err := pd.di.Exec(fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s RESTART WITH %d", quote(newTableName), quote(colName), restartValue)); err != nil {
			return err
		}
	}
	return nil
}

// pgNextSequenceStart 返回源表指定自增列的下一个序列值（max+1；空表/最大值不大于 0 时为 1，
// 已达 int64 上限时保持原值避免溢出成负数）。
func (pd *PgsqlDialect) pgNextSequenceStart(tableName, columnName string) (int64, error) {
	quote := pd.Quoter().QuoteIdent
	_, res, err := pd.di.Query(fmt.Sprintf("select max(%s) as \"max_val\" from %s", quote(columnName), quote(tableName)))
	if err != nil {
		return 0, err
	}
	if len(res) == 0 {
		return 1, nil
	}
	maxVal := cast.ToInt64(res[0]["max_val"])
	if maxVal <= 0 {
		return 1, nil
	}
	if maxVal == math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return maxVal + 1, nil
}

// copyPgForeignKeys 复制源表外键：LIKE 不复制外键约束。约束名在 PostgreSQL 中是表级命名空间，可直接复用；
// 自引用外键需把 REFERENCES 后的表名改绑到新表，否则新表仍引用源表。
func (pd *PgsqlDialect) copyPgForeignKeys(tableName, newTableName string) error {
	quote := pd.Quoter().QuoteIdent
	_, rows, err := pd.di.Query(`SELECT con.conname AS "constraintName",
       pg_get_constraintdef(con.oid) AS "definition",
       (con.conrelid = con.confrelid) AS "selfReference"
FROM pg_catalog.pg_constraint con
JOIN pg_catalog.pg_class c ON c.oid = con.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = $1 AND con.contype = 'f'
ORDER BY con.conname`, tableName)
	if err != nil {
		return err
	}
	for _, row := range rows {
		constraintName := cast.ToString(row["constraintName"])
		definition := cast.ToString(row["definition"])
		if constraintName == "" || definition == "" {
			continue
		}
		if cast.ToBool(row["selfReference"]) {
			definition, err = rebindPgForeignKeyDefinition(definition, newTableName, quote)
			if err != nil {
				return err
			}
		}
		if _, err := pd.di.Exec(fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s %s", quote(newTableName), quote(constraintName), definition)); err != nil {
			return err
		}
	}
	return nil
}

func (pd *PgsqlDialect) GetDumpTxnWrapper() dbi.DumpTxnWrapper {
	return new(DumpTxnWrapper)
}

func (md *PgsqlDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{
		DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: md.Quoter},
		dialect:             md,
		di:                  md.di,
	}
}

func (pd *PgsqlDialect) GetSQLParser() sqlparser.SQLParser {
	return new(pgsql.PgsqlParser)
}

func (pd *PgsqlDialect) Quoter() dbi.Quoter {
	return pgQuoter
}

// GetSQLSplitter pg切割器：dollar-quoted字符串（$$/$tag$，函数体DO块内分号）、
// E'...'转义字符串、嵌套块注释（能力位与词法器共用同一份注册表）
func (pd *PgsqlDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(pgsql.Config)
}

// KeepImportBatchOpen 咨询锁语句与紧随其后的 setval 必须处于同一事务：
// 批级导入若恰在取锁语句后提交，咨询锁会随事务结束释放，后续 setval 将失去并发保护。
// 关键字按方言词法计数，字面量/注释中的同名文本不会误命中。
func (pd *PgsqlDialect) KeepImportBatchOpen(stmt string) bool {
	splitter := pd.GetSQLSplitter()
	if splitter == nil {
		return false
	}
	return splitter.Config().CountKeyword(stmt, "pg_advisory_xact_lock") > 0
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*pgsql.PgsqlParser)(nil)
