package starter

import (
	"fmt"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/stringx"
	"strings"
)

type Conf struct {
	Server ServerConf `yaml:"server"`
	DB     DBConf     `yaml:"db"`
	Jwt    JwtConf    `yaml:"jwt"`
	Log    LogConf    `yaml:"log"`
	Redis  RedisConf  `yaml:"redis"`

	// isApplyDefaults 幂等旗标：命中即整体跳过（含归一化/校验），因此 apply 后再改配置必须重新构造 Conf，
	// 否则改动不会经过归一化与校验（如 context-path 尾斜杠）
	isApplyDefaults bool
}

func (c *Conf) ApplyDefaults() error {
	if c.isApplyDefaults {
		return nil
	}

	if err := c.Log.ApplyDefaults(); err != nil {
		return err
	}
	// 优先初始化log，因为后续的一些配置ApplyDefaults方法中可能会用到
	logx.Init(logx.Config{
		Level:     c.Log.Level,
		Type:      c.Log.Type,
		AddSource: c.Log.AddSource,
		Filename:  c.Log.File.Name,
		Filepath:  c.Log.File.Path,
		MaxSize:   c.Log.File.MaxSize,
		MaxAge:    c.Log.File.MaxAge,
		Compress:  c.Log.File.Compress,
	})

	if err := ApplyConfigDefaults(c); err != nil {
		return err
	}

	c.isApplyDefaults = true
	return nil
}

/************************ server ************************/

// ServerConf 配置
type ServerConf struct {
	Lang        string `yaml:"lang" default:"zh-cn" options:"zh-cn,en"`
	Port        int    `yaml:"port" default:"18888"`
	Model       string `yaml:"model" default:"release" options:"release,debug"`
	ContextPath string `yaml:"context-path"` // 请求路径上下文
	Cors        bool   `yaml:"cors"`

	// TLS 配置
	TLS struct {
		Enable   bool   `yaml:"enable"`    // 是否启用tls
		KeyFile  string `yaml:"key-file"`  // 私钥文件路径
		CertFile string `yaml:"cert-file"` // 证书文件路径
	} `yaml:"tls"`

	Statics []struct {
		RelativePath string `yaml:"relative-path"`
		Root         string `yaml:"root"`
	} `yaml:"statics"`

	StaticFiles []struct {
		RelativePath string `yaml:"relative-path"`
		Filepath     string `yaml:"filepath"`
	} `yaml:"static-files"`
}

var _ ConfigItem = (*ServerConf)(nil)

func (s *ServerConf) ApplyDefaults() error {
	// context-path 归一化：去掉尾斜杠（"/" 即根路径，归一为空）。路由注册（/api 组）与静态前缀判断
	// 共享这一唯一真源；不归一的话 "/" 或 "/devops/" 会让前缀门禁把所有正常请求误判为「前缀之外」。
	s.ContextPath = strings.TrimRight(s.ContextPath, "/")
	// 缺前导斜杠会让 gin 注册路由时直接 panic，在配置加载期给出明确错误
	if s.ContextPath != "" && !strings.HasPrefix(s.ContextPath, "/") {
		return NewConfigError("server.context-path", "必须以 / 开头，如 /devops")
	}
	return ApplyConfigDefaults(s, "server")
}

func (s *ServerConf) GetPort() string {
	return fmt.Sprintf(":%d", s.Port)
}

/************************ db ************************/

type DbDialect string

const (
	DialectMySQL    DbDialect = "mysql"
	DialectSQLite   DbDialect = "sqlite"
	DialectPostgres DbDialect = "postgres"
)

// DBConf 配置
type DBConf struct {
	Dialect      DbDialect `yaml:"dialect" default:"sqlite" options:"mysql,sqlite,postgres"` // 数据库类型
	Address      string    `yaml:"address" default:"mayfly-go.db"`                           // 地址
	Name         string    `yaml:"name"`                                                     // 数据库名
	Username     string    `yaml:"username"`
	Password     string    `yaml:"password"`
	Config       string    `yaml:"config"` // 额外连接参数：mysql 如 charset=utf8&loc=Local&parseTime=true；postgres 如 sslmode=disable&TimeZone=Asia/Shanghai（key=value&key=value）
	MaxIdleConns int       `yaml:"max-idle-conns" default:"5"`
	MaxOpenConns int       `yaml:"max-open-conns" default:"50"` // 0 在 database/sql 语义里是「不限连接」，长事务场景会放大成连接风暴，因此必须给出上限
}

/************************ jwt ************************/

// JwtConf 配置
type JwtConf struct {
	Key                    string `yaml:"key"`
	ExpireTime             uint64 `yaml:"expire-time" default:"1440"`               // 过期时间，单位分钟
	RefreshTokenExpireTime uint64 `yaml:"refresh-token-expire-time" default:"7200"` // 刷新token的过期时间，单位分钟
}

var _ ConfigItem = (*JwtConf)(nil)

func (j *JwtConf) ApplyDefaults() error {
	if j.Key == "" {
		// 如果配置文件中的jwt key为空，则随机生成字符串。
		// 密钥值绝不能落日志：拿到 key 即可伪造任意用户 token，只提示事实与后果
		j.Key = stringx.Rand(32)
		logx.Warn("配置项 [jwt.key] 未设置，已随机生成（重启后所有旧 token 失效）；生产环境请显式配置强随机密钥")
	}

	return ApplyConfigDefaults(j, "jwt")
}

/************************ log ************************/

// LogConf 配置
type LogConf struct {
	Level     string `yaml:"level" default:"info" options:"debug,info,warn,error"`
	Type      string `yaml:"type" default:"text" options:"text,json"`
	AddSource bool   `yaml:"add-source"`

	File struct {
		Name     string `yaml:"name" default:"mayfly-go.log"`
		Path     string `yaml:"path"`
		MaxSize  int    `yaml:"max-size"`
		MaxAge   int    `yaml:"max-age"`
		Compress bool   `yaml:"compress"`
	} `yaml:"file"`
}

var _ ConfigItem = (*LogConf)(nil)

func (l *LogConf) ApplyDefaults() error {
	return ApplyConfigDefaults(l, "log")
}

/************************ redis ************************/

// RedisConf 配置
type RedisConf struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port" default:"6379"` // 只配 host 不配 port 时按 Redis 默认端口，避免拼出 "host:0" 连接失败难归因
	Password string `yaml:"password"`
	Db       int    `yaml:"db"`
}
