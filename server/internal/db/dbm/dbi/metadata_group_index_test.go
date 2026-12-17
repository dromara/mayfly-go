package dbi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGroupIndexColumnsMergesCapabilities 同索引后续行才带表达式/高级索引能力位时，
// 分组后必须把 RequiresDefinition/IsUnique/IsPrimaryKey/IndexType 合并上抛，不得丢失。
func TestGroupIndexColumnsMergesCapabilities(t *testing.T) {
	rows := []Index{
		{IndexName: "IDX_MIX", ColumnName: "A", SeqInIndex: 1, Columns: []IndexColumn{{Name: "A"}}},
		{
			IndexName:          "IDX_MIX",
			ColumnName:         "UPPER(B)",
			SeqInIndex:         2,
			IsUnique:           true,
			RequiresDefinition: true,
			IndexType:          "FUNCTION-BASED NORMAL",
			Columns:            []IndexColumn{{Expression: "UPPER(B)", Definition: "UPPER(B)"}},
		},
	}
	grouped := GroupIndexColumns(rows)
	require.Len(t, grouped, 1)
	index := grouped[0]
	assert.Equal(t, "A,UPPER(B)", index.ColumnName)
	require.Len(t, index.Columns, 2)
	assert.Equal(t, "A", index.Columns[0].Name)
	assert.Equal(t, "UPPER(B)", index.Columns[1].Expression)
	assert.True(t, index.RequiresDefinition, "后续行的能力位必须合并到分组结果")
	assert.True(t, index.IsUnique)
	assert.Equal(t, "FUNCTION-BASED NORMAL", index.IndexType, "首行缺失的类型由后续行回填")

	_, err := PortableIndexColumnNames(index)
	require.Error(t, err, "高级索引不得被当作普通列索引静默重建")
	assert.ErrorIs(t, err, ErrUnsupportedSQL)
}
