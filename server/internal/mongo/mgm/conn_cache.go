package mgm

import (
	"context"
	"mayfly-go/pkg/pool"
)

var (
	poolGroup = pool.NewPoolGroup[*MongoConn]()
)

// GetMongoConn 从缓存中获取mongo连接信息, 若缓存中不存在则会使用回调函数获取mongoInfo进行连接并缓存。
//
// 连接池按 (资源 code, 连接配置指纹) 组键：改名/改备注/改自定义属性不换指纹、不重建连接；
// 连接字段或凭证变化时指纹变化，新请求不会命中旧池，旧池由监听器按前缀回收。
func GetMongoConn(ctx context.Context, code, fingerprint string, getMongoInfo func() (*MongoInfo, error)) (*MongoConn, error) {
	p, err := poolGroup.GetCachePool(connPoolKey(code, fingerprint), func(context.Context) (*MongoConn, error) {
		// 若缓存中不存在，则从回调函数中获取MongoInfo
		mi, err := getMongoInfo()
		if err != nil {
			return nil, err
		}

		// 连接mongo
		return mi.Conn()
	})

	if err != nil {
		return nil, err
	}
	// 从连接池中获取一个可用的连接
	return p.Get(ctx)
}

// CloseResourceConns 回收该资源的全部连接池（含旧指纹池）
func CloseResourceConns(code string) int {
	if code == "" {
		return 0
	}
	return poolGroup.CloseByPrefix("mongo:" + code + ":")
}
