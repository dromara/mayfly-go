package postgres

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/errorx"

	pq "gitee.com/liuzongyang/libpq"
	"github.com/spf13/cast"
)

const (
	PGSQL_SEQUENCE_VIEW_PROBE_KEY     = "PGSQL_SEQUENCE_VIEW_PROBE"
	PGSQL_SEQUENCE_STATE_FN_PROBE_KEY = "PGSQL_SEQUENCE_STATE_FN_PROBE"
	PGSQL_SEQUENCE_STANDARD_PROBE_KEY = "PGSQL_SEQUENCE_STANDARD_PROBE"
	PGSQL_SEQUENCE_EXISTS_KEY         = "PGSQL_SEQUENCE_EXISTS"
	PGSQL_SEQUENCES_KEY               = "PGSQL_SEQUENCES"
	PGSQL_SEQUENCES_VIEW_KEY          = "PGSQL_SEQUENCES_VIEW"
	PGSQL_SEQUENCES_STATE_FN_KEY      = "PGSQL_SEQUENCES_STATE_FN"
	PGSQL_SEQUENCE_DDL_VIEW_KEY       = "PGSQL_SEQUENCE_DDL_VIEW"
	PGSQL_SEQUENCE_DDL_STATE_FN_KEY   = "PGSQL_SEQUENCE_DDL_STATE_FN"
	PGSQL_SEQUENCE_STATE_FN_CACHE_KEY = "PGSQL_SEQUENCE_STATE_FN_CACHE"
)

const (
	SequenceStrategyPgSequences = "pg_sequences"
	SequenceStrategyStateFn     = "sequence_state_function"
	SequenceStrategyStandard    = "information_schema"
)

var ErrUnsupportedSequenceDefinition = errors.New("sequence strategy does not support definition DDL")

const pgSequenceCurrentValueProbeSQL = `SELECT EXISTS (
		SELECT 1 FROM pg_catalog.pg_class c
		WHERE c.relkind IN ('S', 'L', 'z', 'Z')
		  AND has_sequence_privilege(c.oid, 'SELECT')
	) AS "readable"`

// SequenceMetadata 是序列元数据的类型化契约，避免 SQL 列别名与 Go map key 形成第二套协议。
type SequenceMetadata struct {
	Schema      string
	Name        string
	Comment     string
	DataType    string
	StartValue  string
	IncrementBy string
	MinValue    string
	MaxValue    string
	CacheSize   string
	Cycle       bool
	LastValue   string
	RelKind     string
}

type SequenceDefinition struct {
	SequenceMetadata
}

// SequenceMetadataStrategy 声明一种序列元数据来源；列举、定义 DDL、cache、current 能力彼此独立。
type SequenceMetadataStrategy interface {
	Name() string
	SupportsDefinition() bool
	SupportsCache() bool
	SupportsCurrentValue() bool
	Probe(context.Context, *dbi.DbInfo) error
	List(context.Context, *dbi.DbInfo, string) ([]SequenceMetadata, error)
	Definition(context.Context, *dbi.DbInfo, string, string) (SequenceDefinition, error)
}

var (
	sequenceStrategiesMu sync.RWMutex
	sequenceStrategies   []SequenceMetadataStrategy
)

// RegisterSequenceMetadataStrategy 注册外部策略。重复名称直接 panic，避免静默改变探测顺序。
func RegisterSequenceMetadataStrategy(strategy SequenceMetadataStrategy) {
	if strategy == nil || strategy.Name() == "" {
		panic("postgres: sequence metadata strategy requires a name")
	}
	sequenceStrategiesMu.Lock()
	defer sequenceStrategiesMu.Unlock()
	for _, existing := range sequenceStrategies {
		if existing.Name() == strategy.Name() {
			panic("postgres: duplicate sequence metadata strategy " + strategy.Name())
		}
	}
	sequenceStrategies = append(sequenceStrategies, strategy)
}

func (pd *PgsqlMetadata) sequenceStrategies() []SequenceMetadataStrategy {
	sequenceStrategiesMu.RLock()
	all := append([]SequenceMetadataStrategy(nil), sequenceStrategies...)
	sequenceStrategiesMu.RUnlock()
	allowed := pgVariantFor(pd.di.Type).SequenceStrategies
	if len(allowed) == 0 {
		return all
	}
	allowSet := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		allowSet[name] = true
	}
	filtered := make([]SequenceMetadataStrategy, 0, len(all))
	for _, strategy := range all {
		if allowSet[strategy.Name()] {
			filtered = append(filtered, strategy)
		}
	}
	return filtered
}

