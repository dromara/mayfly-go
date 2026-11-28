package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func TestRebindPgIndexDefinition(t *testing.T) {
	quote := dbi.DefaultQuoter.QuoteIdent
	tests := []struct {
		name       string
		definition string
		schema     string
		table      string
		want       string
	}{
		{
			name:       "普通源表改绑目标表",
			definition: "CREATE INDEX idx_order_user ON public.orders USING btree (user_id)",
			schema:     "target", table: "orders_new",
			want: "CREATE INDEX idx_order_user ON \"target\".\"orders_new\" USING btree (user_id)",
		},
		{
			name:       "带点号与空格标识符",
			definition: `CREATE INDEX "idx;on" ON "src.schema"."order table" USING btree ("id")`,
			schema:     "dst.schema", table: "order table 2",
			want: `CREATE INDEX "idx;on" ON "dst.schema"."order table 2" USING btree ("id")`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rebindPgIndexDefinition(tt.definition, tt.schema, tt.table, quote)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPgIndexCapabilitiesRejectUnsupportedFeatures(t *testing.T) {
	base := pgIndexCapabilities{Include: true, NullsNotDistinct: true, AccessMethods: map[string]bool{"btree": true}}
	index := dbi.Index{IndexName: "idx", IndexType: "btree", Definition: "CREATE INDEX idx ON t USING btree (id) INCLUDE (note) NULLS NOT DISTINCT"}
	require.NoError(t, validatePgIndexCapabilities(index, base))

	base.Include = false
	require.ErrorIs(t, validatePgIndexCapabilities(index, base), dbi.ErrUnsupportedSQL)
	base.Include, base.NullsNotDistinct = true, false
	require.ErrorIs(t, validatePgIndexCapabilities(index, base), dbi.ErrUnsupportedSQL)
	base.NullsNotDistinct, base.AccessMethods = true, map[string]bool{"gin": true}
	require.ErrorIs(t, validatePgIndexCapabilities(index, base), dbi.ErrUnsupportedSQL)
}

func TestPostgresGenAdvancedIndexRebindsTargetAndChecksCapabilities(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	gen.di.Schema = "target"
	gen.indexCapabilities = &pgIndexCapabilities{Include: true, AccessMethods: map[string]bool{"btree": true}}
	index := dbi.Index{
		IndexName: "idx_inc", IndexType: "btree", RequiresDefinition: true,
		Definition:       "CREATE INDEX idx_inc ON public.orders USING btree (id) INCLUDE (note)",
		DefinitionDbType: DbTypePostgres,
		Columns:          []dbi.IndexColumn{{Name: "id"}, {Name: "note", Include: true}},
	}

	sqls, err := gen.GenIndexDDL(dbi.Table{TableName: "orders_new"}, []dbi.Index{index})
	require.NoError(t, err)
	require.Len(t, sqls, 2)
	assert.Equal(t, `CREATE INDEX idx_inc ON "target"."orders_new" USING btree (id) INCLUDE (note)`, sqls[1])

	gen.indexCapabilities = &pgIndexCapabilities{AccessMethods: map[string]bool{"btree": true}}
	_, err = gen.GenIndexDDL(dbi.Table{TableName: "orders_new"}, []dbi.Index{index})
	require.ErrorIs(t, err, dbi.ErrUnsupportedSQL)
}

func TestPostgresGenSimpleIndexUsesStructuredColumns(t *testing.T) {
	gen := newTestSQLGenerator(DbTypePostgres)
	index := dbi.Index{
		IndexName:  "idx_comma",
		Columns:    []dbi.IndexColumn{{Name: "id,主键"}, {Name: "note"}},
		ColumnName: "id,主键,note",
	}
	sqls, err := gen.GenIndexDDL(dbi.Table{TableName: "t"}, []dbi.Index{index})
	require.NoError(t, err)
	require.Len(t, sqls, 2)
	assert.Equal(t, `CREATE INDEX "idx_comma" ON "t"("id,主键","note")`, sqls[1])
}
