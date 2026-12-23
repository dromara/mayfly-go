package starter

import (
	"net"
	"os"
	"strings"
	"time"
)

// pgDSN 由配置拼出 PostgreSQL 关键字 DSN。
//
// 默认值只在用户未于 config 中覆盖时生效：sslmode=disable 与 mysql 默认不启用 TLS 的形态对齐；
// 会话时区默认跟随进程本地时区（IANA 名），保证 SQL 里的 NOW()/TO_CHAR 与 Go 侧本地时间
// 截断键一致，同时 GORM postgres 方言靠 DSN 里的 TimeZone 项注册 timestamp 的扫描时区。
// 无法推断本地时区名时不设置该项，交给 PostgreSQL 服务端默认值。
func pgDSN(dbConf DBConf) string {
	host, port := dbConf.Address, ""
	if h, p, err := net.SplitHostPort(dbConf.Address); err == nil {
		host, port = h, p
	}

	parts := []string{"host=" + pgDSNValue(host)}
	if port != "" {
		parts = append(parts, "port="+port)
	}
	if dbConf.Username != "" {
		parts = append(parts, "user="+pgDSNValue(dbConf.Username))
	}
	if dbConf.Password != "" {
		parts = append(parts, "password="+pgDSNValue(dbConf.Password))
	}
	if dbConf.Name != "" {
		parts = append(parts, "dbname="+pgDSNValue(dbConf.Name))
	}

	keys, segments := pgConfigParams(dbConf.Config)
	if !keys["sslmode"] {
		parts = append(parts, "sslmode=disable")
	}
	if !keys["timezone"] {
		if tz := localTimeZoneName(); tz != "" {
			parts = append(parts, "TimeZone="+pgDSNValue(tz))
		}
	}
	parts = append(parts, segments...)
	return strings.Join(parts, " ")
}

// localTimeZoneName 返回进程本地时区的 IANA 名（如 Asia/Shanghai），无法确定时返回空串。
//
// Go 在未显式设置 TZ 时把 time.Local 命名为 "Local"，而 PostgreSQL 不接受这个字面量，
// 只能从 TZ 环境变量、/etc/timezone 或 /etc/localtime 链接反推具体时区名。
func localTimeZoneName() string {
	valid := func(tz string) bool {
		if tz == "" || tz == "Local" {
			return false
		}
		_, err := time.LoadLocation(tz)
		return err == nil
	}
	if tz := os.Getenv("TZ"); valid(tz) {
		return tz
	}
	if tz := time.Local.String(); valid(tz) {
		return tz
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if tz := strings.TrimSpace(string(b)); valid(tz) {
			return tz
		}
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.LastIndex(target, "zoneinfo/"); i >= 0 {
			if tz := target[i+len("zoneinfo/"):]; valid(tz) {
				return tz
			}
		}
	}
	return ""
}

// pgConfigParams 把 config 里的额外连接参数（key=value&key=value）拆成「已声明键集合」与
// 「DSN 片段」。键名归一为小写去下划线（PostgreSQL 参数大小写不敏感，time_zone/timezone/TimeZone
// 等价），用于判断用户是否覆盖默认值；值的引号形态在此统一规范化。
func pgConfigParams(config string) (keys map[string]bool, segments []string) {
	keys = map[string]bool{}
	for _, item := range strings.Split(config, "&") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, value, ok := strings.Cut(item, "=")
		if !ok {
			segments = append(segments, item)
			continue
		}
		keys[strings.ReplaceAll(strings.ToLower(key), "_", "")] = true
		segments = append(segments, key+"="+pgDSNValue(value))
	}
	return keys, segments
}

// pgDSNValue 按 libpq/pgx 关键字 DSN 规则转义参数值：含空白、单引号或反斜杠时用单引号包裹
// 并转义内部的反斜杠与单引号，否则原样输出。
func pgDSNValue(v string) string {
	if v == "" {
		return "''"
	}
	if !strings.ContainsAny(v, " '\\") {
		return v
	}
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `'`, `\'`)
	return "'" + v + "'"
}
