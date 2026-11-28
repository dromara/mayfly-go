package starter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mayfly-go/pkg/logx"
)

// TestServerConfContextPathNormalize context-path 归一化是路由注册（/api 组）与静态前缀判断的唯一真源：
// 尾斜杠需要去掉（"/" 即根路径，归一为空），否则前缀门禁按字符串拼接会把所有正常请求误判为「前缀之外」；
// 缺前导斜杠会让 gin 注册路由时直接 panic，必须在配置加载期给出明确错误。
func TestServerConfContextPathNormalize(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"/", "", false},
		{"/devops", "/devops", false},
		{"/devops/", "/devops", false},
		{"/devops//", "/devops", false},
		{"/a/b/", "/a/b", false},
		{"devops", "", true},
	}
	for _, c := range cases {
		s := ServerConf{ContextPath: c.in}
		err := s.ApplyDefaults()
		if c.wantErr {
			if err == nil {
				t.Errorf("ContextPath=%q 应报配置错误（缺前导斜杠）", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ContextPath=%q ApplyDefaults 报错: %v", c.in, err)
			continue
		}
		if s.ContextPath != c.want {
			t.Errorf("ContextPath=%q 归一化后 = %q, want %q", c.in, s.ContextPath, c.want)
		}
	}
}

// TestApplyConfigDefaultsDispatchesServerConf 锁住接线：Conf 经反射递归必须能 dispatch 到
// ServerConf.ApplyDefaults（生产路径 Conf.ApplyDefaults → ApplyConfigDefaults(c) → Server 字段），
// 否则归一化逻辑存在但不会被执行，配置 "/devops/" 依然全站 404。
func TestApplyConfigDefaultsDispatchesServerConf(t *testing.T) {
	c := Conf{Server: ServerConf{ContextPath: "/devops/"}}
	if err := ApplyConfigDefaults(&c); err != nil {
		t.Fatal(err)
	}
	if c.Server.ContextPath != "/devops" {
		t.Errorf("Conf 递归未 dispatch 到 ServerConf.ApplyDefaults，ContextPath = %q, want /devops", c.Server.ContextPath)
	}
}

// TestApplyConfigDefaultsZeroValueSemantics 锁死「零值即未设置」的有意语义（见 ApplyConfigDefaults godoc）：
// 显式 0 会被 default 覆盖——max-open-conns: 0 必须被收成 50（0=不限连接会放大成连接风暴），
// 防止后人把这条有意约束当 bug「修」掉；非零显式值不受影响。
func TestApplyConfigDefaultsZeroValueSemantics(t *testing.T) {
	db := DBConf{MaxOpenConns: 0, MaxIdleConns: 0}
	if err := ApplyConfigDefaults(&db, "db"); err != nil {
		t.Fatal(err)
	}
	if db.MaxOpenConns != 50 || db.MaxIdleConns != 5 {
		t.Errorf("零值应被默认值覆盖: open=%d idle=%d", db.MaxOpenConns, db.MaxIdleConns)
	}

	db = DBConf{MaxOpenConns: 20}
	if err := ApplyConfigDefaults(&db, "db"); err != nil {
		t.Fatal(err)
	}
	if db.MaxOpenConns != 20 {
		t.Errorf("非零显式值不应被覆盖: open=%d", db.MaxOpenConns)
	}

	j := JwtConf{Key: "k", ExpireTime: 0}
	if err := j.ApplyDefaults(); err != nil {
		t.Fatal(err)
	}
	if j.ExpireTime != 1440 {
		t.Errorf("expire-time 零值应被默认值覆盖: %d", j.ExpireTime)
	}
}

// TestRedisConfPortDefault 只配 host 不配 port 时应走 Redis 默认端口，避免拼出 "host:0" 连接失败难归因。
func TestRedisConfPortDefault(t *testing.T) {
	r := RedisConf{Host: "h"}
	if err := ApplyConfigDefaults(&r, "redis"); err != nil {
		t.Fatal(err)
	}
	if r.Port != 6379 {
		t.Errorf("port 默认值应为 6379，got %d", r.Port)
	}
}

// TestJwtConfKeyNotLogged 随机生成的 jwt 密钥绝不能落日志：拿到 key 即可伪造任意用户 token。
// 日志写临时文件后回读，断言「有提示、无密钥」。
func TestJwtConfKeyNotLogged(t *testing.T) {
	dir := t.TempDir()
	logx.Init(logx.Config{Level: "info", Type: "text", Filepath: dir, Filename: "jwt.log"})

	j := JwtConf{}
	if err := j.ApplyDefaults(); err != nil {
		t.Fatal(err)
	}
	if len(j.Key) != 32 {
		t.Fatalf("应随机生成 32 位密钥，got %d 位", len(j.Key))
	}
	data, err := os.ReadFile(filepath.Join(dir, "jwt.log"))
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	if strings.Contains(log, j.Key) {
		t.Error("jwt 密钥值落日志了（拿到 key 即可伪造 token）")
	}
	if !strings.Contains(log, "jwt.key") {
		t.Errorf("应提示 jwt.key 未设置，日志=%q", log)
	}
}
