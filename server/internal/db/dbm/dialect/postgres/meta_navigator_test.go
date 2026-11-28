package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	pq "gitee.com/liuzongyang/libpq"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

func TestPgsqlMetaSQLNavigatorTemplates(t *testing.T) {
	columnSQL := metaSQL.Get(PGSQL_COLUMN_MA_KEY)
	assert.Contains(t, columnSQL, "information_schema.columns")
	assert.Contains(t, columnSQL, "a.udt_name")
	assert.NotContains(t, columnSQL, "pg_constraint", "基础列查询不得依赖主键目录能力")
	for _, key := range []string{PGSQL_COLUMN_MA_KEY, PGSQL_INDEX_INFO_KEY, PGSQL_TABLE_KEYS_KEY} {
		lines := strings.Split(metaSQL.Get(key), "\n")
		executable := make([]string, 0, len(lines))
		for _, line := range lines {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") {
				executable = append(executable, line)
			}
		}
		sql := strings.Join(executable, "\n")
		assert.NotContains(t, sql, "LATERAL", "%s 不得依赖 PG9.3+ 语法", key)
		assert.NotContains(t, sql, "WITH ORDINALITY", "%s 不得依赖 PG9.3+ 语法", key)
	}
	assert.Contains(t, metaSQL.Get(PGSQL_COLUMN_PRIMARY_KEYS_STANDARD_KEY), "information_schema.key_column_usage")
	assert.Contains(t, metaSQL.Get(PGSQL_TABLE_KEYS_STANDARD_KEY), "information_schema.table_constraints")

	views := metaSQL.Get(PGSQL_VIEWS_KEY)
	assert.NotEmpty(t, views, "PGSQL_VIEWS 未被解析")
	assert.Contains(t, views, "relkind = 'v'")
	assert.Contains(t, views, "pg_get_viewdef")
	assert.Contains(t, views, "COALESCE(NULLIF('%s', ''), current_schema())")

	viewProbe := metaSQL.Get(PGSQL_SEQUENCE_VIEW_PROBE_KEY)
	assert.NotEmpty(t, viewProbe, "PGSQL_SEQUENCE_VIEW_PROBE 未被解析")
	assert.Contains(t, viewProbe, "pg_catalog.pg_sequences")
	assert.Contains(t, viewProbe, "cache_size, last_value")
	assert.Contains(t, viewProbe, "LIMIT 0")

	stateFnProbe := metaSQL.Get(PGSQL_SEQUENCE_STATE_FN_PROBE_KEY)
	assert.NotEmpty(t, stateFnProbe, "PGSQL_SEQUENCE_STATE_FN_PROBE 未被解析")
	assert.Contains(t, stateFnProbe, "v.cache_value, v.last_value")
	assert.Contains(t, stateFnProbe, "pg_sequence_last_value(NULL::oid)")
	assert.Contains(t, stateFnProbe, "LIMIT 0")

	standardProbe := metaSQL.Get(PGSQL_SEQUENCE_STANDARD_PROBE_KEY)
	assert.NotEmpty(t, standardProbe, "PGSQL_SEQUENCE_STANDARD_PROBE 未被解析")
	assert.Contains(t, standardProbe, "information_schema.sequences")
	assert.Contains(t, standardProbe, "LIMIT 0")

	existsSQL := metaSQL.Get(PGSQL_SEQUENCE_EXISTS_KEY)
	assert.NotEmpty(t, existsSQL, "PGSQL_SEQUENCE_EXISTS 未被解析")
	assert.Contains(t, existsSQL, "c.relkind IN ('S', 'L', 'z', 'Z')")

	base := metaSQL.Get(PGSQL_SEQUENCES_KEY)
	assert.NotEmpty(t, base, "PGSQL_SEQUENCES 未被解析")
	assert.Contains(t, base, "information_schema.sequences")
	assert.NotContains(t, base, "pg_sequences")
	assert.NotContains(t, base, "pg_sequence_last_value")

	view := metaSQL.Get(PGSQL_SEQUENCES_VIEW_KEY)
	assert.NotEmpty(t, view, "PGSQL_SEQUENCES_VIEW 未被解析")
	assert.Contains(t, view, "information_schema.sequences")
	assert.Contains(t, view, "pg_catalog.pg_sequences")
	assert.NotContains(t, view, "pg_sequence_last_value")

	stateFn := metaSQL.Get(PGSQL_SEQUENCES_STATE_FN_KEY)
	assert.NotEmpty(t, stateFn, "PGSQL_SEQUENCES_STATE_FN 未被解析")
	assert.Contains(t, stateFn, "information_schema.sequences")
	assert.Contains(t, stateFn, `"sequenceOid"`)
	assert.NotContains(t, stateFn, "pg_sequence_last_value")
	assert.NotContains(t, stateFn, "LATERAL")
	assert.NotContains(t, stateFn, "pg_catalog.pg_sequences")

	for _, key := range []string{PGSQL_SEQUENCES_KEY, PGSQL_SEQUENCES_VIEW_KEY, PGSQL_SEQUENCES_STATE_FN_KEY} {
		seqSQL := metaSQL.Get(key)
		assert.Contains(t, seqSQL, "c.relkind IN ('S', 'L', 'z', 'Z')", "%s 应覆盖 openGauss LARGE/GLOBAL SEQUENCE", key)
	}

	ddl := metaSQL.Get(PGSQL_VIEW_DDL_KEY)
	assert.NotEmpty(t, ddl, "PGSQL_VIEW_DDL 未被解析")
	assert.Contains(t, ddl, "pg_get_viewdef")
	assert.Contains(t, ddl, "COALESCE(NULLIF('%s', ''), current_schema())")
	assert.Contains(t, ddl, `c.relname = '%s'`)

	for _, key := range []string{PGSQL_SEQUENCE_DDL_VIEW_KEY, PGSQL_SEQUENCE_DDL_STATE_FN_KEY} {
		seqDDL := metaSQL.Get(key)
		assert.NotEmpty(t, seqDDL, "%s 未被解析", key)
		assert.Contains(t, seqDDL, "information_schema.sequences")
		assert.NotContains(t, seqDDL, "JOIN LATERAL")
		assert.NotContains(t, seqDDL, "quote_ident")
		assert.NotContains(t, seqDDL, "||")
	}
	assert.Contains(t, metaSQL.Get(PGSQL_SEQUENCE_DDL_VIEW_KEY), `"cacheSize"`)
	assert.Contains(t, metaSQL.Get(PGSQL_SEQUENCE_DDL_STATE_FN_KEY), `"sequenceOid"`)
	cacheSQL := metaSQL.Get(PGSQL_SEQUENCE_STATE_FN_CACHE_KEY)
	assert.Contains(t, cacheSQL, "SELECT * FROM pg_catalog.pg_sequence_last_value($1::oid)")
}

