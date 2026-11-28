package postgres

import (
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/utils/collx"
	"strings"
)

var _ dbi.SQLGenerator = (*SQLGenerator)(nil)

type SQLGenerator struct {
	dbi.DefaultSQLGenerator
	dialect dbi.Dialect

	di *dbi.DbInfo

	// 可注入的实例能力快照；生产环境为 nil 时按真实目录探测，测试可显式固定。
	indexCapabilities         *pgIndexCapabilities
	generatedColumnsKnown     bool
	generatedColumnsSupported bool
}

func (msg *SQLGenerator) GenTableDDL(table dbi.Table, columns []dbi.Column, dropBeforeCreate bool) []string {
	columns = msg.prepareColumnsForTarget(columns)
	quoter := msg.dialect.Quoter()
	quote := quoter.QuoteIdent
	quoteTableName := quote(table.TableName)

	sqlArr := make([]string, 0)
	if dropBeforeCreate {
		sqlArr = append(sqlArr, fmt.Sprintf("DROP TABLE IF EXISTS %s", quoteTableName))
	}
	// 组装建表语句
	createSQL := fmt.Sprintf("CREATE TABLE %s (\n", quoteTableName)
	fields := make([]string, 0)
	columnComments := make([]string, 0)
	commentTmp := "COMMENT ON COLUMN %s.%s IS '%s'"

	for _, column := range columns {
		fields = append(fields, msg.genColumnBasicSQL(quoter, column))

		// 防止注释内含有特殊字符串导致sql出错
		if column.ColumnComment != "" {
			comment := dbi.QuoteEscape(column.ColumnComment)
			columnComments = append(columnComments, fmt.Sprintf(commentTmp, quoteTableName, quote(column.ColumnName), comment))
		}
	}

	createSQL += strings.Join(fields, ",\n")
	if pks := dbi.OrderedPrimaryKeyColumns(columns, quote); len(pks) > 0 {
		createSQL += fmt.Sprintf(", \nPRIMARY KEY (%s)", strings.Join(pks, ","))
	}
	createSQL += "\n)"

	tableCommentSQL := ""
	if table.TableComment != "" {
		commentTmp := "COMMENT ON TABLE %s IS '%s'"
		tableCommentSQL = fmt.Sprintf(commentTmp, quoteTableName, dbi.QuoteEscape(table.TableComment))
	}

	// create
	sqlArr = append(sqlArr, createSQL)

	// table comment
	if tableCommentSQL != "" {
		sqlArr = append(sqlArr, tableCommentSQL)
	}
	// column comment
	if len(columnComments) > 0 {
		sqlArr = append(sqlArr, columnComments...)
	}

	return sqlArr
}

func (msg *SQLGenerator) GenIndexDDL(table dbi.Table, indexes []dbi.Index) ([]string, error) {
	quoter := msg.dialect.Quoter()
	quote := quoter.QuoteIdent

	creates := make([]string, 0)
	drops := make([]string, 0)
	comments := make([]string, 0)
	var capabilities pgIndexCapabilities
	var capabilitiesErr error
	capabilitiesLoaded := false
	for _, index := range indexes {
		currentSchema := msg.di.Schema
		if currentSchema != "" {
			currentSchema = quote(currentSchema) + "."
		}
		drops = append(drops, fmt.Sprintf("DROP INDEX IF EXISTS %s%s", currentSchema, quote(index.IndexName)))

		if index.RequiresDefinition {
			if index.Definition == "" || !dbi.SameSyntaxFamily(index.DefinitionDbType, msg.di.Type) {
				return nil, fmt.Errorf("%w: advanced index [%s] requires a PostgreSQL source definition", dbi.ErrUnsupportedSQL, index.IndexName)
			}
			if !capabilitiesLoaded {
				capabilities, capabilitiesErr = msg.resolveIndexCapabilities()
				capabilitiesLoaded = true
			}
			if capabilitiesErr != nil {
				return nil, capabilitiesErr
			}
			if err := validatePgIndexCapabilities(index, capabilities); err != nil {
				return nil, err
			}
			definition, err := rebindPgIndexDefinition(index.Definition, msg.di.Schema, table.TableName, quote)
			if err != nil {
				return nil, err
			}
			creates = append(creates, definition)
		} else {
			names, err := dbi.PortableIndexColumnNames(index)
			if err != nil {
				return nil, err
			}
			colNames := make([]string, len(names))
			for i, name := range names {
				colNames[i] = quote(name)
			}
			unique := ""
			if index.IsUnique {
				unique = " unique"
			}
			// 跨方言结构化索引统一使用目标默认访问方法；PG 源的非 btree 索引已走 RequiresDefinition 分支。
			creates = append(creates, fmt.Sprintf("CREATE%s INDEX %s ON %s%s(%s)", unique, quote(index.IndexName), currentSchema, quote(table.TableName), strings.Join(colNames, ",")))
		}

		if index.IndexComment != "" {
			comments = append(comments, fmt.Sprintf("COMMENT ON INDEX %s%s IS '%s'", currentSchema, quote(index.IndexName), dbi.QuoteEscape(index.IndexComment)))
		}
	}

	sqlArr := make([]string, 0)
	if len(drops) > 0 {
		sqlArr = append(sqlArr, drops...)
	}
	if len(creates) > 0 {
		sqlArr = append(sqlArr, creates...)
	}
	if len(comments) > 0 {
		sqlArr = append(sqlArr, comments...)
	}
	return sqlArr, nil
}

