package postgres

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/logx"

	"github.com/spf13/cast"
)

// parsePgCatalogVector 解析 int2vector 的文本呈现。
// Vastbase PG9.2 的 conkey 呈现为 {5,6}，indkey 呈现为 1 2；高版本 PostgreSQL 也可能使用空白分隔。
// 统一在 Go 重建顺序，避免依赖 LATERAL/WITH ORDINALITY 等 PG9.3+ 语法。
func parsePgCatalogVector(value any) ([]int, error) {
	text := strings.TrimSpace(cast.ToString(value))
	text = strings.Trim(text, "{}[]")
	if text == "" {
		return []int{}, nil
	}
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	result := make([]int, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || number < 0 {
			return nil, fmt.Errorf("invalid PostgreSQL catalog vector %q", cast.ToString(value))
		}
		result = append(result, number)
	}
	return result, nil
}

type pgKeyGroup struct {
	name    string
	keyType string
	attnums []int
	columns map[int]string
}

// parsePgKeyConstraints 用 conkey 向量恢复约束内顺序；key_column_usage.ordinal_position 是表内列序，不能使用。
func parsePgKeyConstraints(rows []map[string]any) ([]dbi.KeyConstraint, error) {
	groups := make([]*pgKeyGroup, 0)
	byName := make(map[string]*pgKeyGroup)
	for _, row := range rows {
		name := cast.ToString(row["keyName"])
		keyType := cast.ToString(row["keyType"])
		if name == "" {
			return nil, fmt.Errorf("PostgreSQL key metadata is missing keyName")
		}
		groupKey := keyType + "\x00" + name
		group, ok := byName[groupKey]
		if !ok {
			attnums, err := parsePgCatalogVector(row["keyAttnums"])
			if err != nil {
				return nil, err
			}
			group = &pgKeyGroup{name: name, keyType: keyType, attnums: attnums, columns: make(map[int]string)}
			byName[groupKey] = group
			groups = append(groups, group)
		}
		attnum := cast.ToInt(row["columnAttnum"])
		columnName := cast.ToString(row["columnName"])
		if attnum <= 0 || columnName == "" {
			return nil, fmt.Errorf("PostgreSQL key [%s] has invalid column metadata", name)
		}
		group.columns[attnum] = columnName
	}

	result := make([]dbi.KeyConstraint, 0, len(groups))
	for _, group := range groups {
		constraint := dbi.KeyConstraint{Name: group.name, OrderKnown: true}
		switch group.keyType {
		case "PRIMARY KEY":
			constraint.Type = dbi.KeyTypePrimary
		case "UNIQUE":
			constraint.Type = dbi.KeyTypeUnique
		default:
			return nil, fmt.Errorf("unsupported PostgreSQL key type %q", group.keyType)
		}
		if len(group.attnums) == 0 {
			return nil, fmt.Errorf("PostgreSQL key [%s] has an empty conkey vector", group.name)
		}
		constraint.Columns = make([]dbi.KeyColumn, 0, len(group.attnums))
		complete := true
		for ordinal, attnum := range group.attnums {
			columnName, ok := group.columns[attnum]
			if !ok {
				// 目录可能包含当前用户不可见列；不能返回残缺键，也不能让基础列元数据失败。
				complete = false
				continue
			}
			constraint.Columns = append(constraint.Columns, dbi.KeyColumn{Name: columnName, Ordinal: ordinal + 1})
		}
		if complete {
			result = append(result, constraint)
		}
	}
	return result, nil
}

type standardPgKeyRow struct {
	columnName string
	position   int
}