func TestPgsqlSequenceMetadataStrategiesWellFormed(t *testing.T) {
	require.NotEmpty(t, sequenceStrategies)
	names := make(map[string]bool)
	for _, strategy := range sequenceStrategies {
		name := strategy.Name()
		assert.NotEmpty(t, name)
		assert.False(t, names[name], "策略名重复: %s", name)
		names[name] = true
	}
	for _, name := range []string{SequenceStrategyPgSequences, SequenceStrategyStateFn, SequenceStrategyStandard} {
		assert.True(t, names[name], "内置策略缺失: %s", name)
	}
	for _, strategy := range sequenceStrategies {
		if strategy.Name() == SequenceStrategyStandard {
			assert.False(t, strategy.SupportsDefinition())
			assert.False(t, strategy.SupportsCache())
			assert.False(t, strategy.SupportsCurrentValue())
		}
	}
}

type sequenceMetadataTestBackend struct {
	dbi.DefaultBackend
	db *sql.DB
}

func (b *sequenceMetadataTestBackend) GetSQLDb(context.Context, *dbi.DbInfo) (*sql.DB, error) {
	return b.db, nil
}

func (b *sequenceMetadataTestBackend) GetDialect(di *dbi.DbInfo) dbi.Dialect {
	return &PgsqlDialect{di: di}
}

