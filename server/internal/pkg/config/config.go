package config

import (
	"errors"
	"fmt"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/starter"
	"mayfly-go/pkg/utils/ymlx"
	"os"
	"path/filepath"
	"strconv"
)

// 配置文件映射对象
var Conf *Config

// Init 加载配置：配置文件（严格解析）→ 环境变量覆盖 → 默认值与校验。
// configPath 由调用方传入（CLI 解析属 main 的职责），本函数可单测、可重入。
func Init(configPath string) (*Config, error) {
	path, err := filepath.Abs(configPath)
	if err != nil {
		return nil, fmt.Errorf("获取配置文件绝对路径失败: %w", err)
	}
	yc := &Config{}
	if err := ymlx.LoadYmlStrict(path, yc); err != nil {
		// 文件不存在是合法形态（纯环境变量/默认值启动）；其余错误（语法/类型/未知键）必须 fail-fast：
		// yaml 类型错误时已完成部分解码，继续启动会得到「半文件半默认」的嵌合配置（如连错数据库）
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("加载配置文件失败: %w", err)
		}
		logx.Warnf("配置文件[%s]不存在，使用系统默认配置或环境变量配置", path)
	}
	if err := yc.ReplaceOsEnv(); err != nil {
		return nil, err
	}
	if err := yc.ApplyDefaults(); err != nil {
		return nil, err
	}
	if yc.Aes.Key == "" {
		logx.Warn("配置项 [aes.key] 未设置，资源密码将明文存储；生产环境请配置16/24/32位AES密钥" +
			"（注意：事后补配密钥不会自动加密存量明文记录，需重新保存）")
	}

	Conf = yc
	return yc, nil
}

// yaml配置文件映射对象
type Config struct {
	starter.Conf `yaml:",inline"`

	Aes Aes `yaml:"aes"`
}

var _ starter.ConfigItem = (*Config)(nil)

func (c *Config) ApplyDefaults() error {
	if err := c.Conf.ApplyDefaults(); err != nil {
		return err
	}

	if err := c.Aes.ApplyDefaults(); err != nil {
		return err
	}

	return nil
}

// envBinding 环境变量覆盖绑定：新增可覆盖配置项只需在 envBindings 追加一行，不改覆盖逻辑
type envBinding struct {
	name  string
	apply func(c *Config, value string) error
}

var envBindings = []envBinding{
	{"MAYFLY_SERVER_PORT", func(c *Config, v string) error {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("服务端口号需为 1-65535 的数字，当前为 %q", v)
		}
		c.Server.Port = port
		return nil
	}},
	// DB_HOST 隐含 mysql 方言（docker 部署的既定语义）；与 SQLITE_PATH 互斥，见 ReplaceOsEnv
	{"MAYFLY_DB_HOST", func(c *Config, v string) error {
		c.DB.Address = v
		c.DB.Dialect = starter.DialectMySQL
		return nil
	}},
	{"MAYFLY_DB_NAME", func(c *Config, v string) error { c.DB.Name = v; return nil }},
	{"MAYFLY_DB_USER", func(c *Config, v string) error { c.DB.Username = v; return nil }},
	{"MAYFLY_DB_PASS", func(c *Config, v string) error { c.DB.Password = v; return nil }},
	{"MAYFLY_SQLITE_PATH", func(c *Config, v string) error {
		c.DB.Address = v
		c.DB.Dialect = starter.DialectSQLite
		return nil
	}},
	// DB_DIALECT 显式声明元数据库方言（mysql/sqlite/postgres）。放在地址类绑定之后：
	// docker 既定语义是 DB_HOST 隐含 mysql，要经 DB_HOST 连 postgres 时由本项覆盖。
	{"MAYFLY_DB_DIALECT", func(c *Config, v string) error {
		c.DB.Dialect = starter.DbDialect(v)
		return nil
	}},
	{"MAYFLY_AES_KEY", func(c *Config, v string) error { c.Aes.Key = v; return nil }},
	{"MAYFLY_JWT_KEY", func(c *Config, v string) error { c.Jwt.Key = v; return nil }},
}

// ReplaceOsEnv 用系统环境变量覆盖配置（环境变量优先于配置文件）。
// 非法值返回错误而非 panic，由调用方决定启动失败；歧义组合（DB_HOST 与 SQLITE_PATH 同设，
// 方言取决于绑定顺序）直接拒绝，不让代码行序决定配置语义。
func (c *Config) ReplaceOsEnv() error {
	if os.Getenv("MAYFLY_DB_HOST") != "" && os.Getenv("MAYFLY_SQLITE_PATH") != "" {
		return errors.New("环境变量 [MAYFLY_DB_HOST] 与 [MAYFLY_SQLITE_PATH] 不能同时设置（方言冲突）")
	}
	if v := os.Getenv("MAYFLY_DB_DIALECT"); v != "" {
		switch starter.DbDialect(v) {
		case starter.DialectMySQL, starter.DialectSQLite, starter.DialectPostgres:
		default:
			return fmt.Errorf("环境变量 [MAYFLY_DB_DIALECT] 配置错误: 需为 mysql/sqlite/postgres 之一，当前为 %q", v)
		}
		// 显式方言与地址类变量必须指向同一种数据库：比如声明 postgres 却只给了 SQLITE_PATH，
		// 地址会被当成 pg 主机去连接，报错难归因；声明 sqlite 却给 DB_HOST 同理
		if v == string(starter.DialectSQLite) && os.Getenv("MAYFLY_DB_HOST") != "" {
			return errors.New("环境变量 [MAYFLY_DB_DIALECT] 为 sqlite，不能与 [MAYFLY_DB_HOST] 同时设置（方言冲突）")
		}
		if v != string(starter.DialectSQLite) && os.Getenv("MAYFLY_SQLITE_PATH") != "" {
			return errors.New("环境变量 [MAYFLY_DB_DIALECT] 非 sqlite，不能与 [MAYFLY_SQLITE_PATH] 同时设置（方言冲突）")
		}
	}
	for _, b := range envBindings {
		v := os.Getenv(b.name)
		if v == "" {
			continue
		}
		if err := b.apply(c, v); err != nil {
			return fmt.Errorf("环境变量 [%s] 配置错误: %w", b.name, err)
		}
	}
	return nil
}
