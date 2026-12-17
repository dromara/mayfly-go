package mysql

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"mayfly-go/internal/db/dbm/dbi"

	drivermysql "github.com/go-sql-driver/mysql"
)

// newTestDbInfo 造一份最小可用的连接信息（不实际连库）
func newTestDbInfo(host string, port int) *dbi.DbInfo {
	return &dbi.DbInfo{
		Type:     DbTypeMysql,
		Host:     host,
		Port:     port,
		Username: "u",
		Password: "p",
		Database: "demo",
	}
}

// newTestDsn 按 GetSQLDb 的方式拼出最终 DSN
func newTestDsn(t *testing.T, d *dbi.DbInfo) string {
	t.Helper()
	cfg, params, err := buildMysqlConnConfig(d)
	if err != nil {
		t.Fatalf("构建配置失败: %v", err)
	}
	dsn := cfg.FormatDSN()
	if params != "" {
		dsn = dsn + "&" + params
	}
	return dsn
}

// silentListener 接受连接后立刻断开，用于让驱动「拨号成功、握手失败」
func silentListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	return ln
}

// TestBuildMysqlConnConfigTimeouts 锁定超时分工：
//   - Timeout 管拨号+握手，必须有值
//   - ReadTimeout/WriteTimeout 必须保持 0：它们按单次读写计死，给默认值会错杀导出/同步等
//     合法长查询；“链路假死”的兜底交给 keepalive 拨号器
func TestBuildMysqlConnConfigTimeouts(t *testing.T) {
	cfg, params, err := buildMysqlConnConfig(newTestDbInfo("127.0.0.1", 3306))
	if err != nil {
		t.Fatalf("构建配置失败: %v", err)
	}

	if cfg.Timeout != 8*time.Second {
		t.Fatalf("拨号+握手预算应为 8s，实际: %v", cfg.Timeout)
	}
	if cfg.ReadTimeout != 0 || cfg.WriteTimeout != 0 {
		t.Fatalf("不得给出读写超时默认值（会错杀长查询），实际 read=%v write=%v", cfg.ReadTimeout, cfg.WriteTimeout)
	}
	if params != "" {
		t.Fatalf("未配置额外参数时不得拼出额外 DSN 片段，实际: %q", params)
	}

	dsn := cfg.FormatDSN()
	if !strings.Contains(dsn, "parseTime=true") {
		t.Fatalf("DSN 必须保留 parseTime=true，实际: %s", dsn)
	}
	if !strings.Contains(dsn, "timeout=8s") {
		t.Fatalf("DSN 必须带上拨号超时，实际: %s", dsn)
	}
}

// TestOpenMysqlDbRoutesThroughInjectedDialer 锁定「拨号器真的接上了 connector」：
// DialFunc 不在 DSN 语法里，若用 sql.Open("mysql", dsn)（驱动会重新 ParseDSN），
// 拨号器会被静默丢弃、退回内核默认 keepalive。这里注入替身后实际取一次连接，
// 断言它被调用且收到 DSN 解析出的拨号预算
func TestOpenMysqlDbRoutesThroughInjectedDialer(t *testing.T) {
	ln := silentListener(t)

	called := make(chan time.Duration, 1)
	recorder := func(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			select {
			case called <- timeout:
			default:
			}
			nd := net.Dialer{Timeout: timeout, KeepAliveConfig: mysqlKeepAliveConfig}
			return nd.DialContext(ctx, network, addr)
		}
	}

	db, err := openMysqlDb(newTestDbInfo("127.0.0.1", ln.Addr().(*net.TCPAddr).Port), recorder)
	if err != nil {
		t.Fatalf("构建 sql.DB 失败: %v", err)
	}
	defer db.Close()

	// 建连必然失败（测试服务端收到就断），但拨号必须经过注入的拨号器
	_ = db.PingContext(context.Background())

	select {
	case used := <-called:
		if used != 8*time.Second {
			t.Fatalf("拨号预算应为 DSN 解析出的 8s，实际: %v", used)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("注入的拨号器没有被调用：connector 未接上 DialFunc（退回 sql.Open 会被静默丢弃）")
	}
}