func (msg *SQLGenerator) supportsGeneratedColumns() bool {
	if msg.generatedColumnsKnown {
		return msg.generatedColumnsSupported
	}
	if msg.di == nil {
		return false
	}
	_, _, err := msg.di.Query("SELECT attgenerated FROM pg_catalog.pg_attribute LIMIT 0")
	return err == nil
}

// prepareColumnsForTarget 在目标实例不支持生成列时退化为普通列；INSERT 同步保留源值，避免静默 NULL。
func (msg *SQLGenerator) prepareColumnsForTarget(columns []dbi.Column) []dbi.Column {
	hasPreservable := false
	for _, column := range columns {
		if dbi.PreservableGeneratedColumn(column, msg.di.Type) {
			hasPreservable = true
			break
		}
	}
	if !hasPreservable || msg.supportsGeneratedColumns() {
		return columns
	}
	prepared := append([]dbi.Column(nil), columns...)
	for i := range prepared {
		if dbi.PreservableGeneratedColumn(prepared[i], msg.di.Type) {
			prepared[i].IsGenerated = false
		}
	}
	return prepared
}

func (msg *SQLGenerator) GenTruncate(tableName string) ([]string, error) {
	return []string{fmt.Sprintf("TRUNCATE TABLE %s", msg.dialect.Quoter().QuoteIdent(tableName))}, nil
}

func (msg *SQLGenerator) GenDeleteAll(tableName string) ([]string, error) {
	return []string{fmt.Sprintf("DELETE FROM %s", msg.dialect.Quoter().QuoteIdent(tableName))}, nil
}

func (msg *SQLGenerator) GenBatchDelete(tableName string, keyColumns []string, keyValues [][]any, _ *dbi.TargetTableMeta) ([]string, error) {
	return dbi.BuildBatchDelete("DELETE FROM", tableName, keyColumns, keyValues, msg.dialect.Quoter().QuoteIdent), nil
}

func (psg *SQLGenerator) GenInsert(tableName string, columns []dbi.Column, values [][]any, duplicateStrategy int, targetTableMeta *dbi.TargetTableMeta) []string {
	columns = psg.prepareColumnsForTarget(columns)
	insertSQL := dbi.GenCommonInsert(psg.dialect, psg.di.Type, tableName, columns, values)

	// 根据冲突策略生成后缀
	suffix := ""
	if pgVariantFor(psg.di.Type).Upsert == PGUpsertGauss {
		suffix = psg.gaussOnDuplicateStrategySQL(duplicateStrategy, targetTableMeta, columns)
	} else {
		suffix = psg.pgsqlOnDuplicateStrategySQL(duplicateStrategy, targetTableMeta, columns)
	}

	return collx.AsArray[string](insertSQL + suffix)
}

// pgsql默认唯一键冲突策略，生成过程中不查询数据库（唯一列由调用方预查传入）
func (psg *SQLGenerator) pgsqlOnDuplicateStrategySQL(duplicateStrategy int, targetTableMeta *dbi.TargetTableMeta, columns []dbi.Column) string {
	// on conflict do nothing 无需指定冲突列，可匹配任意唯一约束
	if duplicateStrategy == dbi.DuplicateStrategyIgnore {
		return " \n on conflict do nothing"
	}
	if duplicateStrategy != dbi.DuplicateStrategyUpdate || targetTableMeta == nil || len(targetTableMeta.UniqueColumns) == 0 {
		return ""
	}

	// 生成 on conflict (uk_cols) do update set column1 = excluded.column1, ...
	// 注意：一条insert只能有一个on conflict子句，冲突列必须精确匹配某一个唯一约束的列集合，
	// 否则执行时报错，由调用方保证 UniqueColumns 为单一唯一约束（一般为表主键）的列集合
	uniqueSet := make(map[string]bool)
	for _, col := range targetTableMeta.UniqueColumns {
		uniqueSet[strings.ToLower(col)] = true
	}
	quote := psg.dialect.Quoter().QuoteIdent
	trim := psg.dialect.Quoter().Trim
	var updateColumns []string
	for _, col := range columns {
		// 不更新冲突键列自身，避免无意义更新
		if uniqueSet[strings.ToLower(trim(col.ColumnName))] {
			continue
		}
		// 生成列不可更新（pg报428C9），且其值本就由表达式派生，写入SET会使整条upsert失败
		if dbi.PreservableGeneratedColumn(col, psg.di.Type) || col.IsGenerated {
			continue
		}
		// set子句列名需引用，避免保留字/特殊字符列名导致语法错误
		quotedName := quote(col.ColumnName)
		updateColumns = append(updateColumns, fmt.Sprintf("%s = excluded.%s", quotedName, quotedName))
	}
	if len(updateColumns) == 0 {
		// 所有列均为冲突键列，无法生成update子句，退化为忽略冲突
		return " \n on conflict do nothing"
	}
	quotedUniqueCols := make([]string, 0, len(targetTableMeta.UniqueColumns))
	for _, col := range targetTableMeta.UniqueColumns {
		quotedUniqueCols = append(quotedUniqueCols, quote(col))
	}
	return fmt.Sprintf(" \n on conflict (%s) do update set %s \n", strings.Join(quotedUniqueCols, ", "), strings.Join(updateColumns, ", "))
}

