package oracle

import (
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
)

const (
	ORACLE11_COLUMN_MA_KEY = "ORACLE11_COLUMN_MA"
)

type OracleMetadata11 struct {
	OracleMetadata
}

// GetColumns 11g 专用列内省：与 12c+ 唯一差异是不读 IDENTITY_COLUMN（11g 无该列，引用即 ORA-00904），
// owner 谓词与行映射均复用 OracleMetadata，避免两段实现漂移。
func (od *OracleMetadata11) GetColumns(tableNames ...string) ([]dbi.Column, error) {
	tableName := splitTableNames(od.di, tableNames)

	// 如果表数量超过了1000，需要分批查询
	if len(tableNames) > 1000 {
		columns := make([]dbi.Column, 0)
		for i := 0; i < len(tableNames); i += 1000 {
			end := i + 1000
			if end > len(tableNames) {
				end = len(tableNames)
			}
			cols, err := od.GetColumns(tableNames[i:end]...)
			if err != nil {
				return nil, err
			}
			columns = append(columns, cols...)
		}
		return columns, nil
	}

	_, res, err := od.di.Query(fmt.Sprintf(metaSQL.Get(ORACLE11_COLUMN_MA_KEY), od.ownerExpr(), tableName))
	if err != nil {
		return nil, err
	}
	return od.oracleColumns(res), nil
}

// GetTableDDL 显式转发到带 md 的公共实现，确保列内省走 11g 覆写（不查询 11g 不存在的 IDENTITY_COLUMN 列）。
func (od *OracleMetadata11) GetTableDDL(tableName string, dropBeforeCreate bool) (string, error) {
	return generateOracleTableDDL(&od.OracleMetadata, od, tableName, dropBeforeCreate)
}
