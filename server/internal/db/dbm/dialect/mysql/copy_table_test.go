package mysql

import (
	"testing"

	"mayfly-go/internal/db/dbm/dbi"

	"github.com/stretchr/testify/assert"
)

func TestMysqlInsertableColumns(t *testing.T) {
	quote := func(s string) string { return "`" + s + "`" }
	columns := []dbi.Column{
		{ColumnName: "id"},
		{ColumnName: "a"},
		{ColumnName: "g_virtual", IsGenerated: true},
		{ColumnName: "g_stored", IsGenerated: true},
	}
	assert.Equal(t, []string{"`id`", "`a`"}, mysqlInsertableColumns(columns, quote))
	assert.Empty(t, mysqlInsertableColumns([]dbi.Column{{ColumnName: "g", IsGenerated: true}}, quote))
}
