package dbi

import (
	"context"
	"database/sql"
	"strings"
	"sync"
)

var (
	backendsMu sync.RWMutex // 保护 backends 的并发访问
	backends   = make(map[DbType]DbBackend)

	// instanceIndex 实例 code 到连接 ID 的反向索引，避免 GetDbConnByInstanceCode 线性遍历所有连接池
	instanceIndexMu sync.RWMutex
	instanceIndex   = make(map[string][]string) // instanceCode → []connId
)

// DbBackend 数据库方言后端（工厂）
// 每个 DbType 注册一个 DbBackend，负责创建连接、提供方言、元数据等能力
//
// 工厂方法统一接收 *DbInfo（连接信息）：方言与元数据能力只依赖连接信息而非连接实例，
// 因此能在无真实连接的场景下（如纯 SQL 生成、单元测试）独立使用
type DbBackend interface {
	// GetSQLDb 根据数据库信息建立底层 *sql.DB 连接
	GetSQLDb(context.Context, *DbInfo) (*sql.DB, error)

	// GetDialect 获取数据库方言。方言内部需要执行 SQL 时通过 di.GetDb() 获取底层连接
	GetDialect(*DbInfo) Dialect

	// GetServerInfo 获取数据库服务器信息
	GetServerInfo(*DbInfo) ServerInfo

	// GetMetadataProvider 获取方言的 Schema 内省能力
	GetMetadataProvider(*DbInfo) MetadataProvider

	// GetCapabilities 返回方言的元数据能力声明
	GetCapabilities() MetadataCapabilities

	// CommitTargetTx 提交目标库写事务。
	// 默认实现直接 tx.Commit()；方言后端可覆写以处理驱动怪癖（如 mssql）
	CommitTargetTx(conn *DbConn, tx *sql.Tx) error
}

// RegisterBackend 注册数据库类型与后端
// 注意：仅支持在程序启动阶段（各方言包 init 中）调用，不支持运行期并发注册
func RegisterBackend(dt DbType, backend DbBackend) {
	if backend == nil {
		panic("dbi: register nil backend for db type: " + dt)
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()
	if _, exists := backends[dt]; exists {
		panic("dbi: duplicate backend registration for " + string(dt))
	}
	backends[dt] = backend
}

// GetBackend 根据数据库类型获取对应的 DbBackend
func GetBackend(dt DbType) DbBackend {
	backendsMu.RLock()
	defer backendsMu.RUnlock()
	return backends[dt]
}

// GetRegisteredDbTypes 返回当前已注册的所有数据库类型快照（含各方言的别名键，如mariadb/gauss）。
// 供完备性测试等场景枚举校验，返回副本，调用方修改不影响注册表
func GetRegisteredDbTypes() []DbType {
	backendsMu.RLock()
	defer backendsMu.RUnlock()

	dts := make([]DbType, 0, len(backends))
	for dt := range backends {
		dts = append(dts, dt)
	}
	return dts
}

// GetDialect 获取数据库方言，无需建立真实数据库连接。
// 构建最小化的 DbInfo 传入工厂方法，适用于纯 SQL 生成场景。
func GetDialect(dt DbType) Dialect {
	backend := GetBackend(dt)
	if backend == nil {
		return nil
	}
	di := &DbInfo{
		Type:    dt,
		Backend: backend,
	}
	return backend.GetDialect(di)
}

// ========== 实例索引管理（供 dbm 层调用）==========

// RegisterInstanceConn 注册实例ID到连接ID的映射（建池/连接建立时调用）。
//
// 同一 connId 重复注册只保留一份：连接池被回收后再次建连会重复注册，
// 不去重会让索引随重建次数无界增长（它是关池时的键清单，同一个键只应留一条）。
// 建池后每次取连接都会调用，已登记时走读锁快路径，避免热路径上抢全局写锁
func RegisterInstanceConn(instanceCode string, connId string) {
	if instanceCode == "" || connId == "" {
		return
	}
	instanceIndexMu.RLock()
	for _, id := range instanceIndex[instanceCode] {
		if id == connId {
			instanceIndexMu.RUnlock()
			return
		}
	}
	instanceIndexMu.RUnlock()

	instanceIndexMu.Lock()
	defer instanceIndexMu.Unlock()
	for _, id := range instanceIndex[instanceCode] {
		if id == connId {
			return
		}
	}
	instanceIndex[instanceCode] = append(instanceIndex[instanceCode], connId)
}

// ForgetInstanceConns 摘掉实例到连接的全部映射并返回被摘掉的 connId（调用方据此关池）。
//
// 必须先摘索引再关池：关闭前就把索引清干净，后续重建连接不会多扫指向已关池的记录
func ForgetInstanceConns(instanceCode string) []string {
	if instanceCode == "" {
		return nil
	}
	instanceIndexMu.Lock()
	connIds := make([]string, len(instanceIndex[instanceCode]))
	copy(connIds, instanceIndex[instanceCode])
	delete(instanceIndex, instanceCode)
	instanceIndexMu.Unlock()
	return connIds
}

// ForgetDbConns 摘掉某个库资源（t_db 行）名下的全部映射并返回被摘掉的 connId。
//
// 池键第四段是调用方实际打开的库位（`库` 或 `库/schema`），不能由 t_db.Database 反推：
// 那个字段是授权允许列表，「全部库」模式下为空串，反推得到的键与真实键无交集。
// 关池使用 DbConnIdPrefix 前缀匹配（见 dbm.CloseDb），本函数只负责同步收敛索引。
//
// 一个库配置的连接池可能挂在不同实例映射下（改挂实例后重建过连接），故扫全部实例而非只查一个
func ForgetDbConns(dbCode string) []string {
	if dbCode == "" {
		return nil
	}
	prefix := DbConnIdPrefix(dbCode)

	instanceIndexMu.Lock()
	defer instanceIndexMu.Unlock()

	var forgotten []string
	for iid, ids := range instanceIndex {
		kept := ids[:0]
		for _, id := range ids {
			if strings.HasPrefix(id, prefix) {
				forgotten = append(forgotten, id)
				continue
			}
			kept = append(kept, id)
		}
		if len(kept) == 0 {
			delete(instanceIndex, iid)
			continue
		}
		instanceIndex[iid] = kept
	}
	return forgotten
}

// GetConnIdsByInstance 获取实例 code 关联的所有连接ID
func GetConnIdsByInstance(instanceCode string) []string {
	instanceIndexMu.RLock()
	defer instanceIndexMu.RUnlock()
	cp := make([]string, len(instanceIndex[instanceCode]))
	copy(cp, instanceIndex[instanceCode])
	return cp
}

// ========== DefaultBackend：DbBackend 默认基类 ==========

// DefaultBackend DbBackend 默认基类，提供 GetCapabilities 与 CommitTargetTx 的通用默认实现。
// 各方言 Backend 嵌入此结构体后，仅需覆写差异方法（如特殊能力声明或事务提交怪癖）。
type DefaultBackend struct{}

// GetCapabilities 默认不声明任何能力。方言必须显式覆写，避免嵌入默认基类后“自动获得全部能力”。
func (b *DefaultBackend) GetCapabilities() MetadataCapabilities {
	return MetadataCapabilities{}
}

// CommitTargetTx 默认提交：直接 tx.Commit()。
// 方言后端若存在提交怪癖（如 mssql），覆写此方法处理。
func (b *DefaultBackend) CommitTargetTx(conn *DbConn, tx *sql.Tx) error {
	if tx == nil {
		return nil
	}
	return tx.Commit()
}
