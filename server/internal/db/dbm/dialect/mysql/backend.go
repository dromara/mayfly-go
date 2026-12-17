package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/pkg/tlsx"
	"mayfly-go/pkg/errorx"
	"net"
	"time"

	"github.com/go-sql-driver/mysql"
)

func init() {
	backend := new(Backend)
	dbi.RegisterBackend(DbTypeMysql, backend)
	dbi.RegisterBackend(DbTypeMariadb, backend)

	// 类型引擎注册（迁移/同步类型系统，与 Backend 解耦）
	dbi.RegisterTypeEngine(DbTypeMysql, func(b *dbi.TypeEngineBuilder) {
		b.RegisterTypes(
			UnsignedBigint, UnsignedInt, UnsignedMediumint, UnsignedSmallint, UnsignedTinyint,
			Bigint, Tinyint, Smallint, Int, Bit, Float, Double, Decimal,
			Varchar, Char, Text, Longtext, Mediumtext,
			Datetime, Date, Time, Timestamp,
			Enum, JSON, Set,
			Binary, Blob, Longblob, Mediumblob, Tinyblob, Varbinary,
		)

		// 字符串类
		b.RegisterRule(dbi.TCVarchar, func(col *dbi.Column) *dbi.DbDataType {
			if col.CharMaxLength > 16383 {
				col.CharMaxLength = 0
				return Text
			}
			return Varchar
		})
		b.RegisterRules(Char, dbi.TCChar)
		b.RegisterRule(dbi.TCText, func(col *dbi.Column) *dbi.DbDataType {
			col.CharMaxLength = 0
			col.NumPrecision = 0
			return Text
		})
		b.RegisterRule(dbi.TCMediumtext, func(col *dbi.Column) *dbi.DbDataType {
			col.CharMaxLength = 0
			col.NumPrecision = 0
			return Mediumtext
		})
		b.RegisterRule(dbi.TCLongtext, func(col *dbi.Column) *dbi.DbDataType {
			col.CharMaxLength = 0
			col.NumPrecision = 0
			return Longtext
		})

		// 整数/布尔/位类
		b.RegisterRules(Bit, dbi.TCBit)
		b.RegisterRules(Tinyint, dbi.TCBool, dbi.TCInt1)
		b.RegisterRules(Smallint, dbi.TCInt2)
		b.RegisterRules(Int, dbi.TCInt4)
		b.RegisterRules(Bigint, dbi.TCInt8)

		// 数值类
		b.RegisterRule(dbi.TCNumeric, func(col *dbi.Column) *dbi.DbDataType {
			dbi.ClearNumPrecision(col)
			return Double
		})
		b.RegisterRule(dbi.TCDecimal, func(col *dbi.Column) *dbi.DbDataType {
			dbi.FillUnboundedDecimal(col, 65, 30)
			dbi.ClampDecimalPrecision(col, 65, 30)
			return Decimal
		})

		// 无符号整数类
		b.RegisterRules(UnsignedBigint, dbi.TCUnsignedInt8)
		b.RegisterRules(UnsignedInt, dbi.TCUnsignedInt4)
		b.RegisterRules(UnsignedMediumint, dbi.TCUnsignedInt2)
		b.RegisterRules(UnsignedSmallint, dbi.TCUnsignedInt1)

		// 日期时间类
		b.RegisterRule(dbi.TCDate, func(col *dbi.Column) *dbi.DbDataType {
			dbi.ClearNumPrecision(col)
			return Date
		})
		b.RegisterRule(dbi.TCTime, func(col *dbi.Column) *dbi.DbDataType {
			dbi.NormalizeTimeFsp(col, 6)
			return Time
		})
		b.RegisterRule(dbi.TCDateTime, func(col *dbi.Column) *dbi.DbDataType {
			dbi.NormalizeTimeFsp(col, 6)
			return Datetime
		})
		b.RegisterRule(dbi.TCTimestamp, func(col *dbi.Column) *dbi.DbDataType {
			dbi.NormalizeTimeFsp(col, 6)
			return Timestamp
		})

		// 二进制类
		b.RegisterRule(dbi.TCBinary, func(col *dbi.Column) *dbi.DbDataType {
			if col.CharMaxLength <= 0 {
				return Blob
			}
			return Binary
		})
		b.RegisterRule(dbi.TCVarbinary, func(col *dbi.Column) *dbi.DbDataType { return Varbinary })
		b.RegisterRule(dbi.TCMediumblob, func(col *dbi.Column) *dbi.DbDataType { return Mediumblob })
		b.RegisterRule(dbi.TCBlob, func(col *dbi.Column) *dbi.DbDataType { return Blob })
		b.RegisterRule(dbi.TCLongblob, func(col *dbi.Column) *dbi.DbDataType {
			col.CharMaxLength = 0
			return Longblob
		})

		// Enum/JSON
		b.RegisterRules(Enum, dbi.TCEnum)
		b.RegisterRules(JSON, dbi.TCJSON)
	})

	// 别名方言复用主方言的类型引擎
	dbi.RegisterTypeEngineAlias(DbTypeMariadb, DbTypeMysql)

	// 语法兼容族：mariadb 与 mysql 同属 mysql 语法族，
	// 跨库迁移的生成列/索引等同族判定（SameSyntaxFamily）依赖本登记
	dbi.RegisterSyntaxFamily(DbTypeMysql, "mysql")
	dbi.RegisterSyntaxFamily(DbTypeMariadb, "mysql")
}