// parseStandardPgKeyConstraints 使用 information_schema 的标准键成员；ordinal_position 是表内列序，
// 因此只保证成员可得，OrderKnown=false，不能冒充精确约束顺序。
func parseStandardPgKeyConstraints(rows []map[string]any) ([]dbi.KeyConstraint, error) {
	type keyGroup struct {
		name    string
		keyType string
		columns []standardPgKeyRow
	}
	groups := make([]*keyGroup, 0)
	byName := make(map[string]*keyGroup)
	for _, row := range rows {
		name := cast.ToString(row["keyName"])
		keyType := cast.ToString(row["keyType"])
		columnName := cast.ToString(row["columnName"])
		position := cast.ToInt(row["columnPosition"])
		if name == "" || columnName == "" || position <= 0 {
			return nil, fmt.Errorf("invalid standard PostgreSQL key metadata")
		}
		groupKey := keyType + "\x00" + name
		group, ok := byName[groupKey]
		if !ok {
			group = &keyGroup{name: name, keyType: keyType}
			byName[groupKey] = group
			groups = append(groups, group)
		}
		group.columns = append(group.columns, standardPgKeyRow{columnName: columnName, position: position})
	}

	result := make([]dbi.KeyConstraint, 0, len(groups))
	for _, group := range groups {
		constraint := dbi.KeyConstraint{Name: group.name, OrderKnown: false}
		switch group.keyType {
		case "PRIMARY KEY":
			constraint.Type = dbi.KeyTypePrimary
		case "UNIQUE":
			constraint.Type = dbi.KeyTypeUnique
		default:
			return nil, fmt.Errorf("unsupported standard PostgreSQL key type %q", group.keyType)
		}
		sort.SliceStable(group.columns, func(i, j int) bool { return group.columns[i].position < group.columns[j].position })
		for _, column := range group.columns {
			constraint.Columns = append(constraint.Columns, dbi.KeyColumn{Name: column.columnName, Ordinal: 0})
		}
		result = append(result, constraint)
	}
	return result, nil
}

