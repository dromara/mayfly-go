package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func TestParsePgCatalogVector(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  []int
	}{
		{"conkey braces and commas", "{5,6}", []int{5, 6}},
		{"indkey spaces", "1 2 0", []int{1, 2, 0}},
		{"mixed separators", "{1, 2\t3\n4}", []int{1, 2, 3, 4}},
		{"empty", "{}", []int{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parsePgCatalogVector(tt.value)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	_, err := parsePgCatalogVector("1 nope 3")
	require.Error(t, err)
}

func TestParsePgKeyConstraintsUsesConkeyOrder(t *testing.T) {
	rows := []map[string]any{
		{"keyName": "pk_t", "keyType": "PRIMARY KEY", "columnName": "b", "columnAttnum": 2, "keyAttnums": "{1,2}"},
		{"keyName": "pk_t", "keyType": "PRIMARY KEY", "columnName": "a", "columnAttnum": 1, "keyAttnums": "{1,2}"},
		{"keyName": "uk_t", "keyType": "UNIQUE", "columnName": "y", "columnAttnum": 4, "keyAttnums": "{3,4}"},
		{"keyName": "uk_t", "keyType": "UNIQUE", "columnName": "x", "columnAttnum": 3, "keyAttnums": "{3,4}"},
	}
	keys, err := parsePgKeyConstraints(rows)
	require.NoError(t, err)
	require.Len(t, keys, 2)
	assert.Equal(t, dbi.KeyConstraint{
		Name: "pk_t", Type: dbi.KeyTypePrimary, OrderKnown: true,
		Columns: []dbi.KeyColumn{{Name: "a", Ordinal: 1}, {Name: "b", Ordinal: 2}},
	}, keys[0])
	assert.Equal(t, []dbi.KeyColumn{{Name: "x", Ordinal: 1}, {Name: "y", Ordinal: 2}}, keys[1].Columns)
}

func TestParsePgKeyConstraintsSkipsPermissionHiddenMembers(t *testing.T) {
	rows := []map[string]any{{
		"keyName": "t_pkey", "keyType": "PRIMARY KEY", "columnName": "a", "columnAttnum": 1, "keyAttnums": "{1,2}",
	}}
	keys, err := parsePgKeyConstraints(rows)
	require.NoError(t, err)
	assert.Empty(t, keys, "不得返回缺列的残缺主键")
}

func TestApplyPgPrimaryKeyOrdinals(t *testing.T) {
	columns := []dbi.Column{{TableName: "t", ColumnName: "b"}, {TableName: "t", ColumnName: "a"}}
	rows := []map[string]any{
		{"tableName": "t", "columnName": "b", "columnAttnum": 2, "keyAttnums": "{1,2}"},
		{"tableName": "t", "columnName": "a", "columnAttnum": 1, "keyAttnums": "{1,2}"},
	}
	require.NoError(t, applyPgPrimaryKeyOrdinals(columns, rows))
	assert.Equal(t, 2, columns[0].PrimaryKeyOrdinal)
	assert.Equal(t, 1, columns[1].PrimaryKeyOrdinal)
}

func TestApplyStandardPrimaryKeyMetadataSortsByTablePosition(t *testing.T) {
	columns := []dbi.Column{{TableName: "t", ColumnName: "b"}, {TableName: "t", ColumnName: "a"}}
	rows := []map[string]any{
		{"tableName": "t", "columnName": "b", "columnPosition": 2},
		{"tableName": "t", "columnName": "a", "columnPosition": 1},
	}
	require.NoError(t, applyStandardPrimaryKeyMetadata(columns, rows))
	assert.True(t, columns[0].IsPrimaryKey)
	assert.True(t, columns[1].IsPrimaryKey)
	assert.Zero(t, columns[0].PrimaryKeyOrdinal)
	assert.Zero(t, columns[1].PrimaryKeyOrdinal)
}

func TestBuildPgIndexesUsesBareNamesAndResolvesExpressions(t *testing.T) {
	rows := []map[string]any{
		{"indexName": "idx;名 --x", "IndexType": "btree", "isUnique": 1, "indexDef": "CREATE INDEX idx ON t USING btree (a, lower(note), note)", "indexKey": "2 0 3", "indexRelid": 42, "columnAttnum": 2, "columnName": "id 主键;号"},
		{"indexName": "idx;名 --x", "IndexType": "btree", "isUnique": 1, "indexDef": "CREATE INDEX idx ON t USING btree (a, lower(note), note)", "indexKey": "2 0 3", "indexRelid": 42, "columnAttnum": 3, "columnName": "note"},
	}
	resolver := func(requests []pgIndexKeyRef) (map[pgIndexKeyRef]string, error) {
		return map[pgIndexKeyRef]string{
			{indexRelID: 42, ordinal: 1}: `"id 主键;号"`,
			{indexRelID: 42, ordinal: 2}: "lower(note)",
			{indexRelID: 42, ordinal: 3}: "note",
		}, nil
	}
	indexes, err := buildPgIndexes(rows, DbTypeVastbase, map[int64]int{42: 2}, resolver)
	require.NoError(t, err)
	require.Len(t, indexes, 1)
	assert.Equal(t, "id 主键;号,lower(note)", indexes[0].ColumnName)
	assert.Len(t, indexes[0].Columns, 3)
	assert.True(t, indexes[0].Columns[2].Include)
	assert.True(t, indexes[0].RequiresDefinition)
	assert.Equal(t, 1, indexes[0].SeqInIndex)
	assert.Equal(t, DbTypeVastbase, indexes[0].DefinitionDbType)
}

func TestBuildPgIndexesRejectsMalformedVector(t *testing.T) {
	_, err := buildPgIndexes([]map[string]any{{"indexName": "idx", "indexKey": "1 nope"}}, DbTypePostgres, nil, nil)
	require.Error(t, err)
}

func TestApplyPgPrimaryKeyOrdinalsRejectsMissingAttnum(t *testing.T) {
	columns := []dbi.Column{{TableName: "t", ColumnName: "a"}}
	rows := []map[string]any{{"tableName": "t", "columnName": "a", "columnAttnum": 2, "keyAttnums": "{1}"}}
	require.Error(t, applyPgPrimaryKeyOrdinals(columns, rows))
}

func TestBuildPgIndexesRejectsEmptyExpression(t *testing.T) {
	rows := []map[string]any{{"indexName": "idx", "indexKey": "0", "indexRelid": 42}}
	_, err := buildPgIndexes(rows, DbTypePostgres, nil, func([]pgIndexKeyRef) (map[pgIndexKeyRef]string, error) {
		return map[pgIndexKeyRef]string{{indexRelID: 42, ordinal: 1}: ""}, nil
	})
	require.Error(t, err)
}