func (pd *PgsqlMetadata) listSequences(ctx context.Context, schema string) ([]dbi.MetadataObject, error) {
	var lastCapabilityErr error
	for _, strategy := range pd.sequenceStrategies() {
		if err := strategy.Probe(ctx, pd.di); err != nil {
			if !isPgCapabilityError(err) {
				return nil, err
			}
			lastCapabilityErr = fmt.Errorf("%s: %w", strategy.Name(), err)
			continue
		}
		items, err := strategy.List(ctx, pd.di, schema)
		if err != nil {
			if !isPgCapabilityError(err) {
				return nil, err
			}
			lastCapabilityErr = fmt.Errorf("%s: %w", strategy.Name(), err)
			continue
		}
		return sequenceMetadataObjects(items), nil
	}
	return nil, errorx.NewBizf("no usable sequence metadata strategy: %v", lastCapabilityErr)
}

// SequenceCapabilities 按实例真实可执行的策略返回操作级能力，而不是把“可列举”扩大成“可 DDL/可读状态”。
func (pd *PgsqlMetadata) SequenceCapabilities(ctx context.Context) (dbi.SequenceCapabilities, error) {
	var caps dbi.SequenceCapabilities
	var lastCapabilityErr error
	for _, strategy := range pd.sequenceStrategies() {
		if err := strategy.Probe(ctx, pd.di); err != nil {
			if !isPgCapabilityError(err) {
				return dbi.SequenceCapabilities{}, err
			}
			lastCapabilityErr = err
			continue
		}
		currentValue := strategy.SupportsCurrentValue()
		if currentValue {
			readable, err := sequenceCurrentValueReadable(ctx, pd.di)
			if err != nil && !isPgCapabilityError(err) {
				return dbi.SequenceCapabilities{}, err
			}
			currentValue = err == nil && readable
		}
		return dbi.SequenceCapabilities{
			List: true, DefinitionDDL: strategy.SupportsDefinition(),
			Cache: strategy.SupportsCache(), CurrentValue: currentValue,
		}, nil
	}
	if !caps.List && lastCapabilityErr != nil {
		return dbi.SequenceCapabilities{}, errorx.NewBizf("no usable sequence metadata strategy: %v", lastCapabilityErr)
	}
	return caps, nil
}

func sequenceCurrentValueReadable(ctx context.Context, di *dbi.DbInfo) (bool, error) {
	_, rows, err := di.QueryContext(ctx, pgSequenceCurrentValueProbeSQL)
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, errorx.NewBiz("sequence privilege probe returned no metadata")
	}
	return parseSequenceMetadataBool(rows[0]["readable"]), nil
}

// sequenceDDL 只重建序列定义，不恢复当前值、owner、OWNED BY 等运行时状态。
func (pd *PgsqlMetadata) sequenceDDL(ctx context.Context, schema, name string) (string, error) {
	var lastCapabilityErr error
	for _, strategy := range pd.sequenceStrategies() {
		if !strategy.SupportsDefinition() {
			continue
		}
		if err := strategy.Probe(ctx, pd.di); err != nil {
			if !isPgCapabilityError(err) {
				return "", err
			}
			lastCapabilityErr = fmt.Errorf("%s: %w", strategy.Name(), err)
			continue
		}
		definition, err := strategy.Definition(ctx, pd.di, schema, name)
		if errors.Is(err, ErrUnsupportedSequenceDefinition) {
			continue
		}
		if err != nil {
			if !isPgCapabilityError(err) {
				return "", err
			}
			lastCapabilityErr = fmt.Errorf("%s: %w", strategy.Name(), err)
			continue
		}
		ddl, err := buildPgsqlSequenceDDL(definition)
		if err != nil {
			lastCapabilityErr = fmt.Errorf("%s: %w", strategy.Name(), err)
			continue
		}
		return ddl, nil
	}

	exists, err := pd.sequenceExists(ctx, schema, name)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", errorx.NewBizf("sequence not found: %s", name)
	}
	if lastCapabilityErr != nil {
		return "", errorx.NewBizf("sequence DDL unavailable: cache metadata cannot be read: %v", lastCapabilityErr)
	}
	return "", errorx.NewBiz("sequence DDL unavailable: database does not expose sequence cache metadata")
}

func buildPgsqlSequenceDDL(definition SequenceDefinition) (string, error) {
	required := []string{
		definition.Schema, definition.Name, definition.DataType, definition.StartValue,
		definition.IncrementBy, definition.MinValue, definition.MaxValue, definition.CacheSize, definition.RelKind,
	}
	for _, value := range required {
		if value == "" {
			return "", errorx.NewBiz("sequence DDL metadata is incomplete")
		}
	}

	quote := dbi.DefaultQuoter.QuoteIdent
	prefix := "CREATE SEQUENCE"
	if definition.RelKind == "L" || definition.RelKind == "Z" {
		prefix = "CREATE LARGE SEQUENCE"
	}
	ddl := fmt.Sprintf("%s %s.%s AS %s INCREMENT BY %s MINVALUE %s MAXVALUE %s START WITH %s CACHE %s",
		prefix, quote(definition.Schema), quote(definition.Name), definition.DataType,
		definition.IncrementBy, definition.MinValue, definition.MaxValue, definition.StartValue, definition.CacheSize)
	if definition.Cycle {
		ddl += " CYCLE"
	} else {
		ddl += " NO CYCLE"
	}
	if definition.RelKind == "z" || definition.RelKind == "Z" {
		ddl += " GLOBAL"
	}
	return ddl, nil
}

