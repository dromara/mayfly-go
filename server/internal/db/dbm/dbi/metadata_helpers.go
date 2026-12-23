package dbi

import (
	"mayfly-go/pkg/errorx"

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
