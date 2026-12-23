package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mayfly-go/pkg/starter"
)

func writeConf(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestInitErrorClassification 配置加载的失败模式必须是「拒绝启动」而非「静默跑错配置」：
// 文件不存在是合法形态（env/默认值启动）；语法/类型/未知键错误必须 fail-fast——
// yaml 类型错误时已部分解码，继续启动会得到半文件半默认的嵌合配置（如连错数据库）。
func TestInitErrorClassification(t *testing.T) {
	// 文件不存在 → 默认值启动
	c, err := Init(filepath.Join(t.TempDir(), "nope.yml"))
	if err != nil {
		t.Fatalf("文件不存在应走默认值启动: %v", err)
	}
	if c.Server.Port != 18888 || c.DB.Dialect != starter.DialectSQLite {
		t.Errorf("默认值有误: port=%d dialect=%s", c.Server.Port, c.DB.Dialect)
	}

	// 类型错误 → 拒绝启动（旧实现仅 Warn 后以嵌合配置继续）
	p := writeConf(t, "server:\n  port: not-a-number\n")
	if _, err := Init(p); err == nil {
		t.Fatal("类型错误必须 fail-fast，不能静默用默认端口启动")
	}

	// 未知键（笔误）→ 拒绝启动
	p = writeConf(t, "server:\n  context_path: /devops\n")
	if _, err := Init(p); err == nil {
		t.Fatal("未知键必须 fail-fast，不能静默忽略笔误")
	}

	// 语法错误 → 拒绝启动
	p = writeConf(t, "server: [unclosed\n")
	if _, err := Init(p); err == nil {
		t.Fatal("语法错误必须 fail-fast")
	}

	// 合法文件 → 值生效且归一化（context-path 尾斜杠被去掉）
	p = writeConf(t, "server:\n  port: 19999\n  context-path: /devops/\ndb:\n  dialect: mysql\n  address: h:3306\n")
	c, err = Init(p)
	if err != nil {
		t.Fatalf("合法文件不应报错: %v", err)
	}
	if c.Server.Port != 19999 || c.Server.ContextPath != "/devops" || c.DB.Dialect != starter.DialectMySQL {
		t.Errorf("配置值有误: port=%d ctx=%q dialect=%s", c.Server.Port, c.Server.ContextPath, c.DB.Dialect)
	}

	// 可重入：旧实现 flag.String 重复注册会 panic
	if _, err := Init(p); err != nil {
		t.Fatalf("Init 应可重入: %v", err)
	}
}

// TestInitEnvOverridePriority 环境变量优先于配置文件。
func TestInitEnvOverridePriority(t *testing.T) {
	p := writeConf(t, "server:\n  port: 19999\n")
	t.Setenv("MAYFLY_SERVER_PORT", "20000")
	c, err := Init(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Port != 20000 {
		t.Errorf("env 应覆盖文件值，port=%d", c.Server.Port)
	}
}

// TestReplaceOsEnvValidation 非法 env 值返回错误而非 panic，端口必须在合法范围（含边界）。
func TestReplaceOsEnvValidation(t *testing.T) {
	for _, v := range []string{"abc", "0", "-1", "65536", "70000"} {
		t.Setenv("MAYFLY_SERVER_PORT", v)
		c := &Config{}
		if err := c.ReplaceOsEnv(); err == nil {
			t.Errorf("MAYFLY_SERVER_PORT=%q 应报错", v)
		}
	}
	for _, v := range []string{"1", "8080", "65535"} {
		t.Setenv("MAYFLY_SERVER_PORT", v)
		c := &Config{}
		if err := c.ReplaceOsEnv(); err != nil {
			t.Errorf("MAYFLY_SERVER_PORT=%q 不应报错: %v", v, err)
		}
	}
	t.Setenv("MAYFLY_SERVER_PORT", "8080")
	c := &Config{}
	if err := c.ReplaceOsEnv(); err != nil || c.Server.Port != 8080 {
		t.Errorf("合法端口应生效: err=%v port=%d", err, c.Server.Port)
	}
}

// TestInitEnvErrorPropagates 非法 env 必须使 Init 失败（接线层：ReplaceOsEnv 的 error 不能被吞）。
func TestInitEnvErrorPropagates(t *testing.T) {
	t.Setenv("MAYFLY_SERVER_PORT", "abc")
	p := writeConf(t, "server:\n  port: 19999\n")
	if _, err := Init(p); err == nil {
		t.Fatal("非法 env 应使 Init 失败，不能静默启动")
	}
}

// TestInitEnvOnlyBoot 纯环境变量启动（docker 形态：无配置文件）：SQLITE_PATH 定方言与地址，
// env 提供的 jwt key 不被 ApplyDefaults 的随机生成覆盖。
func TestInitEnvOnlyBoot(t *testing.T) {
	t.Setenv("MAYFLY_SQLITE_PATH", "/tmp/x.db")
	t.Setenv("MAYFLY_JWT_KEY", "env-jwt-key")
	c, err := Init(filepath.Join(t.TempDir(), "nope.yml"))
	if err != nil {
		t.Fatalf("无配置文件 + env 应能启动: %v", err)
	}
	if c.DB.Dialect != starter.DialectSQLite || c.DB.Address != "/tmp/x.db" {
		t.Errorf("SQLITE_PATH 应定方言与地址: %+v", c.DB)
	}
	if c.Jwt.Key != "env-jwt-key" {
		t.Errorf("env jwt key 不应被随机覆盖: %q", c.Jwt.Key)
	}
}

// TestInitAesEmptyKeyWarns 空 aes.key 是明文降级，必须打响亮 Warn（唯一的风险信号）；
// 配了合法 key 则不应出现该警告。日志经配置文件指定落盘（Conf.ApplyDefaults 会据此初始化 logx，
// 走真实生产路径），再回读断言——不能预设 logx 输出，会被 ApplyDefaults 重置。
func TestInitAesEmptyKeyWarns(t *testing.T) {
	dir := t.TempDir()
	confWithLog := func(name, extra string) string {
		return writeConf(t, fmt.Sprintf("server:\n  port: 19999\nlog:\n  file:\n    path: %s\n    name: %s\n%s", dir, name, extra))
	}

	// 未配 aes.key → 警告
	p := confWithLog("aes.log", "")
	if _, err := Init(p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "aes.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "资源密码将明文存储") {
		t.Errorf("空 aes.key 应 Warn 明文存储风险，日志=%q", string(data))
	}

	// 配了合法 key → 无该警告
	p = confWithLog("aes2.log", "aes:\n  key: 0123456789abcdef\n")
	if _, err := Init(p); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "aes2.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "资源密码将明文存储") {
		t.Error("配了合法 aes.key 不应出现明文警告")
	}
}

// TestReplaceOsEnvDialectConflict DB_HOST 与 SQLITE_PATH 同设时方言取决于绑定顺序，
// 属于歧义配置，必须拒绝而非让代码行序决定语义。
func TestReplaceOsEnvDialectConflict(t *testing.T) {
	t.Setenv("MAYFLY_DB_HOST", "h:3306")
	t.Setenv("MAYFLY_SQLITE_PATH", "/data/x.db")
	c := &Config{}
	if err := c.ReplaceOsEnv(); err == nil {
		t.Fatal("DB_HOST 与 SQLITE_PATH 同设应报冲突错误")
	}
}

// TestReplaceOsEnvOverrides env 覆盖矩阵：DB_HOST 隐含 mysql（docker 既定语义）、
// SQLITE_PATH 隐含 sqlite、其余字段直覆、空 env 不覆盖。
func TestReplaceOsEnvOverrides(t *testing.T) {
	c := &Config{}
	c.DB.Dialect = starter.DialectSQLite
	c.DB.Address = "file.db"
	t.Setenv("MAYFLY_DB_HOST", "mysql:3306")
	if err := c.ReplaceOsEnv(); err != nil {
		t.Fatal(err)
	}
	if c.DB.Dialect != starter.DialectMySQL || c.DB.Address != "mysql:3306" {
		t.Errorf("DB_HOST 应隐含 mysql: %+v", c.DB)
	}

	c = &Config{}
	t.Setenv("MAYFLY_DB_HOST", "")
	t.Setenv("MAYFLY_SQLITE_PATH", "/data/x.db")
	t.Setenv("MAYFLY_DB_NAME", "n")
	t.Setenv("MAYFLY_DB_USER", "u")
	t.Setenv("MAYFLY_DB_PASS", "p")
	t.Setenv("MAYFLY_AES_KEY", "0123456789abcdef")
	t.Setenv("MAYFLY_JWT_KEY", "jk")
	if err := c.ReplaceOsEnv(); err != nil {
		t.Fatal(err)
	}
	if c.DB.Dialect != starter.DialectSQLite || c.DB.Address != "/data/x.db" ||
		c.DB.Name != "n" || c.DB.Username != "u" || c.DB.Password != "p" ||
		c.Aes.Key != "0123456789abcdef" || c.Jwt.Key != "jk" {
		t.Errorf("env 覆盖矩阵有误: %+v", c)
	}

	// 空 env 不覆盖文件值
	c = &Config{}
	c.Server.Port = 19999
	t.Setenv("MAYFLY_SERVER_PORT", "")
	if err := c.ReplaceOsEnv(); err != nil || c.Server.Port != 19999 {
		t.Errorf("空 env 不应覆盖: err=%v port=%d", err, c.Server.Port)
	}
}

// TestAesKeyValidation aes key 长度校验：空 key 合法（明文降级，Init 会 Warn），非空必须 16/24/32。
func TestAesKeyValidation(t *testing.T) {
	for _, k := range []string{"", "0123456789abcdef", "0123456789abcdef01234567", "0123456789abcdef0123456789abcdef"} {
		a := Aes{Key: k}
		if err := a.ApplyDefaults(); err != nil {
			t.Errorf("key 长度 %d 应合法: %v", len(k), err)
		}
	}
	a := Aes{Key: "short"}
	err := a.ApplyDefaults()
	if err == nil || !strings.Contains(err.Error(), "aes.key") {
		t.Errorf("非法长度应报 aes.key 配置错误，got: %v", err)
	}
}

// TestInitPostgresConf 配置文件直接声明 postgres 方言应通过 options 校验并保留连接参数。
func TestInitPostgresConf(t *testing.T) {
	p := writeConf(t, "db:\n  dialect: postgres\n  address: 127.0.0.1:5432\n  name: mayfly\n  username: postgres\n  password: postgres\n  config: sslmode=disable&TimeZone=Asia/Shanghai\n")
	c, err := Init(p)
	if err != nil {
		t.Fatalf("postgres 配置应合法: %v", err)
	}
	if c.DB.Dialect != starter.DialectPostgres || c.DB.Address != "127.0.0.1:5432" ||
		c.DB.Config != "sslmode=disable&TimeZone=Asia/Shanghai" {
		t.Errorf("postgres 配置解析有误: %+v", c.DB)
	}
}

// TestReplaceOsEnvPostgresDialect 显式 DIALECT 支持 postgres：与 DB_HOST 组合可从 docker 既有
// 环境变量形态切到 postgres，其余连接字段照常直覆。
func TestReplaceOsEnvPostgresDialect(t *testing.T) {
	t.Setenv("MAYFLY_DB_HOST", "127.0.0.1:5432")
	t.Setenv("MAYFLY_DB_DIALECT", "postgres")
	t.Setenv("MAYFLY_DB_NAME", "mayfly")
	t.Setenv("MAYFLY_DB_USER", "postgres")
	t.Setenv("MAYFLY_DB_PASS", "pwd")
	c := &Config{}
	if err := c.ReplaceOsEnv(); err != nil {
		t.Fatal(err)
	}
	if c.DB.Dialect != starter.DialectPostgres || c.DB.Address != "127.0.0.1:5432" ||
		c.DB.Name != "mayfly" || c.DB.Username != "postgres" || c.DB.Password != "pwd" {
		t.Errorf("postgres env 覆盖有误: %+v", c.DB)
	}
}

// TestReplaceOsEnvDialectValidation 未知方言必须拒绝启动；显式方言与地址类变量指向不同数据库时拒绝，
// 避免把 sqlite 文件路径当成 pg 主机去连接。
func TestReplaceOsEnvDialectValidation(t *testing.T) {
	t.Setenv("MAYFLY_DB_DIALECT", "oracle")
	if err := (&Config{}).ReplaceOsEnv(); err == nil {
		t.Fatal("未知方言应报错")
	}

	t.Setenv("MAYFLY_DB_DIALECT", "postgres")
	t.Setenv("MAYFLY_SQLITE_PATH", "/data/x.db")
	if err := (&Config{}).ReplaceOsEnv(); err == nil {
		t.Fatal("postgres 方言与 SQLITE_PATH 同设应报冲突")
	}

	t.Setenv("MAYFLY_DB_DIALECT", "sqlite")
	t.Setenv("MAYFLY_SQLITE_PATH", "")
	t.Setenv("MAYFLY_DB_HOST", "h:3306")
	if err := (&Config{}).ReplaceOsEnv(); err == nil {
		t.Fatal("sqlite 方言与 DB_HOST 同设应报冲突")
	}

	t.Setenv("MAYFLY_DB_DIALECT", "sqlite")
	t.Setenv("MAYFLY_DB_HOST", "")
	t.Setenv("MAYFLY_SQLITE_PATH", "/data/x.db")
	c := &Config{}
	if err := c.ReplaceOsEnv(); err != nil || c.DB.Dialect != starter.DialectSQLite {
		t.Errorf("sqlite 方言与 SQLITE_PATH 应兼容: err=%v dialect=%s", err, c.DB.Dialect)
	}
}