func sequenceMetadataObjects(items []SequenceMetadata) []dbi.MetadataObject {
	objects := make([]dbi.MetadataObject, 0, len(items))
	for _, item := range items {
		objects = append(objects, dbi.MetadataObject{
			Name: item.Name, Kind: dbi.KindSequence, Schema: item.Schema, Comment: item.Comment,
			Attrs: map[string]any{
				"dataType": item.DataType, "startValue": item.StartValue, "incrementBy": item.IncrementBy,
				"minValue": item.MinValue, "maxValue": item.MaxValue, "cacheSize": item.CacheSize,
				"isCycle": strconv.FormatBool(item.Cycle), "lastValue": item.LastValue,
			},
		})
	}
	return objects
}

func sequenceMetadataFromRow(row map[string]any) SequenceMetadata {
	return SequenceMetadata{
		Schema: cast.ToString(row["schemaName"]), Name: cast.ToString(row["seqName"]), Comment: cast.ToString(row["seqComment"]),
		DataType: cast.ToString(row["dataType"]), StartValue: cast.ToString(row["startValue"]), IncrementBy: cast.ToString(row["incrementBy"]),
		MinValue: cast.ToString(row["minValue"]), MaxValue: cast.ToString(row["maxValue"]), CacheSize: cast.ToString(row["cacheSize"]),
		Cycle:     strings.EqualFold(cast.ToString(row["cycleOption"]), "YES") || cast.ToString(row["isCycle"]) == "true",
		LastValue: cast.ToString(row["lastValue"]), RelKind: cast.ToString(row["relkind"]),
	}
}

func (pd *PgsqlMetadata) sequenceExists(ctx context.Context, schema, name string) (bool, error) {
	sql := fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCE_EXISTS_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(name))
	_, res, err := pd.di.QueryContext(ctx, sql)
	if err != nil {
		return false, err
	}
	if len(res) == 0 {
		return false, errorx.NewBiz("failed to check sequence existence: empty result")
	}
	return parseSequenceMetadataBool(res[0]["exists"]), nil
}

func parseSequenceMetadataBool(value any) bool {
	parsed, err := strconv.ParseBool(cast.ToString(value))
	return err == nil && parsed
}

// isPgCapabilityError 只把“当前实例不具备该元数据契约”视为可降级错误；序列与键/索引增强查询共用。
func isPgCapabilityError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, driver.ErrBadConn) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return false
	}
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		return false
	}
	code := string(pqErr.Code)
	if code == "42501" || code == "0A000" {
		return true
	}
	return strings.HasPrefix(code, "42")
}

type pgSequencesStrategy struct{}

func (pgSequencesStrategy) Name() string               { return SequenceStrategyPgSequences }
func (pgSequencesStrategy) SupportsDefinition() bool   { return true }
func (pgSequencesStrategy) SupportsCache() bool        { return true }
func (pgSequencesStrategy) SupportsCurrentValue() bool { return true }
func (pgSequencesStrategy) Probe(ctx context.Context, di *dbi.DbInfo) error {
	_, _, err := di.QueryContext(ctx, metaSQL.Get(PGSQL_SEQUENCE_VIEW_PROBE_KEY))
	return err
}
func (pgSequencesStrategy) List(ctx context.Context, di *dbi.DbInfo, schema string) ([]SequenceMetadata, error) {
	_, rows, err := di.QueryContext(ctx, fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCES_VIEW_KEY), dbi.QuoteEscape(schema)))
	if err != nil {
		return nil, err
	}
	items := make([]SequenceMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(items, sequenceMetadataFromRow(row))
	}
	return items, nil
}
func (pgSequencesStrategy) Definition(ctx context.Context, di *dbi.DbInfo, schema, name string) (SequenceDefinition, error) {
	_, rows, err := di.QueryContext(ctx, fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCE_DDL_VIEW_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(name)))
	if err != nil {
		return SequenceDefinition{}, err
	}
	if len(rows) == 0 {
		return SequenceDefinition{}, nil
	}
	return SequenceDefinition{SequenceMetadata: sequenceMetadataFromRow(rows[0])}, nil
}

