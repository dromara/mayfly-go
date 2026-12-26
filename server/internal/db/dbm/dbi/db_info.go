package dbi

import (
	"context"
	"database/sql"
	"fmt"
	"mayfly-go/internal/pkg/tlsx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"net"
	"sync"
	"time"
)

type DbType string

func ToDbType(dbType string) DbType {
	return DbType(dbType)
}

func (dbType DbType) Equal(typ string) bool {
	return ToDbType(typ) == dbType
}

// DbConnPoolConfig 连接池配置：支持实例级自定义，未配置时使用默认值。
type DbConnPoolConfig struct {
	ConnMaxLifetime time.Duration // 连接最大存活时间
	ConnMaxIdleTime time.Duration // 闲置连接最大存活时间
	MaxOpenConns    int           // 最大打开连接数
	MaxIdleConns    int           // 最大闲置连接数
}

// DefaultDbConnPoolConfig 默认连接池配置（全局回退值）
var DefaultDbConnPoolConfig = DbConnPoolConfig{
	ConnMaxLifetime: 5 * time.Hour,
	ConnMaxIdleTime: 3 * time.Hour,
	MaxOpenConns:    10,
	MaxIdleConns:    1,
}

// Resolve 返回生效的池参数：实例配置非零则覆盖默认值
func (c DbConnPoolConfig) Resolve() (maxLifetime, maxIdleTime time.Duration, maxOpen, maxIdle int) {
	maxLifetime = DefaultDbConnPoolConfig.ConnMaxLifetime
	maxIdleTime = DefaultDbConnPoolConfig.ConnMaxIdleTime
	maxOpen = DefaultDbConnPoolConfig.MaxOpenConns
	maxIdle = DefaultDbConnPoolConfig.MaxIdleConns
	if c.ConnMaxLifetime > 0 {
		maxLifetime = c.ConnMaxLifetime
	}
	if c.ConnMaxIdleTime > 0 {
		maxIdleTime = c.ConnMaxIdleTime
	}
	if c.MaxOpenConns > 0 {
		maxOpen = c.MaxOpenConns
	}
	if c.MaxIdleConns > 0 {
		maxIdle = c.MaxIdleConns
	}
	return
}

type DbInfo struct {
	model.ExtraData // 连接需要的其他额外参数（json字符串），如oracle数据库需要指定sid等

	InstanceCode string // 实例 code（t_resource.code，type=2）
	DbCode       string // 数据库资源 code（t_db.code）
	Fingerprint  string // 连接配置指纹（实例配置 + 凭证）
	Name         string

	Type     DbType // 类型，mysql postgres等
	Host     string
	Port     int
	Username string
	Password string
	Params   string
	Database string // 纯库名（不含 schema）；库位中的 schema 段见 Schema 字段
	// Schema 运行时 schema 定位维度（非持久化）：连接建立时由请求定位参数填入；
	// 无独立 schema 层的方言（mysql/sqlite/clickhouse）恒为空。
	Schema string

	Version        DbVersion // 数据库版本信息，用于语法兼容
	DefaultVersion bool      // 经过查询数据库版本信息后，是否仍然使用默认版本

	CodePath []string
	// SshTunnelMachineCode 需要经其中转机建立通道时使用的机器 code（空串表示不启用）
	SshTunnelMachineCode string
	// RemoteAddr 建立通道前的目标原始地址，格式 ip:port；仅首次改写前记录，避免通道重建时误用已映射地址
	RemoteAddr string `json:"-"`

	Backend DbBackend

	// PoolConfig 实例级连接池配置（可选，零值使用全局默认配置）
	PoolConfig DbConnPoolConfig

	// TLS 连接加密配置（nil/disable 表示明文）。由 application 层从实例配置组装，
	// 方言只消费、不解析存储形态；证书内容不在日志与响应中出现（见 tlsx.Config.Describe）
	TLS *tlsx.Config

	// tlsFiles 只接受文件路径的驱动（libpq、DM）所需的证书落盘句柄；
	// 生命周期与连接池绑定：建立时创建，DbConn.Close 时删除
	tlsFiles *tlsx.FileSet

	// dbState 底层连接池的安全发布/读取/关闭状态。指针嵌入，保持 DbInfo 可按值拷贝。
	dbState *dbState

	// schemaCache 服务端元数据缓存（跨请求存活，按逻辑库连接单例），由 Conn() 建立连接时初始化；
	// 未建立连接的 DbInfo（如纯 SQL 生成）为 nil。用指针（非内嵌互斥量）以保持 DbInfo 可安全按值拷贝。
	schemaCache *schemaCache
}