func applyPgPrimaryKeyOrdinals(columns []dbi.Column, rows []map[string]any) error {
	columnIndex := make(map[string]int, len(columns))
	for i := range columns {
		columnIndex[columns[i].TableName+"\x00"+columns[i].ColumnName] = i
	}
	for _, row := range rows {
		attnums, err := parsePgCatalogVector(row["keyAttnums"])
		if err != nil {
			return err
		}
		tableName := cast.ToString(row["tableName"])
		columnName := cast.ToString(row["columnName"])
		index, ok := columnIndex[tableName+"\x00"+columnName]
		if !ok {
			// 主键是增强信息；目录与 information_schema 的权限可见性可以不同，跳过隐藏列而不拖挂基础列。
			continue
		}
		attnum := cast.ToInt(row["columnAttnum"])
		found := false
		for position, candidate := range attnums {
			if candidate == attnum {
				columns[index].IsPrimaryKey = true
				columns[index].PrimaryKeyOrdinal = position + 1
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("PostgreSQL primary key column [%s.%s] attnum %d is missing from conkey", tableName, columnName, attnum)
		}
	}
	return nil
}

type pgIndexGroup struct {
	info       dbi.Index
	indexRelID int64
	attnums    []int
	keyCount   int
	columns    map[int]string
}

type pgIndexKeyRef struct {
	indexRelID int64
	ordinal    int
}

type pgIndexKeyResolver func([]pgIndexKeyRef) (map[pgIndexKeyRef]string, error)

// buildPgIndexes 用 indkey 向量恢复索引键序，并用 indnkeyatts 区分 INCLUDE 列。
// 普通列使用裸 attname；表达式、DESC/NULLS、opclass 等高级键保留库侧原始定义，跨方言不得静默降级。
func buildPgIndexes(rows []map[string]any, dbType dbi.DbType, keyCounts map[int64]int, resolveKeys pgIndexKeyResolver) ([]dbi.Index, error) {
	groups := make([]*pgIndexGroup, 0)
	byName := make(map[string]*pgIndexGroup)
	requests := make([]pgIndexKeyRef, 0)
	for _, row := range rows {
		name := cast.ToString(row["indexName"])
		if name == "" {
			return nil, fmt.Errorf("PostgreSQL index metadata is missing indexName")
		}
		group, ok := byName[name]
		if !ok {
			attnums, err := parsePgCatalogVector(row["indexKey"])
			if err != nil {
				return nil, err
			}
			if len(attnums) == 0 {
				return nil, fmt.Errorf("PostgreSQL index [%s] has an empty indkey vector", name)
			}
			indexRelID := cast.ToInt64(row["indexRelid"])
			keyCount := keyCounts[indexRelID]
			if keyCount <= 0 || keyCount > len(attnums) {
				keyCount = len(attnums)
			}
			definition := cast.ToString(row["indexDef"])
			group = &pgIndexGroup{
				indexRelID: indexRelID,
				attnums:    attnums,
				keyCount:   keyCount,
				columns:    make(map[int]string),
				info: dbi.Index{
					IndexName: name, IndexType: cast.ToString(row["IndexType"]),
					IndexComment: cast.ToString(row["indexComment"]), IsUnique: cast.ToInt(row["isUnique"]) == 1,
					IsPrimaryKey: cast.ToInt(row["isPrimaryKey"]) == 1, Definition: definition,
					DefinitionDbType: dbType, Predicate: cast.ToString(row["predicate"]),
					SourceSchema: cast.ToString(row["sourceSchema"]), SourceTable: cast.ToString(row["sourceTable"]),
					RequiresDefinition: keyCount < len(attnums) || cast.ToString(row["predicate"]) != "" ||
						strings.Contains(strings.ToUpper(definition), "NULLS NOT DISTINCT") ||
						!strings.EqualFold(cast.ToString(row["IndexType"]), "btree"),
				},
			}
			byName[name] = group
			groups = append(groups, group)
			for position := range attnums {
				requests = append(requests, pgIndexKeyRef{indexRelID: group.indexRelID, ordinal: position + 1})
			}
		}
		attnum := cast.ToInt(row["columnAttnum"])
		columnName := cast.ToString(row["columnName"])
		if attnum > 0 && columnName != "" {
			group.columns[attnum] = columnName
		}
	}

	definitions := make(map[pgIndexKeyRef]string)
	if len(requests) > 0 {
		if resolveKeys == nil {
			return nil, fmt.Errorf("PostgreSQL index key definitions are unavailable")
		}
		var err error
		definitions, err = resolveKeys(requests)
		if err != nil {
			return nil, err
		}
	}

	result := make([]dbi.Index, 0, len(groups))
	for _, group := range groups {
		keyNames := make([]string, 0, group.keyCount)
		for position, attnum := range group.attnums {
			rawDefinition := definitions[pgIndexKeyRef{indexRelID: group.indexRelID, ordinal: position + 1}]
			if rawDefinition == "" {
				return nil, fmt.Errorf("PostgreSQL index [%s] key %d has no definition", group.info.IndexName, position+1)
			}
			columnName, ok := group.columns[attnum]
			include := position >= group.keyCount
			column := dbi.IndexColumn{Name: columnName, Include: include}
			simple := attnum > 0 && ok && (rawDefinition == columnName || rawDefinition == dbi.DefaultQuoter.QuoteIdent(columnName))
			if simple && !include {
				column.Name = columnName
			} else {
				column.Definition = rawDefinition
				if attnum == 0 {
					column.Expression = rawDefinition
				}
				group.info.RequiresDefinition = true
			}
			if include {
				group.info.RequiresDefinition = true
			} else {
				if column.Expression != "" {
					keyNames = append(keyNames, column.Expression)
				} else if column.Definition != "" {
					keyNames = append(keyNames, column.Definition)
				} else {
					keyNames = append(keyNames, column.Name)
				}
			}
			group.info.Columns = append(group.info.Columns, column)
		}
		group.info.ColumnName = strings.Join(keyNames, ",")
		group.info.SeqInIndex = 1
		result = append(result, group.info)
	}
	return result, nil
}

func applyStandardPrimaryKeyMetadata(columns []dbi.Column, rows []map[string]any) error {
	type primaryKeyRow struct {
		tableName  string
		columnName string
		position   int
	}
	columnIndex := make(map[string]int, len(columns))
	for i := range columns {
		columnIndex[columns[i].TableName+"\x00"+columns[i].ColumnName] = i
	}
	orderedRows := make([]primaryKeyRow, 0, len(rows))
	for _, row := range rows {
		position := cast.ToInt(row["columnPosition"])
		if position <= 0 {
			return fmt.Errorf("invalid standard PostgreSQL primary key position")
		}
		orderedRows = append(orderedRows, primaryKeyRow{
			tableName: cast.ToString(row["tableName"]), columnName: cast.ToString(row["columnName"]),
			position: position,
		})
	}
	sort.SliceStable(orderedRows, func(i, j int) bool {
		if orderedRows[i].tableName == orderedRows[j].tableName {
			return orderedRows[i].position < orderedRows[j].position
		}
		return orderedRows[i].tableName < orderedRows[j].tableName
	})
	for _, row := range orderedRows {
		index, ok := columnIndex[row.tableName+"\x00"+row.columnName]
		if !ok {
			continue
		}
		columns[index].IsPrimaryKey = true
		// information_schema 没有标准的主键“键内序”；成员可标记，但顺序必须保持未知（0）。
		columns[index].PrimaryKeyOrdinal = 0
	}
	return nil
}

// fillPrimaryKeyMetadata 把主键标记与顺序作为增强能力单独读取；能力缺失不得拖挂基础列信息。
func (pd *PgsqlMetadata) fillPrimaryKeyMetadata(tableNamesLiteral string, columns []dbi.Column) error {
	if len(columns) == 0 {
		return nil
	}
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_KEY), tableNamesLiteral)
	_, rows, err := pd.di.Query(sql)
	if err == nil {
		return applyPgPrimaryKeyOrdinals(columns, rows)
	}
	if !isPgCapabilityError(err) {
		return err
	}

	standardSQL := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_STANDARD_KEY), tableNamesLiteral)
	_, standardRows, standardErr := pd.di.Query(standardSQL)
	if standardErr == nil {
		return applyStandardPrimaryKeyMetadata(columns, standardRows)
	}
	if !isPgCapabilityError(standardErr) {
		return standardErr
	}
	logx.Warnf("PostgreSQL primary key metadata unavailable; columns remain readable: catalog=%v standard=%v", err, standardErr)
	return nil
}

