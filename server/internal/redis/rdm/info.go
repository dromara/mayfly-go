package rdm

import (
	"context"
	"fmt"
	machineapp "mayfly-go/internal/machine/application"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/netx"
	"net"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisMode string

const (
	StandaloneMode RedisMode = "standalone"
	ClusterMode    RedisMode = "cluster"
	SentinelMode   RedisMode = "sentinel"
)

type RedisInfo struct {
	Code string `json:"code"`

	Host              string    `json:"host"`
	Db                int       `json:"db"` // 库号
	Mode              RedisMode `json:"mode"`
	Username          string    `json:"-"`
	Password          string    `json:"-"`
	RedisNodePassword string    `json:"-"`

	Name                 string   `json:"-"`
	CodePath             []string `json:"codePath"`
	SshTunnelMachineCode string   `json:"-"`
	// Fingerprint 连接配置指纹：连接池键的一部分，修改名称/备注/自定义属性不改变指纹
	Fingerprint string `json:"-"`
}

func (re *RedisInfo) Conn() (*RedisConn, error) {
	redisMode := re.Mode
	if redisMode == StandaloneMode {
		return re.connStandalone()
	}
	if redisMode == ClusterMode {
		return re.connCluster()
	}
	if redisMode == SentinelMode {
		return re.connSentinel()
	}

	return nil, errorx.NewBiz("redis mode error")
}

// redisConnectTimeout 是建连阶段（TCP 拨号与首次探活）的预算
const redisConnectTimeout = 8 * time.Second

// pingWithBudget 在给定预算内探活；超时会关闭客户端（关闭会断开 socket，令阻塞的读立即返回）
//
// 不复用 pool.GracefulClose：那是关闭语义（强断后带回来的错误属于预期，应当吞掉），
// 而探活必须如实报告失败，否则会把连不上的实例当成可用连接缓存起来
func pingWithBudget(cli redis.UniversalClient, budget time.Duration) error {
	done := make(chan error, 1)
	gox.Go(func() {
		done <- cli.Ping(context.Background()).Err()
	}, func(panicErr error) {
		done <- panicErr
	})

	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		if closeErr := cli.Close(); closeErr != nil {
			logx.Warnf("close redis client after ping timeout failed: %v", closeErr)
		}
		return fmt.Errorf("redis ping timeout after %s", budget)
	}
}

func (re *RedisInfo) connStandalone() (*RedisConn, error) {
	redisOptions := &redis.Options{
		Addr:         re.Host,
		Username:     re.Username,
		Password:     re.Password, // no password set
		DB:           re.Db,       // use default DB
		DialTimeout:  redisConnectTimeout,
		ReadTimeout:  -1, // Disable timeouts, because SSH does not support deadlines.
		WriteTimeout: -1,
		PoolSize:     2, // 连接池大小
		MaxIdleConns: 1,
	}
	if re.SshTunnelMachineCode != "" {
		redisOptions.Dialer = getRedisDialer(re.SshTunnelMachineCode)
	}

	cli := redis.NewClient(redisOptions)
	if e := pingWithBudget(cli, redisConnectTimeout); e != nil {
		cli.Close()
		return nil, errorx.NewBizf("redis standalone connection failed: %s", e.Error())
	}

	logx.Infof("redis standalone connection: %s/%d", re.Host, re.Db)

	rc := &RedisConn{Id: connPoolKey(re.Code, re.Fingerprint, re.Db), Info: re}
	rc.Cli = cli
	return rc, nil
}

func (re *RedisInfo) connCluster() (*RedisConn, error) {
	redisClusterOptions := &redis.ClusterOptions{
		Addrs:        strings.Split(re.Host, ","),
		Username:     re.Username,
		Password:     re.Password,
		DialTimeout:  redisConnectTimeout,
		PoolSize:     2, // 连接池大小
		MaxIdleConns: 1,
	}
	if re.SshTunnelMachineCode != "" {
		redisClusterOptions.Dialer = getRedisDialer(re.SshTunnelMachineCode)
	}
	cli := redis.NewClusterClient(redisClusterOptions)
	// 测试连接
	if e := pingWithBudget(cli, redisConnectTimeout); e != nil {
		cli.Close()
		return nil, errorx.NewBizf("redis cluster connection failed: %s", e.Error())
	}

	logx.Infof("redis cluster connection: %s/%d", re.Host, re.Db)

	rc := &RedisConn{Id: connPoolKey(re.Code, re.Fingerprint, re.Db), Info: re}
	rc.ClusterCli = cli
	return rc, nil
}

func (re *RedisInfo) connSentinel() (*RedisConn, error) {
	// sentinel模式host为 masterName=host:port,host:port
	masterNameAndHosts := strings.Split(re.Host, "=")
	sentinelOptions := &redis.FailoverOptions{
		MasterName:       masterNameAndHosts[0],
		SentinelAddrs:    strings.Split(masterNameAndHosts[1], ","),
		Username:         re.Username,
		Password:         re.RedisNodePassword, // no password set
		SentinelUsername: re.Username,
		SentinelPassword: re.Password, // 哨兵节点密码
		DB:               re.Db,       // use default DB
		DialTimeout:      redisConnectTimeout,
		ReadTimeout:      -1, // Disable timeouts, because SSH does not support deadlines.
		WriteTimeout:     -1,
		PoolSize:         2, // 连接池大小
		MaxIdleConns:     1,
	}
	if re.SshTunnelMachineCode != "" {
		sentinelOptions.Dialer = getRedisDialer(re.SshTunnelMachineCode)
	}
	cli := redis.NewFailoverClient(sentinelOptions)

	if e := pingWithBudget(cli, redisConnectTimeout); e != nil {
		cli.Close()
		return nil, errorx.NewBizf("redis sentinel connection failed: %s", e.Error())
	}

	logx.Infof("redis sentinel connection: %s/%d", re.Host, re.Db)

	rc := &RedisConn{Id: connPoolKey(re.Code, re.Fingerprint, re.Db), Info: re}
	rc.Cli = cli
	return rc, nil
}

func getRedisDialer(machineCode string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		sshTunnel, err := machineapp.GetMachineApp().GetSshTunnelMachineByCode(ctx, machineCode)
		if err != nil {
			return nil, err
		}

		if sshConn, err := sshTunnel.GetDialConn(network, addr); err == nil {
			// 将ssh conn包装，否则redis内部设置超时会报错,ssh conn不支持设置超时会返回错误: ssh: tcpChan: deadline not supported
			return &netx.WrapSshConn{Conn: sshConn}, nil
		} else {
			return nil, err
		}
	}
}

// connPoolKey 连接池键：redis:<code>:<fingerprint>:<db>。
// 以资源 code 与连接配置指纹组键：改名/改备注/改自定义属性不换指纹，不重建连接；
// 连接字段或凭证变化时指纹变化，新请求不会命中旧池。
func connPoolKey(code, fingerprint string, db int) string {
	if code == "" {
		return ""
	}
	return fmt.Sprintf("redis:%s:%s:%d", code, fingerprint, db)
}