func (b *sequenceMetadataTestBackend) GetServerInfo(di *dbi.DbInfo) dbi.ServerInfo {
	return &PgsqlMetadata{di: di}
}

func (b *sequenceMetadataTestBackend) GetMetadataProvider(di *dbi.DbInfo) dbi.MetadataProvider {
	return &PgsqlMetadata{di: di}
}

func newPgsqlMetadataMock(t *testing.T, dbType dbi.DbType) (*PgsqlMetadata, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)

	backend := &sequenceMetadataTestBackend{db: db}
	conn, err := (&dbi.DbInfo{Type: dbType, Database: "test"}).Conn(context.Background(), backend)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, conn.Close())
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	return &PgsqlMetadata{di: conn.Info}, mock
}

func expectSequenceProbe(mock sqlmock.Sqlmock, key string, err error) {
	expectation := mock.ExpectQuery(regexp.QuoteMeta(metaSQL.Get(key)))
	if err != nil {
		expectation.WillReturnError(err)
		return
	}
	expectation.WillReturnRows(sqlmock.NewRows([]string{"ok"}).AddRow(1))
}

func expectSequenceCurrentValueProbe(mock sqlmock.Sqlmock, readable bool) {
	mock.ExpectQuery(regexp.QuoteMeta(pgSequenceCurrentValueProbeSQL)).
		WillReturnRows(sqlmock.NewRows([]string{"readable"}).AddRow(readable))
}

func expectSequenceList(mock sqlmock.Sqlmock, key, cacheSize, lastValue string) {
	expectedSQL := fmt.Sprintf(metaSQL.Get(key), dbi.QuoteEscape("public"))
	columns := []string{
		"schemaName", "seqName", "seqComment", "dataType", "startValue", "incrementBy",
		"minValue", "maxValue", "cacheSize", "isCycle", "lastValue",
	}
	values := []driver.Value{"public", "it_seq", "sequence comment", "bigint", "100", "5", "100", "999999", cacheSize, "true", lastValue}
	if key == PGSQL_SEQUENCES_STATE_FN_KEY {
		columns = append(columns, "sequenceOid")
		values = append(values, int64(42))
		values[8], values[10] = "", ""
	}
	mock.ExpectQuery(regexp.QuoteMeta(expectedSQL)).WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
	if key == PGSQL_SEQUENCES_STATE_FN_KEY {
		mock.ExpectQuery(regexp.QuoteMeta(metaSQL.Get(PGSQL_SEQUENCE_STATE_FN_CACHE_KEY))).WithArgs(int64(42)).
			WillReturnRows(sqlmock.NewRows([]string{"cache_value", "last_value"}).AddRow(cacheSize, lastValue))
	}
}

func requireSequenceObject(t *testing.T, objects []dbi.MetadataObject, cacheSize, lastValue string) {
	t.Helper()
	require.Len(t, objects, 1)
	assert.Equal(t, "it_seq", objects[0].Name)
	assert.Equal(t, "public", objects[0].Schema)
	assert.Equal(t, "sequence comment", objects[0].Comment)
	assert.Equal(t, map[string]any{
		"dataType": "bigint", "startValue": "100", "incrementBy": "5",
		"minValue": "100", "maxValue": "999999", "cacheSize": cacheSize,
		"isCycle": "true", "lastValue": lastValue,
	}, objects[0].Attrs)
}

func TestPgsqlSequenceCapabilitiesReflectSelectedStrategy(t *testing.T) {
	tests := []struct {
		name         string
		viewErr      error
		stateErr     error
		standardOK   bool
		probeCurrent bool
		want         dbi.SequenceCapabilities
	}{
		{"view", nil, nil, false, true, dbi.SequenceCapabilities{List: true, DefinitionDDL: true, Cache: true, CurrentValue: true}},
		{"state_function", &pq.Error{Code: "42P01"}, nil, false, true, dbi.SequenceCapabilities{List: true, DefinitionDDL: true, Cache: true, CurrentValue: true}},
		{"standard_only", &pq.Error{Code: "42P01"}, &pq.Error{Code: "42703"}, true, false, dbi.SequenceCapabilities{List: true}},
		{"usage_only", nil, nil, false, true, dbi.SequenceCapabilities{List: true, DefinitionDDL: true, Cache: true, CurrentValue: false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
			expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, tt.viewErr)
			if tt.viewErr != nil {
				expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, tt.stateErr)
			}
			if tt.standardOK {
				expectSequenceProbe(mock, PGSQL_SEQUENCE_STANDARD_PROBE_KEY, nil)
			}
			if tt.probeCurrent {
				expectSequenceCurrentValueProbe(mock, tt.want.CurrentValue)
			}
			mock.ExpectClose()

			caps, err := pd.SequenceCapabilities(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tt.want, caps)
		})
	}
}

