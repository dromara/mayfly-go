package clickhouse

import (
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/utils/collx"
)

// SQLGenerator ClickHouse 的 dbi.SQLGenerator 实现（DDL/Insert 语句生成）
var _ dbi.SQLGenerator = (*SQLGenerator)(nil)

type SQLGenerator struct {
	dbi.DefaultSQLGenerator
	dialect *ClickHouseDialect
}

func (csg *SQLGenerator) GenTableDDL(table dbi.Table, columns []dbi.Column, dropBeforeCreate bool) []string {
	var sqls []string

	quote := csg.dialect.Quoter().QuoteIdent

	if dropBeforeCreate {
		sqls = append(sqls, fmt.Sprintf("DROP TABLE IF EXISTS %s", quote(table.TableName)))
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("CREATE TABLE %s (\n", quote(table.TableName)))

	// 主键列作为MergeTree排序键（MergeTree的ORDER BY列不可为Nullable）
	pkColumns := make([]string, 0)
	for i, col := range columns {
		if i > 0 {
			sb.WriteString(",\n")
		}
		sb.WriteString(fmt.Sprintf("  %s %s", quote(col.ColumnName), csg.columnType(col)))

		if col.ColumnComment != "" {
			sb.WriteString(fmt.Sprintf(" COMMENT '%s'", strings.ReplaceAll(col.ColumnComment, "'", "''")))
		}

		if col.IsPrimaryKey {
			pkColumns = append(pkColumns, quote(col.ColumnName))
		}
	}

	sb.WriteString("\n) ENGINE = MergeTree()")
	// 有主键则按主键排序（MergeTree主键即排序键，同主键数据可依引擎去重），否则退化为tuple()
	if len(pkColumns) > 0 {
		sb.WriteString(fmt.Sprintf(" ORDER BY (%s)", strings.Join(pkColumns, ", ")))
	} else {
		sb.WriteString(" ORDER BY tuple()")
	}

	if table.TableComment != "" {
		sb.WriteString(fmt.Sprintf(" COMMENT '%s'", strings.ReplaceAll(table.TableComment, "'", "''")))
	}

	sqls = append(sqls, sb.String())
	return sqls
}

// columnType 输出clickhouse完整的列类型
//   - Decimal参数化：clickhouse的Decimal必须显式携带(P,S)，精度保留自源列；NumScale为0时GetColumnType仅输出(P)，需补齐S
//   - Nullable包装：源列允许NULL时必须包装Nullable，否则插入NULL会报错（MergeTree排序键列除外）；
//     同库dump时源类型可能自带Nullable前缀，不重复包装
func (csg *SQLGenerator) columnType(col dbi.Column) string {
	colType := col.GetColumnType()

	if strings.HasPrefix(colType, "Decimal(") && !strings.Contains(colType, ",") {
		colType = strings.TrimSuffix(colType, ")") + ", 0)"
	}

	if col.Nullable && !col.IsPrimaryKey && !strings.HasPrefix(colType, "Nullable(") {
		colType = fmt.Sprintf("Nullable(%s)", colType)
	}
	return colType
}

func (csg *SQLGenerator) GenIndexDDL(table dbi.Table, indexes []dbi.Index) ([]string, error) {
	// MergeTree引擎不支持传统二级索引，不能把“忽略”伪装成成功生成空语句。
	return nil, dbi.ErrUnsupportedSQL
}