// 高斯db唯一键冲突策略,使用ON DUPLICATE KEY UPDATE 参考：https://support.huaweicloud.com/distributed-devg-v3-gaussdb/gaussdb-12-0607.html#ZH-CN_TOPIC_0000001633948138
func (psg *SQLGenerator) gaussOnDuplicateStrategySQL(duplicateStrategy int, targetTableMeta *dbi.TargetTableMeta, columns []dbi.Column) string {
	if duplicateStrategy == dbi.DuplicateStrategyIgnore {
		return " \n ON DUPLICATE KEY UPDATE NOTHING"
	}
	if duplicateStrategy != dbi.DuplicateStrategyUpdate || targetTableMeta == nil || len(targetTableMeta.UniqueColumns) == 0 {
		return ""
	}

	suffix := " \n ON DUPLICATE KEY UPDATE "
	trim := psg.dialect.Quoter().Trim
	quote := psg.dialect.Quoter().QuoteIdent
	var sets []string
	for _, col := range columns {
		// ON DUPLICATE KEY UPDATE语句不支持更新唯一键字段，所以得去掉
		if collx.ArrayContains(targetTableMeta.UniqueColumns, strings.ToLower(trim(col.ColumnName))) {
			continue
		}
		// 生成列不可更新（同pg的428C9语义），写入SET会使整条语句失败
		if dbi.PreservableGeneratedColumn(col, DbTypeGauss) || col.IsGenerated {
			continue
		}
		// set子句列名需引用，避免保留字/特殊字符列名导致语法错误
		quotedName := quote(col.ColumnName)
		sets = append(sets, fmt.Sprintf("%s = excluded.%s", quotedName, quotedName))
	}
	if len(sets) == 0 {
		// 所有列均为唯一键列，无法生成update子句，退化为忽略冲突
		return ""
	}
	return suffix + strings.Join(sets, ", ")
}

func (pd *SQLGenerator) genColumnBasicSQL(quoter dbi.Quoter, column dbi.Column) string {
	colName := quoter.QuoteIdent(column.ColumnName)
	dataType := string(column.DataType)

	// 如果数据类型是数字，则去掉长度
	if collx.ArrayAnyMatches([]string{"int"}, strings.ToLower(dataType)) {
		column.NumPrecision = 0
		column.CharMaxLength = 0
	}

	// 如果是自增类型，需要转换为serial
	if column.AutoIncrement {
		if dataType == "int4" {
			column.DataType = "serial"
		} else if dataType == "int2" {
			column.DataType = "smallserial"
		} else if dataType == "int8" {
			column.DataType = "bigserial"
		} else {
			column.DataType = "bigserial"
		}

		return fmt.Sprintf(" %s %s NOT NULL", colName, column.GetColumnType())
	}

	nullAble := ""
	if !column.Nullable {
		nullAble = " NOT NULL"
	}

	// 生成列（仅源与目标同为pg时才能重建，表达式文本属于源方言SQL）：形态为
	// 「col type GENERATED ALWAYS AS (expr) STORED [NOT NULL]」且不接受DEFAULT子句；
	// 不重建则目标列退化为普通列，与INSERT阶段的剔除叠加会使生成列值静默变NULL
	if dbi.PreservableGeneratedColumn(column, pd.di.Type) {
		expr := dbi.GeneratedColumnExpr(column)
		if !strings.HasPrefix(expr, "(") {
			expr = "(" + expr + ")"
		}
		return fmt.Sprintf(" %s %s GENERATED ALWAYS AS %s STORED%s", colName, column.GetColumnType(), expr, nullAble)
	}

	// 默认值统一由dbi判定：FixColumnDefault已保留字面量书写形态，此处按字面量重新转义引用；
	// 若仅对char/text/date/time/lob这几类加引号，jsonb/uuid/citext等类型的字面量默认值会被
	// 裸拼进DDL直接产生语法错误；且无条件把含now/current_timestamp的默认值改写为CURRENT_TIMESTAMP，
	// 使 DEFAULT '2020-01-01 00:00:00' 这类字面量被改写为错误默认值
	// 源库为MySQL 8.0时默认值不带引号，必须能按字面量重新引用，不能因形态陌生而丢弃；
	// pg的now()/now等等价于CURRENT_TIMESTAMP，由dbi按目标列类型统一归一为无参标准关键字
	defVal := dbi.GenColumnDefaultSQLOf(&column, dataType, dbi.QuoteEscape)

	columnSQL := fmt.Sprintf(" %s %s%s%s", colName, column.GetColumnType(), nullAble, defVal)
	return columnSQL
}
