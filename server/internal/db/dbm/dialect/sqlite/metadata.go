package sqlite

import (
	_ "embed"
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
	sqlparserSqlite "mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"regexp"
	"strings"

	"github.com/spf13/cast"
)

//go:embed meta.sql
var metaSQLFile string

// metaSQL 方言元数据SQL模板（按备注key解析并缓存，格式见dbi.SQLTemplates）
var metaSQL = dbi.NewSQLTemplates(metaSQLFile)

const (
	SQLITE_TABLE_INFO_KEY = "SQLITE_TABLE_INFO"
	SQLITE_INDEX_INFO_KEY = "SQLITE_INDEX_INFO"
)

var (
	// 提取声明类型的类型名与长度/精度参数：SQLite按DDL原文保存声明类型，必须容忍书写空白
	// （如 decimal(10, 2)、varchar (100)）：不允许空白时这些写法匹配不到，整串会被当作类型名，
	// 使列落入未注册类型的varchar兼容，结构迁移时数值/长度语义静默失真
	dataTypeRegexp = regexp.MustCompile(`(\w+)\s*\(\s*(\d*)\s*,?\s*(\d*)\s*\)`)
)

var (
	_ dbi.ServerInfo       = (*SQLiteMetadata)(nil)
	_ dbi.MetadataProvider = (*SQLiteMetadata)(nil)
)

type SQLiteMetadata struct {
	dbi.DefaultServerInfo

	di *dbi.DbInfo
}

func (sd *SQLiteMetadata) GetDbServer() (*dbi.DbServer, error) {
	_, res, err := sd.di.Query("SELECT SQLITE_VERSION() as version")
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errorx.NewBiz("failed to get database version: empty result")
	}
	ds := &dbi.DbServer{
		Version: cast.ToString(res[0]["version"]),
	}
	dbi.ParseDbVersion(ds)
	return ds, nil
}

func (sd *SQLiteMetadata) GetDbNames() ([]string, error) {
	databases := make([]string, 0)
	_, res, err := sd.di.Query("PRAGMA database_list")
	if err != nil {
		return nil, err
	}
	for _, re := range res {
		databases = append(databases, cast.ToString(re["name"]))
	}

	return databases, nil
}

// 获取表基础元信息, 如表名等
func (sd *SQLiteMetadata) GetTables(tableNames ...string) ([]dbi.Table, error) {
	dialect := sd.di.GetDialect()
	names := strings.Join(collx.ArrayMap[string, string](tableNames, func(val string) string {
		return fmt.Sprintf("'%s'", dbi.QuoteEscape(dialect.Quoter().Trim(val)))
	}), ",")

	var res []map[string]any
	var err error

	sql, err := stringx.TemplateParse(metaSQL.Get(SQLITE_TABLE_INFO_KEY), collx.M{"tableNames": names})
	if err != nil {
		return nil, err
	}

	_, res, err = sd.di.Query(sql)
	if err != nil {
		return nil, err
	}

	tables := make([]dbi.Table, 0)
	for _, re := range res {
		tables = append(tables, dbi.Table{
			TableName:    cast.ToString(re["tableName"]),
			TableComment: cast.ToString(re["tableComment"]),
			CreateTime:   cast.ToString(re["createTime"]),
			TableRows:    cast.ToInt(re["tableRows"]),
			DataLength:   cast.ToInt64(re["dataLength"]),
			IndexLength:  cast.ToInt64(re["indexLength"]),
		})
	}
	return tables, nil
}

// GetDataTypes 正则提取字段类型中的关键字，
// 如 decimal(10,2)  提取decimal, 10 ,2
// 如:text 提取text,null,null
// 如:varchar(100)  提取varchar, 100
func (sd *SQLiteMetadata) getDataTypes(dataType string) (string, string, string) {
	matches := dataTypeRegexp.FindStringSubmatch(dataType)
	if len(matches) == 0 {
		return dataType, "", ""
	}
	return matches[1], matches[2], matches[3]
}