func (di *DbInfo) String() string {
	return fmt.Sprintf("DbInfo{Code: %s, Name: %s, Type: %s, Host: %s, Port: %d, Database: %s}", di.DbCode, di.Name, di.Type, di.Host, di.Port, di.Database)
}

// GetLogDesc 获取记录日志的描述
func (di *DbInfo) GetLogDesc() string {
	return fmt.Sprintf("DB[code=%s, tag=%s, name=%s, ip=%s:%d, database=%s]", di.DbCode, di.CodePath, di.Name, di.Host, di.Port, di.Database)
}

type dbState struct {
	mu sync.RWMutex
	db *sql.DB
}

var dbStateMu sync.Mutex

func newDBState(db *sql.DB) *dbState {
	return &dbState{db: db}
}

// setDB 每次建连都发布新的状态，而不是改写旧指针。
// DbInfo 经常按值复制；若副本共享旧状态，后建的连接会覆盖先建连接，导致两个逻辑库意外共用同一个池。
func (di *DbInfo) setDB(db *sql.DB) {
	dbStateMu.Lock()
	di.dbState = newDBState(db)
	dbStateMu.Unlock()
}

func (di *DbInfo) currentDBState() *dbState {
	dbStateMu.Lock()
	state := di.dbState
	dbStateMu.Unlock()
	return state
}

func (di *DbInfo) takeDB() *sql.DB {
	state := di.currentDBState()
	if state == nil {
		return nil
	}
	state.mu.Lock()
	db := state.db
	state.db = nil
	state.mu.Unlock()
	return db
}

// GetDb 获取底层连接池。方言的 Metadata/Dialect 实现通过此方法执行 SQL，
// 不再依赖 *DbConn，解耦工厂方法与连接容器。
func (di *DbInfo) GetDb() *sql.DB {
	state := di.currentDBState()
	if state == nil {
		return nil
	}
	state.mu.RLock()
	defer state.mu.RUnlock()
	return state.db
}

// dbOrErr 取底层连接池，池不存在时返回错误而不是解引用。
//
// 为什么必须有：DbConn.Close() 会把与 DbInfo 共享的 db 置 nil，而 DbInfo 本身仍被
// 实例缓存/健康巡检等路径持有。此前 QueryContext/ExecContext/Ping 直接解引用，
// 后台巡检协程撞上正在关闭的实例就会 panic 并把整个进程带走（真机复现过）。
func (di *DbInfo) dbOrErr() (*sql.DB, error) {
	db := di.GetDb()
	if db == nil {
		return nil, errorx.NewBizf("database connection is not available (closed or never opened): %s", di.GetLogDesc())
	}
	return db, nil
}

// QueryContext 执行查询语句，返回列信息、结果集和错误。
// 支持 context 控制超时/取消。
//
// 与 DbConn.walkQueryRows 共用 buildQueryColumns/scanRowMap，保证重复列名消歧、
// QueryColumn.Key 回写与 rows.Err() 检查在各查询路径上行为一致（元数据查询常含
// SELECT a.id, b.id 之类同名列，若不去重会静默丢列）。
func (di *DbInfo) QueryContext(ctx context.Context, querySQL string, args ...any) ([]*QueryColumn, []map[string]any, error) {
	db, err := di.dbOrErr()
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, nil, err
	}
	cols, scans := buildQueryColumns(colTypes, di.Type)

	result := make([]map[string]any, 0, 16)
	for rows.Next() {
		if err := rows.Scan(scans...); err != nil {
			return cols, nil, err
		}
		result = append(result, scanRowMap(cols))
	}
	// rows.Next() 返回 false 也可能是游标中途 IO/网络错误，必须显式检查，避免静默返回截断结果
	if err := rows.Err(); err != nil {
		return cols, nil, wrapSQLError(err)
	}
	return cols, result, nil
}

// Query 便捷方法：执行查询语句，返回列信息、结果集和错误。
// 使用 context.Background()，如需控制超时请使用 QueryContext。
func (di *DbInfo) Query(querySQL string, args ...any) ([]*QueryColumn, []map[string]any, error) {
	return di.QueryContext(context.Background(), querySQL, args...)
}

// ExecContext 执行 SQL 语句，返回影响行数和错误。
// 支持 context 控制超时/取消。
func (di *DbInfo) ExecContext(ctx context.Context, sql string, args ...any) (int64, error) {
	db, err := di.dbOrErr()
	if err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	// 执行成功的 DDL 改变了库结构：立即失效服务端元数据缓存（判据见 invalidateIfDDL）
	di.invalidateIfDDL(sql)
	return res.RowsAffected()
}

