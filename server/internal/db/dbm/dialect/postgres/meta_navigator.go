package postgres

import (
	"context"
	"fmt"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/errorx"

	"github.com/spf13/cast"
)

const (
	PGSQL_VIEWS_KEY               = "PGSQL_VIEWS"
	PGSQL_VIEW_DDL_KEY            = "PGSQL_VIEW_DDL"
	PGSQL_MATVIEWS_KEY            = "PGSQL_MATVIEWS"
	PGSQL_MATVIEW_DDL_KEY         = "PGSQL_MATVIEW_DDL"
	PGSQL_TABLE_KEYS_KEY          = "PGSQL_TABLE_KEYS"
	PGSQL_TABLE_KEYS_STANDARD_KEY = "PGSQL_TABLE_KEYS_STANDARD"
)

// PgsqlMetadata 按需实现内核的可选能力接口 MetadataNavigator：视图与序列内省；KeyProvider：主/唯一键内省；
// MaterializedViewProvider：物化视图清单与定义。
// 视图/物化视图与键查询留在本文件；序列的策略注册、契约探测、降级和 DDL 重建集中在 sequence_metadata.go。
// 与 mysql 复用同一 dbi 契约（MetadataObject/ObjectKind/KeyConstraint）。
var (
	_ dbi.MetadataNavigator        = (*PgsqlMetadata)(nil)
	_ dbi.KeyProvider              = (*PgsqlMetadata)(nil)
	_ dbi.MaterializedViewProvider = (*PgsqlMetadata)(nil)
)

// SupportedKinds pg 的 MetadataNavigator 可列举视图与序列两类
func (pd *PgsqlMetadata) SupportedKinds() []dbi.ObjectKind {
	return []dbi.ObjectKind{dbi.KindView, dbi.KindSequence}
}

// ListObjects 支持视图与序列两类；其余 kind 回传 ErrUnsupportedKind。
// schema 为空则内省当前模式（current_schema()），非空则按指定模式过滤（下推至 SQL）。
func (pd *PgsqlMetadata) ListObjects(ctx context.Context, schema string, kind dbi.ObjectKind) ([]dbi.MetadataObject, error) {
	switch kind {
	case dbi.KindView:
		return pd.listViews(ctx, schema)
	case dbi.KindSequence:
		return pd.listSequences(ctx, schema)
	default:
		return nil, dbi.ErrUnsupportedKind
	}
}

func (pd *PgsqlMetadata) listViews(ctx context.Context, schema string) ([]dbi.MetadataObject, error) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_VIEWS_KEY), dbi.QuoteEscape(schema))
	_, res, err := pd.di.QueryContext(ctx, sql)
	if err != nil {
		return nil, err
	}
	objects := make([]dbi.MetadataObject, 0, len(res))
	for _, re := range res {
		objects = append(objects, dbi.MetadataObject{
			Name:    cast.ToString(re["viewName"]),
			Kind:    dbi.KindView,
			Schema:  cast.ToString(re["schemaName"]),
			Comment: cast.ToString(re["viewComment"]),
			Attrs:   map[string]any{"definition": cast.ToString(re["viewDefinition"])},
		})
	}
	return objects, nil
}

// ObjectDDL 支持视图与序列：视图用 pg_get_viewdef 取定义；序列由策略执行器重建定义 DDL。
// 其余 kind 回传 ErrUnsupportedKind。schema 非空则限指定模式，空则回退 current_schema()。
func (pd *PgsqlMetadata) ObjectDDL(ctx context.Context, schema string, kind dbi.ObjectKind, name string) (string, error) {
	var key, col, notFound string
	switch kind {
	case dbi.KindView:
		key, col, notFound = PGSQL_VIEW_DDL_KEY, "viewDefinition", "view"
	case dbi.KindSequence:
		return pd.sequenceDDL(ctx, schema, name)
	default:
		return "", dbi.ErrUnsupportedKind
	}
	sql := fmt.Sprintf(metaSQL.Get(key), dbi.QuoteEscape(schema), dbi.QuoteEscape(name))
	_, res, err := pd.di.QueryContext(ctx, sql)
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "", errorx.NewBizf("%s not found: %s", notFound, name)
	}
	return cast.ToString(res[0][col]), nil
}

// ListMaterializedViews 列出指定 schema 下的物化视图名；schema 为空则内省当前模式。
func (pd *PgsqlMetadata) ListMaterializedViews(ctx context.Context, schema string) ([]string, error) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_MATVIEWS_KEY), dbi.QuoteEscape(schema))
	_, res, err := pd.di.QueryContext(ctx, sql)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(res))
	for _, re := range res {
		if name := cast.ToString(re["viewName"]); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// GetMaterializedViewDefinition 返回物化视图的查询定义；schema 为空则内省当前模式。
func (pd *PgsqlMetadata) GetMaterializedViewDefinition(ctx context.Context, schema, name string) (string, error) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_MATVIEW_DDL_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(name))
	_, res, err := pd.di.QueryContext(ctx, sql)
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "", errorx.NewBizf("materialized view definition not found: %s", name)
	}
	return cast.ToString(res[0]["viewDefinition"]), nil
}

// GetKeys 内省指定表的主键与唯一键约束。优先用 conkey 恢复准确键序；
// 兼容内核不暴露 conkey 时回退 information_schema 标准键成员（按表内列序 best-effort）。
func (pd *PgsqlMetadata) GetKeys(ctx context.Context, schema, table string) ([]dbi.KeyConstraint, error) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_TABLE_KEYS_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(table))
	_, rows, err := pd.di.QueryContext(ctx, sql)
	if err == nil {
		return parsePgKeyConstraints(rows)
	}
	if !isPgCapabilityError(err) {
		return nil, err
	}

	standardSQL := fmt.Sprintf(metaSQL.Get(PGSQL_TABLE_KEYS_STANDARD_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(table))
	_, standardRows, standardErr := pd.di.QueryContext(ctx, standardSQL)
	if standardErr != nil {
		return nil, standardErr
	}
	return parseStandardPgKeyConstraints(standardRows)
}
