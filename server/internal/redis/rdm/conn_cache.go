package rdm

import (
	"context"
	"mayfly-go/pkg/pool"
)

var (
	poolGroup = pool.NewPoolGroup[*RedisConn]()
)

// GetRedisConn 从缓存中获取 redis 连接信息，若缓存中不存在则使用回调获取 redisInfo 建连并缓存。
// 池键为 redis:<code>:<fingerprint>:<db>。
func GetRedisConn(ctx context.Context, code, fingerprint string, db int, getRedisInfo func() (*RedisInfo, error)) (*RedisConn, error) {
	p, err := poolGroup.GetCachePool(connPoolKey(code, fingerprint, db), func(context.Context) (*RedisConn, error) {
		// 不用 ctx：三种模式都走 go-redis 的同步建连入口，探活的硬预算由 pingWithBudget 兜
		// 若缓存中不存在，则从回调函数中获取RedisInfo
		ri, err := getRedisInfo()
		if err != nil {
			return nil, err
		}
		// 连接数据库
		return ri.Conn()
	})

	if err != nil {
		return nil, err
	}

	// 从连接池中获取一个可用的连接
	return p.Get(ctx)
}

// CloseResourceConns 回收资源全部指纹与库位对应的连接池（配置变更/删除后调用）
func CloseResourceConns(code string) int {
	if code == "" {
		return 0
	}
	return poolGroup.CloseByPrefix("redis:" + code + ":")
}
