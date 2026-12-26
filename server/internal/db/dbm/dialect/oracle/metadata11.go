package oracle

import (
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
	return od.getColumns(ORACLE11_COLUMN_MA_KEY, tableNames...)
}

// GetTableDDL 显式转发到带 md 的公共实现，确保列内省走 11g 覆写（不查询 11g 不存在的 IDENTITY_COLUMN 列）。
func (od *OracleMetadata11) GetTableDDL(tableName string, dropBeforeCreate bool) (string, error) {
	return generateOracleTableDDL(&od.OracleMetadata, od, tableName, dropBeforeCreate)
}