// TestGetSQLDbWiresKeepAliveDialer 守卫生产入口：GetSQLDb 必须把 keepalive 拨号器传给
// openMysqlDb。上面那条用例注入的是替身，只有这条能证明真实入口没退回 sql.Open
func TestGetSQLDbWiresKeepAliveDialer(t *testing.T) {
	src, err := os.ReadFile("backend.go")
	if err != nil {
		t.Fatalf("读取 backend.go 失败: %v", err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "backend.go", src, 0)
	if err != nil {
		t.Fatalf("解析 backend.go 失败: %v", err)
	}

	var body string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "GetSQLDb" || fn.Body == nil {
			continue
		}
		start := fset.Position(fn.Body.Lbrace).Offset
		end := fset.Position(fn.Body.Rbrace).Offset
		body = string(src[start:end])
		break
	}
	if body == "" {
		t.Fatal("未找到 GetSQLDb 函数体，入口守卫需要随之更新")
	}
	if !strings.Contains(body, "openMysqlDb") || !strings.Contains(body, "newMysqlKeepAliveDialer") {
		t.Fatalf("GetSQLDb 必须通过 openMysqlDb 注入 newMysqlKeepAliveDialer，实际函数体: %s", strings.TrimSpace(body))
	}
	if strings.Contains(body, "sql.Open(") {
		t.Fatal("GetSQLDb 不得使用 sql.Open：它会丢弃 DialFunc")
	}
}

// TestMysqlKeepAliveDialerDials 拨号器既要把连接真正建立起来，也要响应 ctx：
// 取消后必须立刻失败，不能自己去睡 8 秒
func TestMysqlKeepAliveDialerDials(t *testing.T) {
	ln := silentListener(t)

	dial := newMysqlKeepAliveDialer(8 * time.Second)
	conn, err := dial(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("拨号失败: %v", err)
	}
	_ = conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := dial(ctx, "tcp", ln.Addr().String()); err == nil {
		t.Fatal("ctx 已取消时拨号必须失败")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("ctx 已取消时必须快速失败，实际等待 %v", elapsed)
	}
}

// TestNewMysqlConnectorUsesParsedTimeout 用户显式指定 timeout 时，拨号器预算必须跟随用户值
func TestNewMysqlConnectorUsesParsedTimeout(t *testing.T) {
	d := newTestDbInfo("127.0.0.1", 3306)
	d.Params = "timeout=30s"

	dsn := newTestDsn(t, d)
	parsed, err := drivermysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("拼接后的 DSN 必须可被驱动解析: %v", err)
	}
	if parsed.Timeout != 30*time.Second {
		t.Fatalf("用户 timeout 必须进入驱动配置，实际: %v", parsed.Timeout)
	}

	var used time.Duration
	recorder := func(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
		used = timeout
		return newMysqlKeepAliveDialer(timeout)
	}

	if _, err := newMysqlConnector(dsn, recorder); err != nil {
		t.Fatalf("构建 connector 失败: %v", err)
	}
	if used != 30*time.Second {
		t.Fatalf("拨号预算必须取用户值 30s，实际: %v", used)
	}
}

// TestGetSQLDbRejectsInvalidParams 用户参数写错必须在建连处报错，而不是拖到首次取连接
func TestGetSQLDbRejectsInvalidParams(t *testing.T) {
	d := newTestDbInfo("127.0.0.1", 3306)
	d.Params = "readTimeout=not-a-duration"

	if _, err := new(Backend).GetSQLDb(context.Background(), d); err == nil {
		t.Fatal("非法连接参数必须直接报错")
	}
}

// TestBuildMysqlConnConfigKeepsUserParams 用户写在「其他连接参数」里的超时必须原样透传：
// 这是运维给单个实例兜底 readTimeout/writeTimeout 的唯一入口，不能被重写或丢弃
func TestBuildMysqlConnConfigKeepsUserParams(t *testing.T) {
	d := newTestDbInfo("127.0.0.1", 3306)
	d.Params = "readTimeout=30s&writeTimeout=30s&charset=utf8mb4"

	cfg, params, err := buildMysqlConnConfig(d)
	if err != nil {
		t.Fatalf("构建配置失败: %v", err)
	}
	if params != d.Params {
		t.Fatalf("用户参数必须原样保留，期望 %q，实际 %q", d.Params, params)
	}

	// 拼接后的 DSN 必须让用户值进入驱动解析
	dsn := cfg.FormatDSN() + "&" + params
	parsed, err := drivermysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("拼接后的 DSN 必须可被驱动解析: %v", err)
	}
	if parsed.ReadTimeout != 30*time.Second || parsed.WriteTimeout != 30*time.Second {
		t.Fatalf("用户显式超时必须以 DSN 为准，实际 read=%v write=%v", parsed.ReadTimeout, parsed.WriteTimeout)
	}
}