// 获取列元信息, 如列名等
func (sd *SQLiteMetadata) GetColumns(tableNames ...string) ([]dbi.Column, error) {
	columns := make([]dbi.Column, 0)
	for i := 0; i < len(tableNames); i++ {
		tableName := tableNames[i]
		// 表名必须作为标识符引用后拼入PRAGMA：直接插值会使含空格/分号/引号/注释符的表名报语法错误；
		// 且失败必须返回错误而非continue，否则调用方（如dump）会拿到空列集生 成无列的DDL/INSERT而静默丢数据。
		// 使用 table_xinfo 而非 table_info：后者不返回生成列（hidden=2/3），会导致数据页/编辑表/同步遗漏生成列。
		_, res, err := sd.di.Query(fmt.Sprintf("PRAGMA table_xinfo(%s)", sd.di.GetDialect().Quoter().QuoteIdent(tableName)))
		if err != nil {
			return nil, errorx.NewBizf("failed to get columns for table [%s]: %s", tableName, err.Error())
		}
		// PRAGMA 不携带生成列表达式，需从 sqlite_master 的建表原文解析补齐表达式与物化方式。
		_, ddlRows, ddlErr := sd.di.Query("SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?", tableName)
		if ddlErr != nil {
			return nil, errorx.NewBizf("failed to get table DDL for table [%s]: %s", tableName, ddlErr.Error())
		}
		generatedDefs := map[string]sqliteGeneratedColumnDef{}
		if len(ddlRows) > 0 {
			generatedDefs = parseSQLiteGeneratedColumns(cast.ToString(ddlRows[0]["sql"]))
		}
		for _, re := range res {
			// hidden=1 是虚拟表隐藏列，不属于真实业务列；hidden=2/3 为虚拟/存储生成列，必须保留。
			hidden := cast.ToInt(re["hidden"])
			if hidden == 1 {
				continue
			}
			// 默认值保留 dflt_value 的书写原文（带引号的字面量形态），由SQLGenerator统一按字面量语义
			// 还原并重新转义；若在此 ReplaceAll 删除内容中的全部单引号， 会使 DEFAULT 'it''s'
			// 的默认值失真为 its（结构迁移静默改变表定义）；若在此提前剥 引号，则 '(0)' 这类
			// 内容本身含括号的默认值会与表达式默认值无法区分而被丢弃
			defaultValue := cast.ToString(re["dflt_value"])

			// 切割类型和长度，如果长度内有逗号，则说明是decimal类型
			columnType := cast.ToString(re["type"])
			dataType, length, scale := sd.getDataTypes(columnType)
			pkPos := cast.ToInt(re["pk"])

			column := dbi.Column{
				TableName:     tableName,
				ColumnName:    cast.ToString(re["name"]),
				ColumnComment: "",
				Nullable:      cast.ToInt(re["notnull"]) != 1,
				// pk是列在主键内的序号（0表示非主键列），复合主键的所有列都是主键；
				// 若按 pk==1 只标记首个主键列，复合主键表迁移时其余主键列会静默失去主键约束
				IsPrimaryKey: pkPos != 0,
				// 仅 INTEGER 主键是 rowid 别名而具备自增语义；声明为其他类型的主键列（如text主键）
				// 不应标记自增，否则DDL重建时会被强制改写为 integer 主键（列类型静默改变）
				AutoIncrement: pkPos == 1 && strings.EqualFold(dataType, "INTEGER"),
				ColumnDefault: defaultValue,
				NumScale:      0,
			}

			if scale != "0" && scale != "" {
				column.NumPrecision = cast.ToInt(length)
				column.NumScale = cast.ToInt(scale)
				column.CharMaxLength = 0
			} else {
				column.CharMaxLength = cast.ToInt(length)
			}
			column.DataType = strings.ToLower(dataType)

			sd.di.GetDbDataType(column.DataType).FixColumn(&column)
			if hidden == 2 || hidden == 3 {
				kind := dbi.GenerationVirtual
				if hidden == 3 {
					kind = dbi.GenerationStored
				}
				def, ok := generatedDefs[strings.ToLower(column.ColumnName)]
				if ok && def.expr != "" {
					if def.kind != "" {
						kind = def.kind
					}
					dbi.MarkGeneratedColumn(&column, string(DbTypeSQLite), def.expr, kind)
				}
				if !column.IsGenerated {
					// 表达式解析失败时仍标记为生成列，至少保证 INSERT 列清单不会写入生成列
					column.IsGenerated = true
				}
				column.ColumnDefault = ""
				columns = append(columns, column)
				continue
			}
			// sqlite的dflt_value是建表原文：字面量恒带引号，不带引号的函 数调用/括号运算形态即表达式默认值
			dbi.MarkExprDefault(&column)
			columns = append(columns, column)
		}
	}
	return columns, nil
}