// Exec 便捷方法：执行 SQL 语句，返回影响行数和错误。
// 使用 context.Background()，如需控制超时请使用 ExecContext。
func (di *DbInfo) Exec(sql string, args ...any) (int64, error) {
	return di.ExecContext(context.Background(), sql, args...)
}

// GetDialect 便捷方法：获取方言实例。
func (di *DbInfo) GetDialect() Dialect {
	return di.Backend.GetDialect(di)
}

// GetDbDataType 便捷方法：按类型名查找方言的数据类型。
func (di *DbInfo) GetDbDataType(dataType string) *DbDataType {
	return GetDbDataType(di.Type, dataType)
}

// SchemaCache 返回该连接的元数据缓存；仅在连接建立（Conn）后非 nil。
func (di *DbInfo) SchemaCache() *schemaCache {
	return di.schemaCache
}

// InvalidateSchemaCache 清空该连接的元数据缓存：使补全与资源树立即反映最新结构。
// 它是缓存失效的唯一写入口（DDL 执行后的自动失效见 invalidateIfDDL，也可直接调用本方法）。
// TTL 为兜底安全网，此处主动失效只为消除改表后的陈旧窗口；无缓存时为 no-op。
func (di *DbInfo) InvalidateSchemaCache() {
	if di.schemaCache != nil {
		di.schemaCache.invalidate()
	}
}

// Metadata 便捷方法：创建 Schema 元数据访问入口，并接入该连接的跨请求元数据缓存。
func (di *DbInfo) Metadata() *MetadataReader {
	return NewMetadataReader(di.Backend, di.Backend.GetMetadataProvider(di), di.Backend.GetServerInfo(di), di.SchemaCache())
}

// 连接数据库
func (di *DbInfo) Conn(ctx context.Context, backend DbBackend) (*DbConn, error) {
	if backend == nil {
		return nil, errorx.NewBiz("the database backend interface cannot be empty")
	}

	// 赋值Backend，方便后续获取dialect等
	di.Backend = backend
	// 池键 locator 必须在回填默认库之前定格：dbm.GetDbConn 用调用方原始入参算池键，
	// 空库位就是空 locator；回填默认库后再重建会算出另一个 Id，导致池/反向索引/关池错位
	locator := FormatLocator(di.Database, di.Schema)
	database := di.Database
	// 如果数据库为空，则使用默认数据库进行连接
	if database == "" {
		database = backend.GetServerInfo(di).GetDefaultDb()
		di.Database = database
	}

	// 若配置了中转通道则先建立，拿到实际可拨地址与通道句柄
	tunnel, err := di.dialTunnel(ctx)
	if err != nil {
		return nil, err
	}

	conn, err := backend.GetSQLDb(ctx, di)
	if err != nil {
		tunnel.Close() // 建连失败，释放已建立的通道，避免其引用计数泄漏
		di.CleanupTLSFiles()
		logx.Errorf("db connection failed: %s:%d/%s, err:%s", di.Host, di.Port, database, err.Error())
		return nil, errorx.NewBizf("db connection failed: %s", err.Error())
	}

	// 首次探活走 ctx 约束：半开链路下 Ping 是一次真实往返，没有预算时会把「取连接」也挂住，
	// 而这正是调用方（如 exec-sql 的 sqlExecTl）最需要超时生效的位置
	err = conn.PingContext(ctx)
	if err != nil {
		tunnel.Close() // 探活失败同样要释放已建立的通道
		_ = conn.Close()
		di.CleanupTLSFiles()
		logx.Errorf("db ping failed: %s:%d/%s, err:%s", di.Host, di.Port, database, err.Error())
		return nil, errorx.NewBizf("db connection failed: %s", err.Error())
	}

	// 通道句柄随连接持有，连接关闭时由其显式释放；
	// connId 使用建连前定格的 locator（与 dbm.GetDbConn 池键同源），
	// 不能用回填默认库后的 di.Database 重建——空库位调用会因此对不上池键。
	dbc := &DbConn{Id: GetDbConnId(di.DbCode, di.Fingerprint, locator), Info: di, tunnel: tunnel}

	// 使用实例级连接池配置（有则覆盖，无则使用默认值）
	maxLifetime, maxIdleTime, maxOpen, maxIdle := di.PoolConfig.Resolve()
	conn.SetConnMaxLifetime(maxLifetime)
	conn.SetConnMaxIdleTime(maxIdleTime)
	conn.SetMaxOpenConns(maxOpen)
	conn.SetMaxIdleConns(maxIdle)

	// 将底层连接存入 DbInfo，方言通过 di.GetDb() 访问
	di.setDB(conn)

	// 建立连接即初始化该逻辑库的元数据缓存；DbInfo 随连接池单例存活，后续读取 happens-after 本次写入
	di.schemaCache = newSchemaCache()

	logx.Infof("db connection: %s:%d/%s", di.Host, di.Port, database)

	return dbc, nil
}

