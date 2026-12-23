package mvm

import (
	"context"
	"fmt"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
	"strings"
)

var (
	poolGroup = pool.NewPoolGroup[*MilvusConn]()
)

// GetMilvusConn 从缓存中获取 milvus 连接信息，若缓存中不存在则会使用回调函数获取 milvusInfo 进行连接并缓存。
//
// 连接池按 (资源 code, 连接配置指纹, 目标库) 组键：改名/改备注/改自定义属性不换指纹、不重建连接；
// 连接字段或凭证变化时指纹变化，新请求不会命中旧池，旧池由监听器按前缀回收。
func GetMilvusConn(ctx context.Context, code, db, fingerprint string, getMilvusInfo func() (*MilvusInfo, error)) (*MilvusConn, error) {
	p, err := poolGroup.GetCachePool(connPoolKey(code, fingerprint, db), func(context.Context) (*MilvusConn, error) {
		// 若缓存中不存在，则从回调函数中获取 info
		mi, err := getMilvusInfo()
		if err != nil {
			return nil, err
		}
		// 连接 milvus
		return mi.Conn()
	})
	if err != nil {
		return nil, err
	}

	// 从连接池中获取一个可用的连接
	return p.Get(ctx)
}

// CloseDatabaseConns 回收指定资源、指定数据库的全部连接池（含各配置指纹），返回关闭数量。
// 用于删除数据库后清理该库的缓存连接，避免池残留。
func CloseDatabaseConns(code, db string) int {
	if code == "" || db == "" {
		return 0
	}
	prefix := "milvus:" + code + ":"
	suffix := ":" + db
	closed := 0
	for _, key := range poolGroup.Keys() {
		if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, suffix) {
			continue
		}
		if err := poolGroup.Close(key); err != nil {
			logx.Errorf("close milvus connection failed: %v", err)
			continue
		}
		closed++
	}
	return closed
}

// CloseResourceConns 回收该资源的全部连接池（含旧指纹池与各库连接）
func CloseResourceConns(code string) int {
	if code == "" {
		return 0
	}
	return poolGroup.CloseByPrefix("milvus:" + code + ":")
}

// connPoolKey 连接池键：milvus:<code>:<fingerprint>:<db>
func connPoolKey(code, fingerprint, db string) string {
	if code == "" {
		return ""
	}
	return fmt.Sprintf("milvus:%s:%s:%s", code, fingerprint, db)
}