// sqliteGeneratedColumnDef 保存从 CREATE TABLE 原文解析出的生成列表达式与物化方式。
type sqliteGeneratedColumnDef struct {
	expr string
	kind string
}

// parseSQLiteGeneratedColumns 从 sqlite_master 的 CREATE TABLE 原文解析生成列定义：
// PRAGMA table_xinfo 只给出 hidden=2(virtual)/3(stored)，不提供派生表达式，需从 DDL 提取。
func parseSQLiteGeneratedColumns(ddl string) map[string]sqliteGeneratedColumnDef {
	result := map[string]sqliteGeneratedColumnDef{}
	tokens := tokenizer.New(ddl, sqlparserSqlite.Config).Tokens
	if len(tokens) == 0 {
		return result
	}
	// 定位表体左括号：从 CREATE 起第一个 '('（引用标识符内的括号是标识符 token，不会成为标点 token）
	bodyStart := -1
	for i := 0; i < len(tokens); i++ {
		if tokens[i].IsEOF() {
			break
		}
		if tokens[i].Type == tokenizer.TokenPunctuation && tokens[i].Value == "(" {
			bodyStart = i
			break
		}
	}
	if bodyStart < 0 {
		return result
	}

	// 按表体顶层逗号切分列定义/表约束段
	segments := make([][2]int, 0)
	depth := 0
	segStart := bodyStart + 1
	for i := bodyStart; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.IsEOF() {
			break
		}
		if tok.Type == tokenizer.TokenPunctuation {
			switch tok.Value {
			case "(":
				depth++
			case ")":
				depth--
				if depth == 0 {
					if i > segStart {
						segments = append(segments, [2]int{segStart, i})
					}
					segStart = i + 1
				}
			case ",":
				if depth == 1 {
					if i > segStart {
						segments = append(segments, [2]int{segStart, i})
					}
					segStart = i + 1
				}
			}
		}
		if depth == 0 && i > bodyStart {
			break
		}
	}

	for _, seg := range segments {
		start, end := seg[0], seg[1]
		if start >= end {
			continue
		}
		first := tokens[start]
		// 表级约束（PRIMARY KEY/UNIQUE/CHECK/FOREIGN KEY/CONSTRAINT）不是列定义
		if first.Type == tokenizer.TokenKeyword && first.IsKeyword("CONSTRAINT", "PRIMARY", "UNIQUE", "CHECK", "FOREIGN") {
			continue
		}
		if !isSQLiteNameToken(first) {
			continue
		}
		colName := sqliteQuoter.UnquoteIdent(first.Value)
		if colName == "" {
			continue
		}

		segDepth := 0
		for i := start + 1; i < end; i++ {
			tok := tokens[i]
			if tok.Type == tokenizer.TokenPunctuation {
				if tok.Value == "(" {
					segDepth++
				} else if tok.Value == ")" {
					segDepth--
				}
				continue
			}
			if segDepth != 0 || !tok.IsKeyword("AS") {
				continue
			}
			if i+1 >= end || tokens[i+1].Type != tokenizer.TokenPunctuation || tokens[i+1].Value != "(" {
				continue
			}
			openIdx := i + 1
			closeIdx := -1
			parenDepth := 0
			for j := openIdx; j < end; j++ {
				if tokens[j].Type != tokenizer.TokenPunctuation {
					continue
				}
				if tokens[j].Value == "(" {
					parenDepth++
				} else if tokens[j].Value == ")" {
					parenDepth--
					if parenDepth == 0 {
						closeIdx = j
						break
					}
				}
			}
			if closeIdx < 0 {
				break
			}
			expr := strings.TrimSpace(ddl[tokens[openIdx].End:tokens[closeIdx].Pos])
			if expr == "" {
				break
			}
			kind := dbi.GenerationVirtual
			for j := closeIdx + 1; j < end; j++ {
				if sqliteDDLWord(tokens[j], "STORED") {
					kind = dbi.GenerationStored
					break
				}
				if sqliteDDLWord(tokens[j], "VIRTUAL") {
					kind = dbi.GenerationVirtual
					break
				}
			}
			result[strings.ToLower(colName)] = sqliteGeneratedColumnDef{expr: expr, kind: kind}
			break
		}
	}
	return result
}