type sequenceStateFunctionStrategy struct{}

func (sequenceStateFunctionStrategy) Name() string               { return SequenceStrategyStateFn }
func (sequenceStateFunctionStrategy) SupportsDefinition() bool   { return true }
func (sequenceStateFunctionStrategy) SupportsCache() bool        { return true }
func (sequenceStateFunctionStrategy) SupportsCurrentValue() bool { return true }
func (sequenceStateFunctionStrategy) Probe(ctx context.Context, di *dbi.DbInfo) error {
	_, _, err := di.QueryContext(ctx, metaSQL.Get(PGSQL_SEQUENCE_STATE_FN_PROBE_KEY))
	return err
}
func (sequenceStateFunctionStrategy) List(ctx context.Context, di *dbi.DbInfo, schema string) ([]SequenceMetadata, error) {
	_, rows, err := di.QueryContext(ctx, fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCES_STATE_FN_KEY), dbi.QuoteEscape(schema)))
	if err != nil {
		return nil, err
	}
	items := make([]SequenceMetadata, 0, len(rows))
	for _, row := range rows {
		item := sequenceMetadataFromRow(row)
		cacheSize, lastValue, err := querySequenceState(ctx, di, cast.ToInt64(row["sequenceOid"]))
		if err != nil {
			return nil, err
		}
		item.CacheSize = cacheSize
		item.LastValue = lastValue
		items = append(items, item)
	}
	return items, nil
}
func (sequenceStateFunctionStrategy) Definition(ctx context.Context, di *dbi.DbInfo, schema, name string) (SequenceDefinition, error) {
	_, rows, err := di.QueryContext(ctx, fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCE_DDL_STATE_FN_KEY), dbi.QuoteEscape(schema), dbi.QuoteEscape(name)))
	if err != nil {
		return SequenceDefinition{}, err
	}
	if len(rows) == 0 {
		return SequenceDefinition{}, nil
	}
	item := sequenceMetadataFromRow(rows[0])
	item.CacheSize, err = querySequenceCache(ctx, di, cast.ToInt64(rows[0]["sequenceOid"]))
	if err != nil {
		return SequenceDefinition{}, err
	}
	return SequenceDefinition{SequenceMetadata: item}, nil
}

func querySequenceCache(ctx context.Context, di *dbi.DbInfo, oid int64) (string, error) {
	cacheSize, _, err := querySequenceState(ctx, di, oid)
	return cacheSize, err
}

func querySequenceState(ctx context.Context, di *dbi.DbInfo, oid int64) (cacheSize, lastValue string, err error) {
	if oid <= 0 {
		return "", "", errorx.NewBiz("sequence metadata is missing sequence oid")
	}
	_, rows, err := di.QueryContext(ctx, metaSQL.Get(PGSQL_SEQUENCE_STATE_FN_CACHE_KEY), oid)
	if err != nil {
		return "", "", err
	}
	if len(rows) == 0 {
		return "", "", errorx.NewBiz("sequence state function returned no metadata")
	}
	return cast.ToString(rows[0]["cache_value"]), cast.ToString(rows[0]["last_value"]), nil
}

type informationSchemaSequenceStrategy struct{}

func (informationSchemaSequenceStrategy) Name() string               { return SequenceStrategyStandard }
func (informationSchemaSequenceStrategy) SupportsDefinition() bool   { return false }
func (informationSchemaSequenceStrategy) SupportsCache() bool        { return false }
func (informationSchemaSequenceStrategy) SupportsCurrentValue() bool { return false }
func (informationSchemaSequenceStrategy) Probe(ctx context.Context, di *dbi.DbInfo) error {
	_, _, err := di.QueryContext(ctx, metaSQL.Get(PGSQL_SEQUENCE_STANDARD_PROBE_KEY))
	return err
}
func (informationSchemaSequenceStrategy) List(ctx context.Context, di *dbi.DbInfo, schema string) ([]SequenceMetadata, error) {
	_, rows, err := di.QueryContext(ctx, fmt.Sprintf(metaSQL.Get(PGSQL_SEQUENCES_KEY), dbi.QuoteEscape(schema)))
	if err != nil {
		return nil, err
	}
	items := make([]SequenceMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(items, sequenceMetadataFromRow(row))
	}
	return items, nil
}
func (informationSchemaSequenceStrategy) Definition(context.Context, *dbi.DbInfo, string, string) (SequenceDefinition, error) {
	return SequenceDefinition{}, ErrUnsupportedSequenceDefinition
}

func init() {
	RegisterSequenceMetadataStrategy(pgSequencesStrategy{})
	RegisterSequenceMetadataStrategy(sequenceStateFunctionStrategy{})
	RegisterSequenceMetadataStrategy(informationSchemaSequenceStrategy{})
}
