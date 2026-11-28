package clickhouse

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func TestClickHouseGenIndexDDLUnsupported(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenIndexDDL(dbi.Table{TableName: "t_user"}, []dbi.Index{{IndexName: "idx", ColumnName: "id"}})
	require.ErrorIs(t, err, dbi.ErrUnsupportedSQL)
	assert.Nil(t, sqls)
}

func TestClickHouseGenTruncate(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenTruncate("t_user")
	require.ErrorIs(t, err, dbi.ErrUnsupportedSQL)
	assert.Nil(t, sqls)
}

func TestClickHouseGenBatchDelete_SinglePK(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenBatchDelete("t_user", []string{"id"}, [][]any{{1}, {2}, {3}}, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "ALTER TABLE")
	assert.Contains(t, sqls[0], "DELETE WHERE")
	assert.Contains(t, sqls[0], "`id` NOT IN ('1', '2', '3')")
}

func TestClickHouseGenBatchDelete_CompositePK(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenBatchDelete("t_user", []string{"k1", "k2"}, [][]any{{1, "a"}, {2, "b"}}, nil)
	require.NoError(t, err)
	assert.Len(t, sqls, 1)
	assert.Contains(t, sqls[0], "(`k1`, `k2`) NOT IN (('1', 'a'), ('2', 'b'))")
}

func TestClickHouseGenBatchDelete_EmptyInput(t *testing.T) {
	gen := newTestSQLGenerator()
	sqls, err := gen.GenBatchDelete("t", nil, nil, nil)
	require.NoError(t, err)
	assert.Nil(t, sqls)
	sqls, err = gen.GenBatchDelete("t", []string{"id"}, [][]any{}, nil)
	require.NoError(t, err)
	assert.Nil(t, sqls)
}