// GetPrimaryKeys 获取表的有序主键列名（PRAGMA table_info 的 pk 为键内序号）；无主键返回空切片
func (sd *SQLiteMetadata) GetPrimaryKeys(tableName string) ([]string, error) {
	_, res, err := sd.di.Query(fmt.Sprintf("PRAGMA table_info(%s)", sd.di.GetDialect().Quoter().QuoteIdent(tableName)))
	if err != nil {
		return nil, err
	}

	// pk 为 1 起的键内序号，按序号收集全部主键列（联合主键多列）
	maxSeq := 0
	for _, re := range res {
		if seq := cast.ToInt(re["pk"]); seq > maxSeq {
			maxSeq = seq
		}
	}
	pks := make([]string, 0, maxSeq)
	for pos := 1; pos <= maxSeq; pos++ {
		for _, re := range res {
			if cast.ToInt(re["pk"]) == pos {
				pks = append(pks, cast.ToString(re["name"]))
				break
			}
		}
	}

	// 无主键返回空切片（不报错、不兜底首列）
	return pks, nil
}

// 获取表索引信息
//
// 列名与唯一性均来自pragma（见SQLITE_INDEX_INFO模板）：约束生成的隐式索引在sqlite_master中
// 无sql文本，旧口径按sql正则提取会得到空列名，并使dump生成 DROP/CREATE 空列索引的非法语句
func (sd *SQLiteMetadata) GetTableIndex(tableName string) ([]dbi.Index, error) {
	// 模板以字符串字面量匹配表名，必须转义单引号，否则含单引号的表名会破坏SQL
	_, res, err := sd.di.Query(fmt.Sprintf(metaSQL.Get(SQLITE_INDEX_INFO_KEY), dbi.QuoteEscape(tableName)))
	if err != nil {
		return nil, err
	}

	indexes := make([]dbi.Index, 0)
	for _, re := range res {
		indexes = append(indexes, dbi.Index{
			IndexName:    cast.ToString(re["indexName"]),
			ColumnName:   cast.ToString(re["columnName"]),
			IndexType:    cast.ToString(re["indexType"]),
			IndexComment: cast.ToString(re["indexComment"]),
			IsUnique:     cast.ToBool(re["isUnique"]),
			SeqInIndex:   1,
			IsPrimaryKey: false,
		})
	}
	return indexes, nil
}

// 获取建表ddl
func (sd *SQLiteMetadata) GetTableDDL(tableName string, dropBeforeCreate bool) (string, error) {
	var builder strings.Builder

	if dropBeforeCreate {
		builder.WriteString(fmt.Sprintf("DROP TABLE IF EXISTS %s; \n\n", sd.di.GetDialect().Quoter().QuoteIdent(tableName)))
	}

	_, res, err := sd.di.Query("select sql from sqlite_master WHERE tbl_name=? order by type desc", tableName)
	if err != nil {
		return "", err
	}

	for _, re := range res {
		builder.WriteString(cast.ToString(re["sql"]) + "; \n\n")
	}

	return builder.String(), nil
}

func (sd *SQLiteMetadata) GetSchemas() ([]string, error) {
	return nil, nil
}
