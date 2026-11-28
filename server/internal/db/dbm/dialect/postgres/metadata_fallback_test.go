package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	pq "gitee.com/liuzongyang/libpq"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func expectPgColumns(mock sqlmock.Sqlmock, tableLiteral string) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_MA_KEY), tableLiteral)
	mock.ExpectQuery(regexp.QuoteMeta(sql)).WillReturnRows(sqlmock.NewRows([]string{
		"tableName", "columnName", "nullable", "dataType", "charMaxLength", "numPrecision",
		"columnDefault", "numScale", "autoIncrement", "columnComment",
	}).AddRow("t", "id", "NO", "int4", nil, 32, nil, 0, 0, ""))
}

func expectPgGeneratedColumns(mock sqlmock.Sqlmock, tableLiteral string) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_GENERATED_COLUMNS_KEY), tableLiteral)
	mock.ExpectQuery(regexp.QuoteMeta(sql)).WillReturnRows(sqlmock.NewRows([]string{
		"tableName", "columnName", "kind", "identity", "expr",
	}))
}

func TestPgsqlColumnsFallBackToStandardPrimaryKeys(t *testing.T) {
	pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
	const tableLiteral = "'t'"
	expectPgColumns(mock, tableLiteral)

	catalogSQL := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_KEY), tableLiteral)
	mock.ExpectQuery(regexp.QuoteMeta(catalogSQL)).WillReturnError(&pq.Error{Code: "42P01"})
	standardSQL := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_STANDARD_KEY), tableLiteral)
	mock.ExpectQuery(regexp.QuoteMeta(standardSQL)).WillReturnRows(sqlmock.NewRows([]string{
		"tableName", "keyName", "columnName", "columnPosition",
	}).AddRow("t", "t_pkey", "id", 1))
	expectPgGeneratedColumns(mock, tableLiteral)
	mock.ExpectClose()

	columns, err := pd.GetColumns("t")
	require.NoError(t, err)
	require.Len(t, columns, 1)
	assert.True(t, columns[0].IsPrimaryKey)
	assert.Zero(t, columns[0].PrimaryKeyOrdinal, "标准视图不能伪造约束内顺序")
}

func TestPgsqlColumnsRemainReadableWithoutPrimaryKeyCapability(t *testing.T) {
	pd, mock := newPgsqlMetadataMock(t, DbTypeVastbase)
	const tableLiteral = "'t'"
	expectPgColumns(mock, tableLiteral)

	catalogSQL := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_KEY), tableLiteral)
	mock.ExpectQuery(regexp.QuoteMeta(catalogSQL)).WillReturnError(&pq.Error{Code: "42P01"})
	standardSQL := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_STANDARD_KEY), tableLiteral)
	mock.ExpectQuery(regexp.QuoteMeta(standardSQL)).WillReturnError(&pq.Error{Code: "0A000"})
	expectPgGeneratedColumns(mock, tableLiteral)
	mock.ExpectClose()

	columns, err := pd.GetColumns("t")
	require.NoError(t, err, "主键增强能力缺失不得拖挂基础列信息")
	require.Len(t, columns, 1)
	assert.False(t, columns[0].IsPrimaryKey)
	assert.Zero(t, columns[0].PrimaryKeyOrdinal)
}

func TestPgsqlColumnsDoNotHideConnectionFailure(t *testing.T) {
	pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
	const tableLiteral = "'t'"
	expectPgColumns(mock, tableLiteral)
	catalogSQL := fmt.Sprintf(metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_KEY), tableLiteral)
	connectionErr := errors.New("connection lost")
	mock.ExpectQuery(regexp.QuoteMeta(catalogSQL)).WillReturnError(connectionErr)
	mock.ExpectClose()

	_, err := pd.GetColumns("t")
	require.ErrorIs(t, err, connectionErr)
}

func TestPgsqlKeysFallBackToInformationSchema(t *testing.T) {
	pd, mock := newPgsqlMetadataMock(t, DbTypeVastbase)
	catalogSQL := fmt.Sprintf(metaSQL.Get(PGSQL_TABLE_KEYS_KEY), "", "t")
	mock.ExpectQuery(regexp.QuoteMeta(catalogSQL)).WillReturnError(&pq.Error{Code: "42P01"})
	standardSQL := fmt.Sprintf(metaSQL.Get(PGSQL_TABLE_KEYS_STANDARD_KEY), "", "t")
	mock.ExpectQuery(regexp.QuoteMeta(standardSQL)).WillReturnRows(sqlmock.NewRows([]string{
		"keyName", "keyType", "columnName", "columnPosition",
	}).AddRow("t_pkey", "PRIMARY KEY", "b", 2).AddRow("t_pkey", "PRIMARY KEY", "a", 1))
	mock.ExpectClose()

	keys, err := pd.GetKeys(context.Background(), "", "t")
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.False(t, keys[0].OrderKnown)
	assert.Equal(t, []dbi.KeyColumn{{Name: "a", Ordinal: 0}, {Name: "b", Ordinal: 0}}, keys[0].Columns)
}

func TestPgsqlKeysDoNotHideConnectionFailure(t *testing.T) {
	pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
	catalogSQL := fmt.Sprintf(metaSQL.Get(PGSQL_TABLE_KEYS_KEY), "", "t")
	connectionErr := errors.New("connection lost")
	mock.ExpectQuery(regexp.QuoteMeta(catalogSQL)).WillReturnError(connectionErr)
	mock.ExpectClose()

	_, err := pd.GetKeys(context.Background(), "", "t")
	require.ErrorIs(t, err, connectionErr)
}