func TestPgsqlSequenceCapabilitiesDoNotHideConnectionFailure(t *testing.T) {
	pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
	expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, nil)
	connectionErr := errors.New("connection lost")
	mock.ExpectQuery(regexp.QuoteMeta(pgSequenceCurrentValueProbeSQL)).WillReturnError(connectionErr)
	mock.ExpectClose()

	_, err := pd.SequenceCapabilities(context.Background())
	require.ErrorIs(t, err, connectionErr)
}

func TestPgsqlSequenceListStrategyOrderAndFallback(t *testing.T) {
	t.Run("view_preferred", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, nil)
		expectSequenceList(mock, PGSQL_SEQUENCES_VIEW_KEY, "7", "105")
		mock.ExpectClose()

		objects, err := pd.ListObjects(context.Background(), "public", dbi.KindSequence)
		require.NoError(t, err)
		requireSequenceObject(t, objects, "7", "105")
	})

	t.Run("view_probe_failure_falls_back_to_state_function", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeVastbase)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, nil)
		expectSequenceList(mock, PGSQL_SEQUENCES_STATE_FN_KEY, "7", "105")
		mock.ExpectClose()

		objects, err := pd.ListObjects(context.Background(), "public", dbi.KindSequence)
		require.NoError(t, err)
		requireSequenceObject(t, objects, "7", "105")
	})

	t.Run("view_query_failure_falls_back_to_state_function", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeKingbaseEs)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, nil)
		viewSQL := fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCES_VIEW_KEY), dbi.QuoteEscape("public"))
		mock.ExpectQuery(regexp.QuoteMeta(viewSQL)).WillReturnError(&pq.Error{Code: "42501"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, nil)
		expectSequenceList(mock, PGSQL_SEQUENCES_STATE_FN_KEY, "7", "105")
		mock.ExpectClose()

		objects, err := pd.ListObjects(context.Background(), "public", dbi.KindSequence)
		require.NoError(t, err)
		requireSequenceObject(t, objects, "7", "105")
	})

	t.Run("scalar_function_mismatch_falls_back_to_standard_view", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, &pq.Error{Code: "42703"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STANDARD_PROBE_KEY, nil)
		expectSequenceList(mock, PGSQL_SEQUENCES_KEY, "", "")
		mock.ExpectClose()

		objects, err := pd.ListObjects(context.Background(), "public", dbi.KindSequence)
		require.NoError(t, err)
		requireSequenceObject(t, objects, "", "")
	})

	t.Run("real_connection_error_is_not_hidden", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
		connectionErr := errors.New("connection lost")
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, connectionErr)
		mock.ExpectClose()

		objects, err := pd.ListObjects(context.Background(), "public", dbi.KindSequence)
		require.ErrorIs(t, err, connectionErr)
		assert.Nil(t, objects)
	})

	t.Run("all_capability_sources_unavailable", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeGauss)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, &pq.Error{Code: "42883"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STANDARD_PROBE_KEY, &pq.Error{Code: "42P01"})
		mock.ExpectClose()

		objects, err := pd.ListObjects(context.Background(), "public", dbi.KindSequence)
		require.Error(t, err)
		assert.Nil(t, objects)
		assert.Contains(t, err.Error(), "no usable sequence metadata strategy")
	})
}

