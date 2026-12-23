package starter

import (
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"mayfly-go/pkg/gormx"

	"github.com/glebarez/sqlite"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// TestPGDSNBuild 验证 PostgreSQL DSN 拼装：地址拆分、缺省端口、值转义与默认/覆盖参数。
func TestPGDSNBuild(t *testing.T) {
	// 固定进程时区，让默认 TimeZone 项的断言确定
	t.Setenv("TZ", "Asia/Shanghai")
	cases := []struct {
		name string
		conf DBConf
		want string
	}{
		{
			name: "默认 sslmode 与跟随本地时区",
			conf: DBConf{Address: "127.0.0.1:5432", Username: "postgres", Password: "secret", Name: "mayfly"},
			want: "host=127.0.0.1 port=5432 user=postgres password=secret dbname=mayfly sslmode=disable TimeZone=Asia/Shanghai",
		},
		{
			name: "无端口时省略 port 由驱动默认",
			conf: DBConf{Address: "db.local", Username: "u", Name: "n"},
			want: "host=db.local user=u dbname=n sslmode=disable TimeZone=Asia/Shanghai",
		},
		{
			name: "含特殊字符的值需要单引号转义",
			conf: DBConf{Address: "127.0.0.1:5432", Username: "u", Password: `p'w\ d`, Name: "my db"},
			want: `host=127.0.0.1 port=5432 user=u password='p\'w\\ d' dbname='my db' sslmode=disable TimeZone=Asia/Shanghai`,
		},
		{
			name: "config 覆盖默认参数",
			conf: DBConf{Address: "127.0.0.1:5432", Username: "u", Name: "n", Config: "sslmode=require&TimeZone=UTC&connect_timeout=5"},
			want: "host=127.0.0.1 port=5432 user=u dbname=n sslmode=require TimeZone=UTC connect_timeout=5",
		},
		{
			name: "timezone 下划线写法同样视为已覆盖",
			conf: DBConf{Address: "127.0.0.1:5432", Username: "u", Name: "n", Config: "time_zone=UTC"},
			want: "host=127.0.0.1 port=5432 user=u dbname=n sslmode=disable time_zone=UTC",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pgDSN(tc.conf); got != tc.want {
				t.Errorf("pgDSN() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestNativeTypeInferenceAcrossDialects 验证三方言完全由 GORM 原生 DataTypeOf 推导列类型：
// 实体只用方言无关的 Go 类型与 GORM size/type 语义，不依赖任何自定义 dialector 类型翻译。
//
// 大文本字段约定：size:16777216（MySQL mediumtext 上限）→ MySQL mediumtext / PG/SQLite text；
// size:16777217（>2^24）→ MySQL longtext / PG/SQLite text。
func TestNativeTypeInferenceAcrossDialects(t *testing.T) {
	type nativeTypeModel struct {
		Id     uint64 `gorm:"primarykey;AUTO_INCREMENT"`
		Medium string `gorm:"size:16777216"`
		Long   string `gorm:"size:16777217"`
		Flag   int8
		JSON   string  `gorm:"type:json"`
		Plain  string  `gorm:"type:text"`
		SizeV  string  `gorm:"type:varchar(2000)"`
		Price  float64 `gorm:"type:decimal(24,6)"`
	}

	s, err := schema.Parse(&nativeTypeModel{}, &sync.Map{}, gormx.MetaNamingStrategy())
	if err != nil {
		t.Fatalf("parse schema failed: %v", err)
	}
	dialectors := map[string]gorm.Dialector{
		"mysql":    mysql.New(mysql.Config{DSN: "user:pass@tcp(127.0.0.1:3306)/db", SkipInitializeWithVersion: true}),
		"postgres": gormx.NewPostgresDialector("host=127.0.0.1"),
		"sqlite":   sqlite.Open(":memory:"),
	}
	want := map[string]map[string]string{
		"mysql": {
			"Id": "bigint unsigned AUTO_INCREMENT", "Medium": "mediumtext", "Long": "longtext", "Flag": "tinyint",
			"JSON": "json", "Plain": "text", "SizeV": "varchar(2000)", "Price": "decimal(24,6)",
		},
		"postgres": {
			"Id": "bigserial", "Medium": "text", "Long": "text", "Flag": "smallint",
			"JSON": "json", "Plain": "text", "SizeV": "varchar(2000)", "Price": "decimal(24,6)",
		},
		"sqlite": {
			"Id": "integer PRIMARY KEY AUTOINCREMENT", "Medium": "text", "Long": "text", "Flag": "integer",
			"JSON": "json", "Plain": "text", "SizeV": "varchar(2000)", "Price": "decimal(24,6)",
		},
	}
	for dialect, fields := range want {
		d := dialectors[dialect]
		for name, expected := range fields {
			field := s.LookUpField(name)
			if field == nil {
				t.Fatalf("field %s not found in schema", name)
			}
			if got := d.DataTypeOf(field); got != expected {
				t.Errorf("[%s] DataTypeOf(%s) = %q, want %q", dialect, name, got, expected)
			}
		}
	}
}

// TestInitPostgresConnects 连接真实 PostgreSQL 验证启动路径：连接池配置生效、时间读写往返不偏移、
// AutoMigrate 走 GORM 原生 postgres 方言（size 推导 text、int8 推导 smallint）。
// 仅在设置 MAYFLY_IT_MIGRATION_POSTGRES_DSN 时运行。
func TestInitPostgresConnects(t *testing.T) {
	adminDSN := os.Getenv("MAYFLY_IT_MIGRATION_POSTGRES_DSN")
	if adminDSN == "" {
		t.Skip("set MAYFLY_IT_MIGRATION_POSTGRES_DSN to run the postgres connection test")
	}
	pgCfg, err := pgx.ParseConfig(adminDSN)
	if err != nil {
		t.Fatalf("parse dsn failed: %v", err)
	}

	conf := DBConf{
		Dialect:      DialectPostgres,
		Address:      net.JoinHostPort(pgCfg.Host, strconv.Itoa(int(pgCfg.Port))),
		Name:         pgCfg.Database,
		Username:     pgCfg.User,
		Password:     pgCfg.Password,
		MaxIdleConns: 3,
		MaxOpenConns: 11,
	}
	db, err := initDB(conf)
	if err != nil {
		t.Fatalf("initDB failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle failed: %v", err)
	}
	// t.Cleanup 按 LIFO 执行：先注册关闭连接，后注册的表清理会先执行，避免在已关闭的连接上 DROP
	t.Cleanup(func() { _ = sqlDB.Close() })
	if limit := sqlDB.Stats().MaxOpenConnections; limit != 11 {
		t.Errorf("MaxOpenConnections = %d, want 11", limit)
	}

	// 时间往返：写入当前时间再读回，Unix 秒必须一致（时区设置是否正确直接影响比较结果）。
	// 固定测试表名（专用实例上仅本测试使用），开前与结束时清理。
	const connTable = "pg_starter_it_conn"
	_ = db.Exec("DROP TABLE IF EXISTS " + connTable).Error
	t.Cleanup(func() { _ = db.Exec("DROP TABLE IF EXISTS " + connTable).Error })
	if err := db.Exec("CREATE TABLE " + connTable + " (id bigserial primary key, payload text, flag smallint, ts timestamptz)").Error; err != nil {
		t.Fatalf("create table failed: %v", err)
	}
	now := time.Now()
	if err := db.Exec("INSERT INTO "+connTable+" (payload, flag, ts) VALUES (?, ?, ?)", "x", 1, now).Error; err != nil {
		t.Fatalf("insert failed: %v", err)
	}
	var got struct {
		Payload string
		Flag    int8
		Ts      time.Time
	}
	if err := db.Raw("SELECT payload, flag, ts FROM " + connTable).Scan(&got).Error; err != nil {
		t.Fatalf("select failed: %v", err)
	}
	if got.Payload != "x" || got.Flag != 1 {
		t.Errorf("round trip mismatch: %+v", got)
	}
	if delta := got.Ts.Sub(now).Abs(); delta > time.Second {
		t.Errorf("timestamp round trip drifted by %v: got %v want %v", delta, got.Ts, now)
	}

	// 类型推导：AutoMigrate 走 GORM 原生 postgres 方言，方言无关 tag 在 pg 下推导出正确列类型
	const typesTable = "pg_starter_it_types"
	_ = db.Exec("DROP TABLE IF EXISTS " + typesTable).Error
	t.Cleanup(func() { _ = db.Exec("DROP TABLE IF EXISTS " + typesTable).Error })
	type migModel struct {
		Id   uint64 `gorm:"primarykey"`
		Body string `gorm:"size:16777216"`
		Flag int8
	}
	if err := db.Table(typesTable).AutoMigrate(&migModel{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	var types []struct {
		ColumnName string `gorm:"column:column_name"`
		DataType   string `gorm:"column:data_type"`
	}
	if err := db.Raw("SELECT column_name, data_type FROM information_schema.columns WHERE table_name = ? ORDER BY column_name", typesTable).Scan(&types).Error; err != nil {
		t.Fatalf("read column types failed: %v", err)
	}
	gotTypes := map[string]string{}
	for _, c := range types {
		gotTypes[strings.ToLower(c.ColumnName)] = strings.ToLower(c.DataType)
	}
	if gotTypes["body"] != "text" {
		t.Errorf("size:16777216 应推导为 text，got %q (all=%v)", gotTypes["body"], gotTypes)
	}
	if gotTypes["flag"] != "smallint" {
		t.Errorf("int8 应推导为 smallint，got %q (all=%v)", gotTypes["flag"], gotTypes)
	}
}