func (csg *SQLGenerator) GenInsert(tableName string, columns []dbi.Column, values [][]any, duplicateStrategy int, targetTableMeta *dbi.TargetTableMeta) []string {
	if len(values) == 0 {
		return []string{}
	}

	quote := csg.dialect.Quoter().QuoteIdent

	// 构造列清单
	var columnNames []string
	var columnTypes []*dbi.DbDataType

	for _, column := range columns {
		columnNames = append(columnNames, quote(column.ColumnName))
		columnType := dbi.GetDbDataType(DbTypeClickHouse, column.DataType)
		columnTypes = append(columnTypes, columnType)
	}

	// 构造值
	var valueRows []string
	for _, row := range values {
		var rowValues []string
		for i, value := range row {
			if i >= len(columnTypes) {
				break
			}
			rowValues = append(rowValues, columnTypes[i].Codec.SQLValue(value))
		}
		valueRows = append(valueRows, fmt.Sprintf("(%s)", strings.Join(rowValues, ", ")))
	}

	insertSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s",
		quote(tableName),
		strings.Join(columnNames, ", "),
		strings.Join(valueRows, ", "))

	// ClickHouse 不支持 INSERT IGNORE 与 ON CONFLICT 语法：
	// - None/Ignore 策略或未提供唯一列元信息时，退化为直接插入（去重依赖建表时指定的 MergeTree 引擎）
	// - Update 策略且提供了唯一列时，先删除目标表中与本次插入数据冲突的旧数据，再插入
	if duplicateStrategy != dbi.DuplicateStrategyUpdate || targetTableMeta == nil || len(targetTableMeta.UniqueColumns) == 0 {
		return []string{insertSQL}
	}

	// 找出唯一列在插入列中的下标
	uniqueIdx := make(map[int]bool)
	for i, column := range columns {
		if i < len(columnTypes) && collx.ArrayContains(targetTableMeta.UniqueColumns, column.ColumnName) {
			uniqueIdx[i] = true
		}
	}
	if len(uniqueIdx) == 0 {
		return []string{insertSQL}
	}

	var keyColumnNames []string
	for i := range columns {
		if uniqueIdx[i] {
			keyColumnNames = append(keyColumnNames, columnNames[i])
		}
	}

	// 构建唯一列的值元组，用于删除目标表中的重复数据
	var keyTuples []string
	for _, row := range values {
		var keyVals []string
		for i, value := range row {
			if i < len(columnTypes) && uniqueIdx[i] {
				keyVals = append(keyVals, columnTypes[i].Codec.SQLValue(value))
			}
		}
		if len(keyVals) == len(keyColumnNames) {
			keyTuples = append(keyTuples, fmt.Sprintf("(%s)", strings.Join(keyVals, ", ")))
		}
	}
	if len(keyTuples) == 0 {
		return []string{insertSQL}
	}

	deleteSQL := fmt.Sprintf("ALTER TABLE %s DELETE WHERE (%s) IN (%s)",
		quote(tableName),
		strings.Join(keyColumnNames, ", "),
		strings.Join(keyTuples, ", "))
	return []string{deleteSQL, insertSQL}
}

// GenTruncate ClickHouse 不支持 TRUNCATE TABLE，明确返回 ErrUnsupportedSQL。
func (csg *SQLGenerator) GenTruncate(tableName string) ([]string, error) {
	return nil, dbi.ErrUnsupportedSQL
}

func (csg *SQLGenerator) GenDeleteAll(tableName string) ([]string, error) {
	return nil, dbi.ErrUnsupportedSQL
}

// GenBatchDelete 生成按主键/唯一键批量删除语句（删除 NOT IN 给定值的记录）。
// 用于硬删除/软删除同步：源库不存在但目标库存在的记录需删除。
// ClickHouse 使用 ALTER TABLE t DELETE WHERE（DELETE 后不重复表名），
// 无法直接复用 dbi.BuildBatchDelete，改用 BuildBatchDeleteWhere 构建 WHERE 子句。
func (csg *SQLGenerator) GenBatchDelete(tableName string, keyColumns []string, keyValues [][]any, targetTableMeta *dbi.TargetTableMeta) ([]string, error) {
	if len(keyColumns) == 0 || len(keyValues) == 0 {
		return nil, nil
	}
	quote := csg.dialect.Quoter().QuoteIdent

	// 构建值元组
	tuples := make([]string, 0, len(keyValues))
	for _, row := range keyValues {
		vals := make([]string, 0, len(keyColumns))
		for _, v := range row {
			vals = append(vals, dbi.SQLValueString(v))
		}
		if len(keyColumns) == 1 {
			tuples = append(tuples, vals[0])
		} else {
			tuples = append(tuples, fmt.Sprintf("(%s)", strings.Join(vals, ", ")))
		}
	}

	where := dbi.BuildBatchDeleteWhere(keyColumns, tuples, quote)
	return []string{fmt.Sprintf("ALTER TABLE %s DELETE WHERE %s", quote(tableName), where)}, nil
}
