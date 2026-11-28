package mask

import (
	"errors"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	masksvc "mayfly-go/internal/db/domain/mask"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tableTagMaskPlan(t *testing.T) *masksvc.Plan {
	t.Helper()
	alg, err := masksvc.Get(masksvc.AlgoFull)
	require.NoError(t, err)
	plan, err := masksvc.NewPlan(nil, []*masksvc.ColumnTag{{
		TableName: "t_user", ColumnName: "phone", Action: masksvc.TagActionBind, Algorithm: alg,
	}})
	require.NoError(t, err)
	return plan
}

func assertLineageMasksAll(t *testing.T, sql string, row map[string]any) {
	t.Helper()
	parser := new(mssql.MssqlParser)
	stmt, err := parser.Parse(sql)
	require.NoError(t, err)
	columns := make([]*dbi.QueryColumn, 0, len(row))
	for key := range row {
		columns = append(columns, &dbi.QueryColumn{Key: key, Name: key})
	}
	masker := buildRowMaskerFromPlan(tableTagMaskPlan(t), "", "app", stmt, columns, parser, tokenizer.StdConfig, nil)
	require.NotNil(t, masker)
	masker.MaskRow(row)
	for key, value := range row {
		assert.Equal(t, strings.Repeat("*", len([]rune(value.(string)))), row[key], "结果列 %s 必须保守遮盖", key)
	}
}

func TestInnerUnionMergesByOutputPosition(t *testing.T) {
	parser := new(mssql.MssqlParser)
	stmt, err := parser.Parse("WITH c AS (SELECT amount AS p FROM t_order UNION SELECT phone AS q FROM t_user) SELECT p FROM c")
	require.NoError(t, err)
	lineage := buildStmtLineage(stmt, []string{"p"}, tableTagMaskPlan(t), "", "app", parser, tokenizer.StdConfig, 0, nil, nil)
	require.False(t, lineage.unknown)
	row := map[string]any{"p": "99.5"}
	assertLineageMasksAll(t, "WITH c AS (SELECT amount AS p FROM t_order UNION SELECT phone AS q FROM t_user) SELECT p FROM c", row)
}

func TestNestedUnionFlattensAllAlternatives(t *testing.T) {
	row := map[string]any{"p": "99.5"}
	assertLineageMasksAll(t, "WITH a AS (SELECT amount AS p FROM t_order UNION SELECT phone AS p FROM t_user), c AS (SELECT p FROM a UNION SELECT address AS p FROM t_order) SELECT p FROM c", row)
}

func TestCteStarInDerivedTableUsesRealSourceTable(t *testing.T) {
	row := map[string]any{"phone": "13800001234"}
	assertLineageMasksAll(t, "WITH c AS (SELECT * FROM t_user) SELECT d.phone FROM (SELECT * FROM c) d", row)
}

func TestDerivedDuplicateColumnsFailClosed(t *testing.T) {
	row := map[string]any{"phone": "13800001234", "phone1": "13900002345"}
	assertLineageMasksAll(t, "SELECT a.*, b.* FROM (SELECT phone FROM t_user) a CROSS JOIN (SELECT phone FROM t_user) b", row)
}

func TestInnerMultiSourceExpressionFailsClosed(t *testing.T) {
	row := map[string]any{"p": "13800001234"}
	assertLineageMasksAll(t, "WITH c AS (SELECT COALESCE(address, phone) AS p FROM t_user) SELECT p FROM c", row)
}

func TestSingleParenthesizedIdentifierRejectsCompositeExpression(t *testing.T) {
	if column, ok := singleParenthesizedIdentifier("phone || UPPER(address)", tokenizer.StdConfig); ok {
		t.Fatalf("composite expression must not be accepted, got %s", column)
	}
	if column, ok := singleParenthesizedIdentifier("UPPER(address)", tokenizer.StdConfig); !ok || column != "address" {
		t.Fatalf("single-argument function should be accepted, got %s, %v", column, ok)
	}
}

type failingCteBodyParser struct {
	mssql.MssqlParser
}

func (p failingCteBodyParser) Parse(sql string) (sqlstmt.Stmt, error) {
	if strings.Contains(strings.ToUpper(sql), "VALUES") {
		return nil, errors.New("unsupported values body")
	}
	return p.MssqlParser.Parse(sql)
}

func TestRecursiveCteAnchorKeepsSensitiveLineage(t *testing.T) {
	parser := new(mssql.MssqlParser)
	stmt, err := parser.Parse("WITH RECURSIVE c AS (SELECT phone AS p FROM t_user UNION ALL SELECT p FROM c WHERE 1=0) SELECT p FROM c")
	require.NoError(t, err)
	lineage := buildStmtLineage(stmt, []string{"p"}, tableTagMaskPlan(t), "", "app", parser, tokenizer.StdConfig, 0, nil, nil)
	require.False(t, lineage.unknown)
	require.Equal(t, "phone", lineage.refs["p"].colName)
}

func TestRecursiveCteParseFailureDoesNotSuppressUnknown(t *testing.T) {
	parser := &failingCteBodyParser{}
	mainSQL, scope, ok := parseCteScope("WITH RECURSIVE c(phone) AS (VALUES ((SELECT phone FROM t_user))) SELECT phone FROM c", parser, tokenizer.StdConfig, 0, nil)
	require.True(t, ok)
	require.True(t, scope["c"].unknown)
	require.False(t, scope["c"].recursive, "body 解析失败时不能凭 RECURSIVE 关键字抑制未知")

	main, err := parser.Parse(mainSQL)
	require.NoError(t, err)
	lineage := buildQueryLineage(main.(*sqlstmt.SelectStmt), []string{"phone"}, nil, "", "app", parser, tokenizer.StdConfig, 0, scope, nil)
	require.NotNil(t, lineage)
	assert.True(t, lineage.unknown, "外部引用解析失败的 CTE 必须传播 unknown")
}

func TestExprRefsEqualComparesAlternativeContents(t *testing.T) {
	base := exprColRef{colName: "p", table: "t_log", locked: true}
	sensitive := base
	sensitive.alternatives = []exprColRef{{colName: "phone", table: "t_user", locked: true}}
	plain := base
	plain.alternatives = []exprColRef{{colName: "address", table: "t_user", locked: true}}
	assert.False(t, exprRefsEqual(sensitive, plain))
}

func TestUnsupportedTableFunctionFailsClosed(t *testing.T) {
	parser := new(mssql.MssqlParser)
	stmt, err := parser.Parse("SELECT * FROM t1 CROSS APPLY fn(t1.id) f")
	require.NoError(t, err)
	alg, err := masksvc.Get(masksvc.AlgoFull)
	require.NoError(t, err)
	plan, err := masksvc.NewPlan([]*masksvc.Rule{{MatchType: masksvc.MatchTypeExact, Pattern: "phone", Algorithm: alg}}, nil)
	require.NoError(t, err)
	columns := []*dbi.QueryColumn{{Key: "phone", Name: "phone"}}

	masker := buildRowMaskerFromPlan(plan, "", "app", stmt, columns, parser, tokenizer.StdConfig, nil)
	require.NotNil(t, masker)
	row := map[string]any{"phone": "13800001234"}
	masker.MaskRow(row)
	assert.Equal(t, "***********", row["phone"])
	assert.True(t, columns[0].Masked)
}

func TestApplyDerivedTableKeepsColumnLineage(t *testing.T) {
	parser := new(mssql.MssqlParser)
	stmt, err := parser.Parse("SELECT * FROM t1 CROSS APPLY (SELECT TOP 1 phone FROM t2) x")
	require.NoError(t, err)
	alg, err := masksvc.Get(masksvc.AlgoFull)
	require.NoError(t, err)
	plan, err := masksvc.NewPlan([]*masksvc.Rule{{MatchType: masksvc.MatchTypeExact, Pattern: "phone", Algorithm: alg}}, nil)
	require.NoError(t, err)
	columns := []*dbi.QueryColumn{{Key: "phone", Name: "phone"}}

	masker := buildRowMaskerFromPlan(plan, "", "app", stmt, columns, parser, tokenizer.StdConfig, nil)
	require.NotNil(t, masker)
	row := map[string]any{"phone": "13800001234"}
	masker.MaskRow(row)
	assert.Equal(t, "***********", row["phone"])
	assert.True(t, columns[0].Masked)
}

func TestViewSchemaScopeFailsClosedOutsideCurrentDatabase(t *testing.T) {
	resolver := &maskViewResolver{currentDB: "app", currentSchema: "public"}
	assert.True(t, resolver.schemaMatches(""))
	assert.True(t, resolver.schemaMatches("public"))
	assert.True(t, resolver.schemaMatches("app.public"))
	assert.False(t, resolver.schemaMatches("other"))
	assert.False(t, resolver.schemaMatches("other.public"))
	assert.False(t, resolver.schemaMatches("app.other"))
}

func TestViewDefinitionPartsSupportsDdlAndQueryBody(t *testing.T) {
	query, columns := viewDefinitionParts("CREATE VIEW v (p, email) AS SELECT phone AS p, email FROM t_user", tokenizer.StdConfig)
	assert.Equal(t, "SELECT phone AS p, email FROM t_user", query)
	assert.Equal(t, []string{"p", "email"}, columns)

	query, columns = viewDefinitionParts(`SELECT "PHONE" AS p FROM t_user`, tokenizer.StdConfig)
	assert.Equal(t, `SELECT "PHONE" AS p FROM t_user`, query)
	assert.Empty(t, columns)
}

func TestParseFailureFailsClosed(t *testing.T) {
	parser := new(mssql.MssqlParser)
	alg, err := masksvc.Get(masksvc.AlgoFull)
	require.NoError(t, err)
	plan, err := masksvc.NewPlan([]*masksvc.Rule{{MatchType: masksvc.MatchTypeExact, Pattern: "phone", Algorithm: alg}}, nil)
	require.NoError(t, err)
	columns := []*dbi.QueryColumn{{Key: "phone", Name: "phone"}}

	masker := buildRowMaskerFromPlan(plan, "", "app", nil, columns, parser, tokenizer.StdConfig, nil)
	require.NotNil(t, masker)
	row := map[string]any{"phone": "13800001234"}
	masker.MaskRow(row)
	assert.Equal(t, "***********", row["phone"])
	assert.True(t, columns[0].Masked)
}