// EffectiveTLS 返回填好默认 ServerName 的 TLS 配置副本；未启用时返回 nil。
//
// ServerName 必须取「用户配置的原始主机名」而非 di.Host：dialTunnel 会把 Host 改写为
// 通道本地地址（127.0.0.1），拿它做主机名校验会让所有经 SSH 隧道的 verify-full 连接
// 必然失败——证书 CN/SAN 是数据库域名，不是 localhost。
func (di *DbInfo) EffectiveTLS() *tlsx.Config {
	if di.TLS == nil || !di.TLS.Enabled() {
		return nil
	}
	cfg := *di.TLS
	if cfg.ServerName == "" {
		cfg.ServerName = di.originalHost()
	}
	return &cfg
}

// originalHost 取隧道建立前的目标主机名（RemoteAddr 为空说明未走隧道）
func (di *DbInfo) originalHost() string {
	if di.RemoteAddr != "" {
		if host, _, err := net.SplitHostPort(di.RemoteAddr); err == nil {
			return host
		}
		return di.RemoteAddr
	}
	return di.Host
}

// PrepareTLSFiles 为只接受文件路径的驱动准备证书文件（幂等）。
//
// 没有材料时返回 (nil, nil)：verify-* 走系统根证书的部署不需要任何文件。
func (di *DbInfo) PrepareTLSFiles() (*tlsx.FileSet, error) {
	if di.tlsFiles != nil {
		return di.tlsFiles, nil
	}
	cfg := di.EffectiveTLS()
	if cfg == nil {
		return nil, nil
	}
	fs, err := cfg.WriteFiles()
	if err != nil {
		return nil, err
	}
	di.tlsFiles = fs
	return fs, nil
}

// CleanupTLSFiles 删除临时证书目录。连接池关闭与建连失败两条路径都必须调用，
// 否则证书会以 0600 的孤文件形式长期留在临时目录里。
func (di *DbInfo) CleanupTLSFiles() {
	if di.tlsFiles == nil {
		return
	}
	if err := di.tlsFiles.Close(); err != nil {
		logx.Warnf("cleanup tls temp files failed: %s", err.Error())
	}
	di.tlsFiles = nil
}

// dialTunnel 若连接配置了中转通道，则经注册的 TunnelOpener 建立通道，
// 将 DbInfo 的目标地址改写为通道暴露的本地地址，并返回持有释放钩子的通道句柄。
// 无通道需求时返回 (nil, nil)（其 Close 对 nil 接收者安全）。
func (di *DbInfo) dialTunnel(ctx context.Context) (*Tunnel, error) {
	if di.SshTunnelMachineCode == "" {
		return nil, nil
	}
	if tunnelOpener == nil {
		return nil, errorx.NewBiz("tunnel is required but no tunnel opener is registered")
	}
	// 仅首次记录目标原始地址：通道建立后 Host/Port 被改为本地映射地址，
	// 若重复进入此处会把本地地址误当原始地址，导致通道重建后连错目标
	if di.RemoteAddr == "" {
		di.RemoteAddr = fmt.Sprintf("%s:%d", di.Host, di.Port)
	}
	tunnel, err := tunnelOpener.Open(ctx, TunnelSpec{MachineCode: di.SshTunnelMachineCode, RemoteAddr: di.RemoteAddr})
	if err != nil {
		return nil, err
	}
	di.Host = tunnel.Host
	di.Port = tunnel.Port
	return tunnel, nil
}

// DbConnIdPrefix 某库资源（t_db.code）名下全部连接池键的公共前缀（含结尾分隔符，
// 避免 `db:c2:` 误命中 `db:c26:...`），供按库配置回收连接池时前缀匹配使用。
func DbConnIdPrefix(dbCode string) string {
	if dbCode == "" {
		return ""
	}
	return fmt.Sprintf("db:%s:", dbCode)
}

// GetDbConnId 获取连接id：db:<dbCode>:<fingerprint>:<locator>。
// db 为库位 locator（无 schema 层时即纯库名，有则 `库/schema`），
// locator 本身即 (库, schema) 唯一身份，故签名不因 schema 拆段而变化。
// 空 dbCode 表示未落库的临时连接，不进入连接池（返回空 id）。
func GetDbConnId(dbCode, fingerprint, db string) string {
	prefix := DbConnIdPrefix(dbCode)
	if prefix == "" {
		return ""
	}

	return fmt.Sprintf("%s%s:%s", prefix, fingerprint, db)
}
