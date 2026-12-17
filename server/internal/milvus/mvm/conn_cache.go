package mvm

import (
	"context"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
	"sync"
)

var (
	poolGroup = pool.NewPoolGroup[*MilvusConn]()

	// connIdsLock 保护 connIds：连接工厂在并发请求中执行，多实例同时建池会并发写 map
	connIdsLock sync.Mutex
	// 通过id记录连接名
	connIds = make(map[uint64][]string)
)

// addConnIdLocked 在已持有 connIdsLock 时登记实例 id 到连接名的映射，返回是否为新增项
func addConnIdLocked(milvusId uint64, connId string) bool {
	for _, id := range connIds[milvusId] {
		if id == connId {
			return false
		}
	}
	connIds[milvusId] = append(connIds[milvusId], connId)
	return true
}

// removeConnIdLocked 在已持有 connIdsLock 时摘除连接名，返回是否命中
func removeConnIdLocked(milvusId uint64, connId string) bool {
	ids := connIds[milvusId]
	remain := make([]string, 0, len(ids))
	removed := false
	for _, id := range ids {
		if id == connId {
			removed = true
			continue
		}
		remain = append(remain, id)
	}
	if !removed {
		return false
	}
	if len(remain) == 0 {
		delete(connIds, milvusId)
		return true
	}
	connIds[milvusId] = remain
	return true
}

// addConnId 记录实例 id 到连接名的映射，CloseAll 依赖该映射回收同一实例的全部库/账号连接
func addConnId(milvusId uint64, connId string) {
	connIdsLock.Lock()
	defer connIdsLock.Unlock()
	addConnIdLocked(milvusId, connId)
}

// removeConnId 摘除已关闭的连接名：不摘除会让 CloseAll 重复关闭已释放的池
func removeConnId(milvusId uint64, connId string) {
	connIdsLock.Lock()
	defer connIdsLock.Unlock()
	removeConnIdLocked(milvusId, connId)
}

// 从缓存中获取 milvus 连接信息，若缓存中不存在则会使用回调函数获取 milvusInfo 进行连接并缓存
func GetMilvusConn(ctx context.Context, milvusId uint64, db string, ac string, getMilvusInfo func() (*MilvusInfo, error)) (*MilvusConn, error) {
	connId := getConnId(milvusId, db, ac)

	// 登记与建池必须在同一临界区：否则 CloseAll 可能在登记完成前做完快照而漏关
	// 这个新建的池；CloseConn 摘链与关池同理。建池本身只构造池对象不拨号，临界区很短
	connIdsLock.Lock()
	added := addConnIdLocked(milvusId, connId)
	p, err := poolGroup.GetCachePool(connId, func(context.Context) (*MilvusConn, error) {
		// 若缓存中不存在，则从回调函数中获取 info
		mi, err := getMilvusInfo()
		if err != nil {
			return nil, err
		}
		// 连接 milvus
		return mi.Conn()
	})
	if err != nil {
		if added {
			removeConnIdLocked(milvusId, connId)
		}
		connIdsLock.Unlock()
		return nil, err
	}
	connIdsLock.Unlock()

	// 从连接池中获取一个可用的连接
	return p.Get(ctx)
}

// 关闭连接，并移除缓存连接
func CloseConn(id uint64, database string, ac string) {
	connId := getConnId(id, database, ac)

	// 摘链与关池同锁完成：先关再摘会让期间重建的同名新池被旧请求误关，
	// 先摘再关则会让 CloseAll 漏掉仍在关闭中的池
	connIdsLock.Lock()
	removeConnIdLocked(id, connId)
	err := poolGroup.Close(connId)
	connIdsLock.Unlock()

	if err != nil {
		logx.Errorf("close milvus connection failed: %v", err)
	}
}

func CloseAll(id uint64) {
	// 快照、摘链与逐项关池都在锁内完成，避免并发 GetMilvusConn 在快照之后登记的新池被漏关
	connIdsLock.Lock()
	ids := append([]string(nil), connIds[id]...)
	delete(connIds, id)
	for _, connId := range ids {
		if err := poolGroup.Close(connId); err != nil {
			logx.Errorf("close milvus connection failed: %v", err)
		}
	}
	connIdsLock.Unlock()
}