func (pd *PgsqlMetadata) indexKeyCounts(tableNameLiteral string) (map[int64]int, error) {
	_, _, err := pd.di.Query(metaSQL.Get(PGSQL_INDEX_FEATURES_PROBE_KEY))
	if err != nil {
		if isPgCapabilityError(err) {
			return map[int64]int{}, nil
		}
		return nil, err
	}
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_INDEX_FEATURES_KEY), tableNameLiteral)
	_, rows, err := pd.di.Query(sql)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]int, len(rows))
	for _, row := range rows {
		result[cast.ToInt64(row["indexRelid"])] = cast.ToInt(row["keyCount"])
	}
	return result, nil
}

func (pd *PgsqlMetadata) resolveIndexDefinitions(requests []pgIndexKeyRef) (map[pgIndexKeyRef]string, error) {
	if len(requests) == 0 {
		return map[pgIndexKeyRef]string{}, nil
	}
	values := make([]string, 0, len(requests))
	args := make([]any, 0, len(requests)*2)
	for _, request := range requests {
		if request.indexRelID <= 0 || request.ordinal <= 0 {
			return nil, fmt.Errorf("invalid PostgreSQL index key request")
		}
		values = append(values, fmt.Sprintf("($%d::oid,$%d::int)", len(args)+1, len(args)+2))
		args = append(args, request.indexRelID, request.ordinal)
	}
	sql := `SELECT k.indexrelid, k.ordinal, pg_get_indexdef(k.indexrelid, k.ordinal, true) AS "columnName" ` +
		`FROM (VALUES ` + strings.Join(values, ",") + `) AS k(indexrelid, ordinal)`
	_, rows, err := pd.di.Query(sql, args...)
	if err != nil && isPgCapabilityError(err) {
		return pd.resolveIndexDefinitionsFallback(requests)
	}
	if err != nil {
		return nil, err
	}
	result := make(map[pgIndexKeyRef]string, len(rows))
	for _, row := range rows {
		ref := pgIndexKeyRef{indexRelID: cast.ToInt64(row["indexrelid"]), ordinal: cast.ToInt(row["ordinal"])}
		result[ref] = cast.ToString(row["columnName"])
	}
	for _, request := range requests {
		if result[request] == "" {
			return nil, fmt.Errorf("PostgreSQL index key definition returned no metadata for indexrelid %d column %d", request.indexRelID, request.ordinal)
		}
	}
	return result, nil
}

func (pd *PgsqlMetadata) resolveIndexDefinitionsFallback(requests []pgIndexKeyRef) (map[pgIndexKeyRef]string, error) {
	result := make(map[pgIndexKeyRef]string, len(requests))
	for _, request := range requests {
		_, rows, err := pd.di.Query(metaSQL.Get(PGSQL_INDEX_EXPR_KEY), request.indexRelID, request.ordinal)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("PostgreSQL index key definition returned no metadata for indexrelid %d column %d", request.indexRelID, request.ordinal)
		}
		result[request] = cast.ToString(rows[0]["columnName"])
	}
	return result, nil
}