func expectSequenceDDLMetadata(mock sqlmock.Sqlmock, key, schema, name, relkind, cacheSize string, oid int64) {
	expectedSQL := fmt.Sprintf(metaSQL.Get(key), dbi.QuoteEscape(schema), dbi.QuoteEscape(name))
	rows := sqlmock.NewRows([]string{
		"schemaName", "seqName", "dataType", "startValue", "incrementBy", "minValue",
		"maxValue", "cycleOption", "relkind", "cacheSize", "sequenceOid",
	}).AddRow(schema, name, "bigint", "100", "5", "100", "999999", "YES", relkind, cacheSize, oid)
	mock.ExpectQuery(regexp.QuoteMeta(expectedSQL)).WillReturnRows(rows)
}

func expectSequenceCache(mock sqlmock.Sqlmock, oid int64, cacheSize string) {
	mock.ExpectQuery(regexp.QuoteMeta(metaSQL.Get(PGSQL_SEQUENCE_STATE_FN_CACHE_KEY))).WithArgs(oid).WillReturnRows(
		sqlmock.NewRows([]string{"cache_value", "last_value"}).AddRow(cacheSize, "105"),
	)
}

func TestPgsqlSequenceDDLStrategyFallback(t *testing.T) {
	const expectedDDL = `CREATE SEQUENCE "public"."it'seq" AS bigint INCREMENT BY 5 MINVALUE 100 MAXVALUE 999999 START WITH 100 CACHE 7 CYCLE`

	t.Run("view_preferred", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, nil)
		expectSequenceDDLMetadata(mock, PGSQL_SEQUENCE_DDL_VIEW_KEY, "public", "it'seq", "S", "7", 0)
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it'seq")
		require.NoError(t, err)
		assert.Equal(t, expectedDDL, ddl)
	})

	t.Run("view_probe_failure_falls_back_to_state_function", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeVastbase)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, nil)
		expectSequenceDDLMetadata(mock, PGSQL_SEQUENCE_DDL_STATE_FN_KEY, "public", "it'seq", "S", "", 42)
		expectSequenceCache(mock, 42, "7")
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it'seq")
		require.NoError(t, err)
		assert.Equal(t, expectedDDL, ddl)
	})

	t.Run("view_query_failure_falls_back_to_state_function", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeKingbaseEs)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, nil)
		viewSQL := fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCE_DDL_VIEW_KEY), dbi.QuoteEscape("public"), dbi.QuoteEscape("it'seq"))
		mock.ExpectQuery(regexp.QuoteMeta(viewSQL)).WillReturnError(&pq.Error{Code: "42501"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, nil)
		expectSequenceDDLMetadata(mock, PGSQL_SEQUENCE_DDL_STATE_FN_KEY, "public", "it'seq", "S", "", 42)
		expectSequenceCache(mock, 42, "7")
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it'seq")
		require.NoError(t, err)
		assert.Equal(t, expectedDDL, ddl)
	})

	t.Run("real_connection_error_is_not_hidden", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
		connectionErr := errors.New("connection lost")
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, connectionErr)
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it_seq")
		require.ErrorIs(t, err, connectionErr)
		assert.Empty(t, ddl)
	})
}

func TestBuildPgsqlSequenceDDL(t *testing.T) {
	base := SequenceMetadata{
		Schema: `pub"lic`, Name: `it"seq`, DataType: "bigint",
		StartValue: "100", IncrementBy: "5", MinValue: "100",
		MaxValue: "999999", CacheSize: "7", Cycle: true,
	}
	tests := []struct {
		name    string
		relkind string
		want    string
	}{
		{"normal", "S", `CREATE SEQUENCE "pub""lic"."it""seq" AS bigint INCREMENT BY 5 MINVALUE 100 MAXVALUE 999999 START WITH 100 CACHE 7 CYCLE`},
		{"large", "L", `CREATE LARGE SEQUENCE "pub""lic"."it""seq" AS bigint INCREMENT BY 5 MINVALUE 100 MAXVALUE 999999 START WITH 100 CACHE 7 CYCLE`},
		{"global", "z", `CREATE SEQUENCE "pub""lic"."it""seq" AS bigint INCREMENT BY 5 MINVALUE 100 MAXVALUE 999999 START WITH 100 CACHE 7 CYCLE GLOBAL`},
		{"large_global", "Z", `CREATE LARGE SEQUENCE "pub""lic"."it""seq" AS bigint INCREMENT BY 5 MINVALUE 100 MAXVALUE 999999 START WITH 100 CACHE 7 CYCLE GLOBAL`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			definition := SequenceDefinition{SequenceMetadata: base}
			definition.RelKind = tt.relkind
			ddl, err := buildPgsqlSequenceDDL(definition)
			require.NoError(t, err)
			assert.Equal(t, tt.want, ddl)
		})
	}

	t.Run("missing_required_metadata", func(t *testing.T) {
		_, err := buildPgsqlSequenceDDL(SequenceDefinition{SequenceMetadata: SequenceMetadata{Schema: "public"}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "incomplete")
	})
}