const (
	DbTypeMysql   dbi.DbType = "mysql"
	DbTypeMariadb dbi.DbType = "mariadb"
)

var _ dbi.DbBackend = (*Backend)(nil)

type Backend struct {
	dbi.DefaultBackend
}

func (mm *Backend) GetCapabilities() dbi.MetadataCapabilities {
	// mysql：database 即 schema、无独立 schema 层；已实现视图导航、外键内省与会话内省，显式声明对应扩展能力
	// （声明与实现的一致性由 dbm 的护栏测试把守）
	// TLS：go-sql-driver 支持按名注册内存 tls.Config，故四个档位都可兑现
	// （verify-ca 由 tlsx 用 VerifyPeerCertificate 只校链实现）
	return dbi.NewAllCapabilities().
		Without(dbi.FeatSchemas).
		With(dbi.FeatViews, dbi.FeatTableRelations, dbi.FeatSessions, dbi.FeatExplain, dbi.FeatTLSStatus, dbi.FeatSlowQuery, dbi.FeatLockWait, dbi.FeatRecovery, dbi.FeatAccounts).
		WithTLSModes(tlsx.ModeRequire, tlsx.ModeVerifyCA, tlsx.ModeVerifyFull).
		WithNamespace(dbi.NamespaceHierarchy{HasDatabase: true})
}

// mysqlKeepAliveConfig 半开链路的探测预算。
//
// 驱动的默认 keepalive 走内核参数（空闲 7200s / 9 次探测 × 75s），对端崩溃或链路中断后
// 要等十多分钟才把挂住的读写判死，期间请求一直没结果也无法重试；缩短到约 1 分钟即可把
// 「假死」变成明确错误，且不影响任何长查询的语义（keepalive 只在连接空闲时发探测）
var mysqlKeepAliveConfig = net.KeepAliveConfig{
	Enable:   true,
	Idle:     30 * time.Second,
	Interval: 10 * time.Second,
	Count:    3,
}

// mysqlDialerFactory 按拨号预算构造拨号器。
//
// 作为参数注入而不是包级变量：生产只用 newMysqlKeepAliveDialer，
// 单测传入替身即可验证「拨号器真的接上了 connector」，无需改写全局状态
type mysqlDialerFactory func(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error)

// newMysqlKeepAliveDialer 返回带自定义 keepalive 的拨号器：
// 驱动默认只 SetKeepAlive(true) 走内核参数（空闲 7200s），半开链路要十多分钟才判死
func newMysqlKeepAliveDialer(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		nd := net.Dialer{Timeout: timeout, KeepAliveConfig: mysqlKeepAliveConfig}
		return nd.DialContext(ctx, network, addr)
	}
}

// GetSQLDb 构建并返回 mysql 连接池（使用带 keepalive 的拨号器）
func (mm *Backend) GetSQLDb(ctx context.Context, d *dbi.DbInfo) (*sql.DB, error) {
	return openMysqlDb(d, newMysqlKeepAliveDialer)
}

