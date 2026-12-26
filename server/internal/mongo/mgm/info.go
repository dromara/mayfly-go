package mgm

import (
	"context"
	"fmt"
	"mayfly-go/internal/mongo/config"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/netx"
	"net"
	"net/url"
	"strings"
	"time"

	machineapp "mayfly-go/internal/machine/application"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type MongoInfo struct {
	// Code 实例编码：对象策略作用域按它精确/路径匹配
	Code string `json:"code"`
	Name string `json:"name"`

	// Uri 脱敏连接串（不含 userinfo 账号口令），凭证由 Username/Password 单独承载
	Uri      string `json:"-"`
	Username string `json:"-"`
	Password string `json:"-"`

	CodePath             []string `json:"codePath"`
	SshTunnelMachineCode string   `json:"-"` // ssh隧道机器code
	// Fingerprint 连接配置指纹：连接池键的一部分，修改名称/备注/自定义属性不改变指纹
	Fingerprint string `json:"-"`
}

func (mi *MongoInfo) Conn() (*MongoConn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	mongoOptions := options.Client().ApplyURI(buildConnUri(mi.Uri, mi.Username, mi.Password))
	// URI 里显式给了 maxPoolSize 时以 URI 为准：连接串是使用者对连接的调优入口，
	// 平台配置只是默认值，不能反过来覆盖掉显式设置。
	//
	// 默认值不能再是旧的 1：driver 会为每个并发操作检出一条连接，上限 1 等于把
	// 同一实例上的所有操作串行（多个 tab、多个用户都在排队）。
	if mongoOptions.MaxPoolSize == nil {
		mongoOptions.SetMaxPoolSize(uint64(config.GetMongo(ctx).PoolSize))
	}
	// 启用ssh隧道则连接隧道机器（以机器 code 为身份，池键含连接配置指纹）
	if mi.SshTunnelMachineCode != "" {
		mongoOptions.SetDialer(&MongoSshDialer{machineCode: mi.SshTunnelMachineCode})
	}

	client, err := mongo.Connect(mongoOptions)
	if err != nil {
		return nil, err
	}
	if err = client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(ctx)
		return nil, err
	}

	logx.Infof("连接mongo: %s", MaskUri(mi.Uri))

	return &MongoConn{Code: mi.Code, Info: mi, Cli: client}, nil
}

// buildConnUri 将账号口令按 URI 规范拼回脱敏连接串（用户名/密码做百分号转义）。
//
// 连接串里其余部分（路径库名、query 参数顺序与取值）原样保留，认证库与 replicaSet 等语义不变。
func buildConnUri(uri, username, password string) string {
	if username == "" && password == "" {
		return uri
	}
	schemeIdx := strings.Index(uri, "://")
	if schemeIdx < 0 {
		return uri
	}
	rest := uri[schemeIdx+3:]
	// 防御：去掉残留的 userinfo，避免重复拼接
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		rest = rest[at+1:]
	}
	var userInfo string
	if password == "" {
		userInfo = url.User(username).String()
	} else {
		userInfo = url.UserPassword(username, password).String()
	}
	return uri[:schemeIdx+3] + userInfo + "@" + rest
}

type MongoSshDialer struct {
	machineCode string
}

func (sd *MongoSshDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	stm, err := machineapp.GetMachineApp().GetSshTunnelMachineByCode(ctx, sd.machineCode)
	if err != nil {
		return nil, err
	}
	if sshConn, err := stm.GetDialConn(network, address); err == nil {
		// 将ssh conn包装，否则内部部设置超时会报错,ssh conn不支持设置超时会返回错误: ssh: tcpChan: deadline not supported
		return &netx.WrapSshConn{Conn: sshConn}, nil
	} else {
		return nil, err
	}
}

// connPoolKey 连接池键：mongo:<code>:<fingerprint>
func connPoolKey(code, fingerprint string) string {
	if code == "" {
		return ""
	}
	return fmt.Sprintf("mongo:%s:%s", code, fingerprint)
}
