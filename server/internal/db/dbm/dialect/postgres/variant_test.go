package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func TestPGVariantBuiltins(t *testing.T) {
	tests := []struct {
		dbType    dbi.DbType
		defaultDB string
		version   dbi.DbVersion
		upsert    PGUpsertMode
		dsn       string
	}{
		{DbTypePostgres, "postgres", "", PGUpsertOnConflict, ""},
		{DbTypeGauss, "postgres", "gauss", PGUpsertGauss, "dbtype=gauss"},
		{DbTypeKingbaseEs, "security", "kingbaseEs", PGUpsertOnConflict, ""},
		{DbTypeVastbase, "vastbase", "vastbase", PGUpsertOnConflict, ""},
	}
	for _, tt := range tests {
		t.Run(string(tt.dbType), func(t *testing.T) {
			variant := pgVariantFor(tt.dbType)
			assert.Equal(t, tt.defaultDB, variant.DefaultDB)
			assert.Equal(t, tt.version, variant.CompatibleVersion)
			assert.Equal(t, tt.upsert, variant.Upsert)
			assert.Equal(t, tt.dsn, variant.DSNParam)
			assert.True(t, dbi.SameSyntaxFamily(tt.dbType, DbTypePostgres))
		})
	}
}

func TestPGVariantDuplicateRegistrationPanics(t *testing.T) {
	assert.Panics(t, func() {
		RegisterPGVariant(PGVariant{DbType: DbTypePostgres, DefaultDB: "postgres"})
	})
}

func TestPGVariantCanLimitSequenceStrategies(t *testing.T) {
	variantType := dbi.DbType("test-pg-standard-only")
	RegisterPGVariant(PGVariant{
		DbType: variantType, DefaultDB: "postgres",
		SequenceStrategies: []string{SequenceStrategyStandard},
	})
	pd := &PgsqlMetadata{di: &dbi.DbInfo{Type: variantType}}
	strategies := pd.sequenceStrategies()
	require.Len(t, strategies, 1)
	assert.Equal(t, SequenceStrategyStandard, strategies[0].Name())
}

func TestPGVariantBackendCapabilitiesAreExplicit(t *testing.T) {
	caps := NewBackend(DbTypeVastbase).GetCapabilities()
	require.True(t, caps.Has(dbi.FeatSequences))
	assert.True(t, caps.NamespaceHierarchy.HasSchema)
}
