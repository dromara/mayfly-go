package clickhouse

import (
	"context"
	"database/sql"
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/pkg/tlsx"
	"mayfly-go/pkg/errorx"

	"github.com/ClickHouse/clickhouse-go/v2"
)

func init() {
	dbi.RegisterBackend(DbTypeClickHouse, new(Backend))

	// 类型引擎注册（迁移/同步类型系统，与 Backend 解耦）
	// clickhouse的类型均不携带长度参数（如String、Int32），需清空源长度信息避免生成非法DDL
	dbi.RegisterTypeEngine(DbTypeClickHouse, func(b *dbi.TypeEngineBuilder) {
		b.RegisterTypes(
			UInt8, UInt16, UInt32, UInt64, Int8, Int16, Int32, Int64,
			Float32, Float64,
			String, FixedString,
			DateTime, DateTime64, Date, Date32,
			UUID,
			IPv4, IPv6,
			Bool,
			Decimal, Decimal32, Decimal64, Decimal128, Decimal256,
			Enum8, Enum16,
			Array, Tuple, Map, Nested, AggregateFunction, SimpleAggregateFunction,
			LowCardinality, Nullable,
		)

		// clearLength 清空列的长度与精度。clickhouse类型均不携带长度/精度参数
		cl := func(col *dbi.Column) {
			col.CharMaxLength = 0
			col.NumPrecision = 0
			col.NumScale = 0
		}
		// fixed 返回固定目标类型并清空列的长度/精度
		fixed := func(dt *dbi.DbDataType) func(*dbi.Column) *dbi.DbDataType {
			return func(col *dbi.Column) *dbi.DbDataType {
				cl(col)
				return dt
			}
		}

		// 字符串类 — 全部归 String
		for _, cat := range []dbi.TypeCategory{dbi.TCVarchar, dbi.TCChar, dbi.TCText, dbi.TCMediumtext, dbi.TCLongtext} {
			b.RegisterRule(cat, fixed(String))
		}

		// 整数/布尔/位类
		b.RegisterRule(dbi.TCBit, fixed(UInt8))
		b.RegisterRule(dbi.TCBool, fixed(Bool))
		b.RegisterRule(dbi.TCInt1, fixed(Int8))
		b.RegisterRule(dbi.TCInt2, fixed(Int16))
		b.RegisterRule(dbi.TCInt4, fixed(Int32))
		b.RegisterRule(dbi.TCInt8, fixed(Int64))

		// 数值类
		b.RegisterRule(dbi.TCNumeric, fixed(Float64))
		b.RegisterRule(dbi.TCDecimal, func(col *dbi.Column) *dbi.DbDataType {
			dbi.FillUnboundedDecimal(col, 38, 19)
			dbi.ClampDecimalPrecision(col, 76, 76)
			return Decimal
		})

		// 无符号整数类
		b.RegisterRule(dbi.TCUnsignedInt8, fixed(UInt64))
		b.RegisterRule(dbi.TCUnsignedInt4, fixed(UInt32))
		b.RegisterRule(dbi.TCUnsignedInt2, fixed(UInt16))
		b.RegisterRule(dbi.TCUnsignedInt1, fixed(UInt8))

		// 日期时间类
		b.RegisterRule(dbi.TCDate, fixed(Date))
		b.RegisterRule(dbi.TCTime, fixed(DateTime))
		b.RegisterRule(dbi.TCDateTime, fixed(DateTime))
		b.RegisterRule(dbi.TCTimestamp, fixed(DateTime))

		// 二进制类 — 以String承载
		for _, cat := range []dbi.TypeCategory{dbi.TCBinary, dbi.TCVarbinary, dbi.TCMediumblob, dbi.TCBlob, dbi.TCLongblob} {
			b.RegisterRule(cat, fixed(String))
		}

		// Enum/JSON
		b.RegisterRule(dbi.TCEnum, fixed(String))
		b.RegisterRule(dbi.TCJSON, fixed(String))
	})
}

const (
	DbTypeClickHouse dbi.DbType = "clickhouse"
)

var _ dbi.DbBackend = (*Backend)(nil)

type Backend struct {
	dbi.DefaultBackend
}

func (cm *Backend) GetCapabilities() dbi.MetadataCapabilities {
	// clickhouse 仅支持注释与 DDL 导出；有 database 层、无独立 schema 层；支持视图内省（无序列），
	// 并声明已实现的会话内省（system.processes）与执行计划分析（EXPLAIN json）。
	// TLS：驱动接受完整的 *tls.Config，故三档（含 verify-ca 的只校链）都可兑现
	return dbi.NewCapabilities(dbi.FeatComments, dbi.FeatDDLExport).
		With(dbi.FeatViews, dbi.FeatSessions, dbi.FeatExplain).
		WithTLSModes(tlsx.ModeRequire, tlsx.ModeVerifyCA, tlsx.ModeVerifyFull).
		WithNamespace(dbi.NamespaceHierarchy{HasDatabase: true})
}

func (cm *Backend) GetSQLDb(ctx context.Context, d *dbi.DbInfo) (*sql.DB, error) {
	dbName := d.Database
	if dbName == "" {
		dbName = "default"
	}
	dsn := fmt.Sprintf("clickhouse://%s:%s@%s:%d/%s", d.Username, d.Password, d.Host, d.Port, dbName)
	params := d.Params
	if params == "" {
		params = "dial_timeout=10s&read_timeout=30s"
	}

	tlsCfg := d.EffectiveTLS()
	if tlsCfg == nil {
		const driverName = "clickhouse"
		return sql.Open(driverName, fmt.Sprintf("%s?%s", dsn, params))
	}

	// 结构化配置优先：DSN 里的 secure/skip_verify 会与注入的 Options.TLS 争夺同一事实
	params = tlsx.StripKV(params, "secure", "skip_verify", "ca_certs", "client_certs", "tls_server_name")
	opts, err := clickhouse.ParseDSN(fmt.Sprintf("%s?%s", dsn, params))
	if err != nil {
		return nil, errorx.NewBizf("parse clickhouse dsn failed: %s", err.Error())
	}
	built, err := tlsCfg.Build()
	if err != nil {
		return nil, err
	}
	// 直接注入 tls.Config：DSN 的 ca_certs/client_certs 只接受文件路径，且无法表达 verify-ca
	opts.TLS = built
	return clickhouse.OpenDB(opts), nil
}

func (cm *Backend) GetDialect(di *dbi.DbInfo) dbi.Dialect {
	return &ClickHouseDialect{di: di}
}

func (cm *Backend) GetServerInfo(di *dbi.DbInfo) dbi.ServerInfo {
	return &ClickHouseMetadata{di: di}
}

func (cm *Backend) GetMetadataProvider(di *dbi.DbInfo) dbi.MetadataProvider {
	return &ClickHouseMetadata{di: di}
}