// openMysqlDb 按给定拨号器组装 DSN 并建立 sql.DB。
//
// 超时分工：Timeout 管拨号+握手；ReadTimeout/WriteTimeout 刻意不设默认值——
// 它们会按单次读写计死，给默认值会错杀导出/同步等合法长查询。
// 需要兜底的实例可在「其他连接参数」里显式写 readTimeout/writeTimeout（原样拼进 DSN，优先级高于本处默认值）；
// 「链路假死」的兜底由拨号器的 keepalive 负责。
//
// 拨号器作为参数而非包级变量：单测传入替身即可验证接线，无需改写全局状态
func openMysqlDb(d *dbi.DbInfo, dialer mysqlDialerFactory) (*sql.DB, error) {
	cfg, params, err := buildMysqlConnConfig(d)
	if err != nil {
		return nil, err
	}

	// FormatDSN会自动转义用户名密码等特殊字符，自定义参数以&拼接在其后
	dsn := cfg.FormatDSN()
	if params != "" {
		dsn = fmt.Sprintf("%s&%s", dsn, params)
	}

	connector, err := newMysqlConnector(dsn, dialer)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}

// newMysqlConnector 把 DSN 变成带 keepalive 拨号器的 connector。
//
// 必须回解析一遍而不是直接 sql.Open("mysql", dsn)：DialFunc 不在 DSN 语法里，
// 驱动的 Open 会重新 ParseDSN 出一个不含拨号器的新配置，keepalive 会被静默丢弃
// （驱动的默认拨号器只 SetKeepAlive(true)，走内核参数，半开链路要十多分钟才判死）。
// 回解析还有一处好处：用户参数写错时在建连处直接报错，而不是拖到首次取连接
func newMysqlConnector(dsn string, dialer mysqlDialerFactory) (driver.Connector, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, errorx.NewBizf("invalid mysql connection params: %s", err.Error())
	}
	// 用解析后的 Timeout：用户在参数里指定 timeout 时以用户值为准
	cfg.DialFunc = dialer(cfg.Timeout)

	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, errorx.NewBizf("build mysql connector failed: %s", err.Error())
	}
	return connector, nil
}

// buildMysqlConnConfig 组装连接配置，返回驱动配置与需要额外拼接的用户参数。
// 除 TLS 注册外均为纯计算，便于单测直接校验超时/拨号器约定
func buildMysqlConnConfig(d *dbi.DbInfo) (*mysql.Config, string, error) {
	d.Network = "tcp"
	// 使用go-sql-driver的标准DSN构建，自动对用户名、密码等特殊字符进行转义，避免注入或连接串错误
	cfg := mysql.NewConfig()
	cfg.User = d.Username
	cfg.Passwd = d.Password
	cfg.Net = d.Network
	cfg.Addr = fmt.Sprintf("%s:%d", d.Host, d.Port)
	cfg.DBName = d.Database
	cfg.Params = map[string]string{"parseTime": "true"}
	cfg.Timeout = 8 * time.Second
	// DialFunc 在此不赋值（与 DSN 无关）：由 newMysqlConnector 在回解析后的配置上注入 keepalive 拨号器

	params := d.Params
	if tlsCfg := d.EffectiveTLS(); tlsCfg != nil {
		built, err := tlsCfg.Build()
		if err != nil {
			return nil, "", err
		}
		// 注册名取完整配置指纹：同名注册会覆盖，只按材料取指纹时
		// 「同一套证书、不同档位」的两个实例会互相顶掉对方的校验强度
		name := "mayfly-" + tlsCfg.Key()
		if err := mysql.RegisterTLSConfig(name, built); err != nil {
			return nil, "", errorx.NewBizf("register mysql tls config failed: %s", err.Error())
		}
		cfg.TLSConfig = name
		// 结构化配置优先：用户手写在「其他连接参数」里的 tls 会让两处真源由驱动解析顺序决定
		params = tlsx.StripKV(params, "tls")
	}

	return cfg, params, nil
}

func (mm *Backend) GetDialect(di *dbi.DbInfo) dbi.Dialect {
	return &MysqlDialect{di: di}
}

func (mm *Backend) GetServerInfo(di *dbi.DbInfo) dbi.ServerInfo {
	return &MysqlMetadata{di: di}
}

func (mm *Backend) GetMetadataProvider(di *dbi.DbInfo) dbi.MetadataProvider {
	return &MysqlMetadata{di: di}
}