func expectSequenceExists(mock sqlmock.Sqlmock, schema, name string, exists bool) {
	expectedSQL := fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCE_EXISTS_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(name))
	mock.ExpectQuery(regexp.QuoteMeta(expectedSQL)).WillReturnRows(
		sqlmock.NewRows([]string{"exists"}).AddRow(exists),
	)
}

func TestPgsqlSequenceDDLDistinguishesMissingAndUnavailable(t *testing.T) {
	t.Run("not_found", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeGauss)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceExists(mock, "public", "it_seq", false)
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it_seq")
		require.Error(t, err)
		assert.Empty(t, ddl)
		assert.Contains(t, err.Error(), "sequence not found")
	})

	t.Run("exists_but_cache_metadata_unavailable", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypeGauss)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, &pq.Error{Code: "42P01"})
		expectSequenceExists(mock, "public", "it_seq", true)
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it_seq")
		require.Error(t, err)
		assert.Empty(t, ddl)
		assert.Contains(t, err.Error(), "cache metadata cannot be read")
	})

	t.Run("exists_but_not_visible_to_current_user", func(t *testing.T) {
		pd, mock := newPgsqlMetadataMock(t, DbTypePostgres)
		expectSequenceProbe(mock, PGSQL_SEQUENCE_VIEW_PROBE_KEY, nil)
		viewSQL := fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCE_DDL_VIEW_KEY), dbi.QuoteEscape("public"), dbi.QuoteEscape("it_seq"))
		mock.ExpectQuery(regexp.QuoteMeta(viewSQL)).WillReturnRows(sqlmock.NewRows([]string{"schemaName"}))
		expectSequenceProbe(mock, PGSQL_SEQUENCE_STATE_FN_PROBE_KEY, &pq.Error{Code: "42703"})
		expectSequenceExists(mock, "public", "it_seq", true)
		mock.ExpectClose()

		ddl, err := pd.ObjectDDL(context.Background(), "public", dbi.KindSequence, "it_seq")
		require.Error(t, err)
		assert.Empty(t, ddl)
		assert.Contains(t, err.Error(), "cache metadata cannot be read")
	})
}

func TestParseSequenceMetadataBool(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  bool
	}{
		{"postgres_true", "t", true},
		{"postgres_false", "f", false},
		{"string_true", "true", true},
		{"string_false", "false", false},
		{"bool_true", true, true},
		{"bool_false", false, false},
		{"bytes_true", []byte("t"), true},
		{"nil", nil, false},
		{"invalid", "unknown", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, parseSequenceMetadataBool(tt.value))
		})
	}
}

func TestIsPgCapabilityError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"undefined_table", &pq.Error{Code: "42P01"}, true},
		{"undefined_column", &pq.Error{Code: "42703"}, true},
		{"undefined_function", &pq.Error{Code: "42883"}, true},
		{"signature_mismatch", &pq.Error{Code: "42804"}, true},
		{"permission_denied", &pq.Error{Code: "42501"}, true},
		{"feature_not_supported", &pq.Error{Code: "0A000"}, true},
		{"syntax_not_supported", &pq.Error{Code: "42601"}, true},
		{"invalid_parameter", &pq.Error{Code: "22023"}, false},
		{"cancelled", context.Canceled, false},
		{"deadline", context.DeadlineExceeded, false},
		{"bad_connection", driver.ErrBadConn, false},
		{"unknown_error", errors.New("unknown"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isPgCapabilityError(tt.err))
		})
	}
}
