package dbi

import (
	"fmt"
	"strings"

	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"

	"github.com/spf13/cast"
)

func QueryDbServer(di *DbInfo, query, versionColumn string) (*DbServer, error) {
	_, res, err := di.Query(query)
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errorx.NewBiz("failed to get database version: empty result")
	}
	ds := &DbServer{Version: cast.ToString(res[0][versionColumn])}
	ParseDbVersion(ds)
	return ds, nil
}

// QueryDbNames 执行方言的库名查询，按列名提取库名清单。
func QueryDbNames(di *DbInfo, query, nameColumn string) ([]string, error) {
	_, res, err := di.Query(query)
	if err != nil {
		return nil, err
	}
	databases := make([]string, 0, len(res))
	for _, row := range res {
		databases = append(databases, cast.ToString(row[nameColumn]))
	}
	return databases, nil
}

// QuoteTableNames 将表名列表归一（按方言 quoter 去引用）并转义为 SQL IN 列表字面量：'a','b'。
// escape 为方言的单引号转义函数：mysql 传 QuoteEscapeBackslash，其余方言传 QuoteEscape。
func QuoteTableNames(di *DbInfo, tableNames []string, escape func(string) string) string {
	quoter := di.GetDialect().Quoter()
	return strings.Join(collx.ArrayMap(tableNames, func(name string) string {
		return fmt.Sprintf("'%s'", escape(quoter.Trim(name)))
	}), ",")
}

// QueryTablesByName 按表名批量查询表元信息：模板变量 tableNames 注入转义后的表名 IN 列表，
// 查询结果经 mapRow 映射为 Table；queryArgs 为模板之外的额外查询参数（如 mssql 的 schema）。
func QueryTablesByName(di *DbInfo, template string, tableNames []string, escape func(string) string, mapRow func(map[string]any) Table, queryArgs ...any) ([]Table, error) {
	sql, err := stringx.TemplateParse(template, collx.M{"tableNames": QuoteTableNames(di, tableNames, escape)})
	if err != nil {
		return nil, err
	}
	_, rows, err := di.Query(sql, queryArgs...)
	if err != nil {
		return nil, err
	}
	tables := make([]Table, 0, len(rows))
	for _, row := range rows {
		tables = append(tables, mapRow(row))
	}
	return tables, nil
}

// DBMSObjectDDL 用 DBMS_METADATA.GET_DDL 取 Oracle 兼容数据库对象的权威 DDL（dm / oracle 共用）。
// 对象名与 schema 均按值转义嵌入；schema 为空时回退当前模式。
func DBMSObjectDDL(di *DbInfo, schema string, kind ObjectKind, name string) (string, error) {
	var objectType string
	switch kind {
	case KindView:
		objectType = "VIEW"
	case KindSequence:
		objectType = "SEQUENCE"
	default:
		return "", ErrUnsupportedKind
	}
	sql := fmt.Sprintf(`SELECT DBMS_METADATA.GET_DDL('%s', '%s', '%s') AS "ddl" FROM DUAL`, objectType, QuoteEscape(name), QuoteEscape(schema))
	_, res, err := di.Query(sql)
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "", errorx.NewBizf("%s not found: %s", objectType, name)
	}
	return cast.ToString(res[0]["ddl"]), nil
}

// PrimaryKeyNames 从列元数据提取有序主键列名。
// 无列（表不存在）时报错；无主键返回空切片（不兜底首列）。
func PrimaryKeyNames(tableName string, columns []Column) ([]string, error) {
	if len(columns) == 0 {
		return nil, errorx.NewBizf("[%s] 表不存在", tableName)
	}
	pks := make([]string, 0, 2)
	for _, col := range columns {
		if col.IsPrimaryKey {
			pks = append(pks, col.ColumnName)
		}
	}
	return pks, nil
}
