package mask

import (
	"context"
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"

	"github.com/spf13/cast"
)

// maskViewResolver 在血缘构建时按需展开视图定义；普通表不会触发元数据查询。
type maskViewResolver struct {
	ctx           context.Context
	conn          *dbi.DbConn
	parser        sqlparser.SQLParser
	config        tokenizer.DialectConfig
	database      string
	currentDB     string
	currentSchema string
	names         map[string]map[string]bool
	matviews      map[string]map[string]bool
	cache         map[string]*queryLineage
	stack         map[string]bool
}

func newMaskViewResolver(ctx context.Context, conn *dbi.DbConn, parser sqlparser.SQLParser, config tokenizer.DialectConfig) *maskViewResolver {
	currentDB, currentSchema := dbi.ParseLocator(conn.Info.Type, conn.Info.Database)
	return &maskViewResolver{
		ctx: ctx, conn: conn, parser: parser, config: config, database: conn.Info.Database,
		currentDB: currentDB, currentSchema: currentSchema,
		names: make(map[string]map[string]bool), matviews: make(map[string]map[string]bool), cache: make(map[string]*queryLineage), stack: make(map[string]bool),
	}
}

func (r *maskViewResolver) schemaMatches(schema string) bool {
	if schema == "" {
		return true
	}
	parts := strings.Split(schema, ".")
	if len(parts) == 1 {
		return parts[0] == r.currentSchema || (r.currentSchema == "" && parts[0] == r.currentDB)
	}
	return parts[len(parts)-2] == r.currentDB && parts[len(parts)-1] == r.currentSchema
}

func (r *maskViewResolver) resolve(schema, table string) (*queryLineage, bool, error) {
	if !r.schemaMatches(schema) {
		return nil, false, fmt.Errorf("cross database/schema lineage is unsupported: %s.%s", schema, table)
	}
	if schema == "" {
		schema = r.currentSchema
	}
	key := strings.ToLower(schema + "." + table)
	if lineage, ok := r.cache[key]; ok {
		return lineage, true, nil
	}
	names, err := r.viewNames(schema)
	if err != nil {
		return nil, false, err
	}
	if !names[strings.ToLower(table)] {
		return nil, false, nil
	}
	if r.stack[key] {
		return nil, false, fmt.Errorf("cyclic view lineage: %s", key)
	}
	r.stack[key] = true
	defer delete(r.stack, key)

	var ddl string
	if r.matviews[schema][strings.ToLower(table)] {
		_, rows, err := r.conn.QueryContext(r.ctx, `SELECT pg_get_viewdef(c.oid) AS "viewDefinition" FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind = 'm' AND n.nspname = COALESCE(NULLIF($1, ''), current_schema()) AND c.relname = $2`, schema, table)
		if err != nil {
			return nil, false, err
		}
		if len(rows) == 0 {
			return nil, false, fmt.Errorf("materialized view definition not found: %s.%s", schema, table)
		}
		ddl = cast.ToString(rows[0]["viewDefinition"])
	} else {
		ddl, err = r.conn.Metadata().ObjectDDL(r.ctx, schema, dbi.KindView, table)
		if err != nil {
			return nil, false, err
		}
	}
	query, columns := viewDefinitionParts(ddl, r.config)
	if query == "" {
		return nil, false, fmt.Errorf("view definition has no query: %s", key)
	}
	stmt, err := r.parser.Parse(query)
	if err != nil {
		return nil, false, err
	}
	lineage := buildStmtLineage(stmt, nil, nil, "", r.database, r.parser, r.config, 0, nil, r)
	if lineage == nil {
		return nil, false, fmt.Errorf("view lineage parse failed: %s", key)
	}
	renameCteOutputs(lineage, columns)
	r.cache[key] = lineage
	return lineage, true, nil
}

func (r *maskViewResolver) viewNames(schema string) (map[string]bool, error) {
	if names, ok := r.names[schema]; ok {
		return names, nil
	}
	views, err := r.conn.Metadata().ListObjects(r.ctx, schema, dbi.KindView)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(views))
	for _, view := range views {
		names[strings.ToLower(view.Name)] = true
	}
	r.names[schema] = names
	if dbi.SameSyntaxFamily(r.conn.Info.Type, "postgres") {
		_, rows, err := r.conn.QueryContext(r.ctx, "SELECT schemaname, matviewname FROM pg_matviews WHERE schemaname = COALESCE(NULLIF($1, ''), current_schema())", schema)
		if err != nil {
			return nil, err
		}
		matviews := make(map[string]bool, len(rows))
		for _, row := range rows {
			name := strings.ToLower(cast.ToString(row["matviewname"]))
			if name != "" {
				matviews[name] = true
				names[name] = true
			}
		}
		r.matviews[schema] = matviews
	}
	return names, nil
}

// viewDefinitionParts 从 CREATE VIEW DDL 中提取顶层 AS 后的查询与可选列清单。
func viewDefinitionParts(ddl string, config tokenizer.DialectConfig) (string, []string) {
	tokens := tokenizer.New(ddl, config).Tokens
	if len(tokens) > 0 && (tokens[0].IsKeyword("SELECT") || tokens[0].IsKeyword("WITH")) {
		// PostgreSQL 等方言的 ObjectDDL 直接返回视图查询体，不再包 CREATE VIEW。
		return strings.TrimSpace(ddl), nil
	}
	depth := 0
	asIndex := -1
	for i, tok := range tokens {
		switch tok.Value {
		case "(":
			depth++
		case ")":
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && tok.IsKeyword("AS") {
				asIndex = i
			}
		}
		if asIndex >= 0 {
			break
		}
	}
	if asIndex < 0 || asIndex+1 >= len(tokens) {
		return "", nil
	}
	var columns []string
	close := asIndex - 1
	if close > 0 && tokens[close].Value == ")" {
		for open := close - 1; open >= 0; open-- {
			if tokens[open].Value == "(" {
				columns = cteColumnNames(tokens[open+1 : close])
				break
			}
		}
	}
	return strings.TrimSpace(ddl[tokens[asIndex].End:]), columns
}
