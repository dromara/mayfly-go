// Package dbm 数据库管理模块入口：统一汇聚各方言包，提供连接池化的DbConn获取。
//
// 方言扩展机制（对扩展开放、对修改关闭）：
//   - dbi为契约层，定义 DbBackend/Dialect/Metadata/MetadataProvider/ServerInfo/SQLGenerator/DumpTxnWrapper/Valuer 等接口与默认实现（Default*）；
//     application/domain 层仅依赖 dbi，不依赖任何具体方言包（依赖倒置）
//   - 各方言包（dbm/dialect/ 下，如 dialect/mysql、dialect/postgres）自包含：自己声明DbType键、init中dbi.RegisterBackend、
//     通过嵌入Default*覆写差异方法（Go方法集天然支持覆盖），方言内部差异不外溢
//
// 新增方言接入清单（以 newdb 为例，全部改动收敛在本目录内）：
//  1. 新建 dbm/dialect/newdb/ 包：
//     - backend.go:     实现 dbi.DbBackend（声明 DbTypeNewdb 键，init 中 dbi.RegisterBackend；编译期断言 var _ dbi.DbBackend = (*Backend)(nil)）
//     - column.go:      数据类型清单（每个类型必须Name唯一且三要素Name/DataType/TypeCategory齐全，漏TypeCategory则跨方言迁移无法映射）
//     - dialect.go:     嵌入 dbi.DefaultDialect，必须覆写 GetSQLParser（默认返回nil由调用处fail-fast），按需覆写 Quoter/GetDumpTxnWrapper/GetSQLSplitter
//     - metadata.go:    实现 dbi.ServerInfo + dbi.MetadataProvider 元数据查询
//     - sqlgen.go:      实现 dbi.SQLGenerator（DDL/Insert生成）
//     - backend.go init: 调用 dbi.RegisterTypeEngine 注册类型引擎（源类型+转换规则+降级策略）
//     - helper.go:      按需覆写 dbi.DumpTxnWrapper（如pg不输出BEGIN/COMMIT、mssql的identity_insert）
//     - ⚠️ GetCapabilities 必须显式声明实际支持的能力：DefaultBackend 默认零能力，
//     漏覆写会在能力校验中显式失败，不得依赖历史上的默认全能力；参照最相近方言声明后逐项确认
//  2. 在本文件 import 追加一行： _ "mayfly-go/internal/db/dbm/dialect/newdb"
//  3. 在 dbm/dialect_registry_test.go 的 expectedDbTypes 追加新键
//  4. 运行 go test ./internal/db/dbm/ -run TestDialectRegistryCompleteness 校验注册完备性
//  5. 前端方言层自注册（见 frontend/src/views/ops/db/dialect/index.ts）：新增 dbType 常量 + 一个 xxx_dialect.ts
//     （模块体内 registerDbDialect 自注册，图标/能力均由 getInfo()/getCapabilities() 自描述），无需改动任何聚合或枚举文件
//
// 新增元数据对象类型（视图/存储过程/序列等）：禁止往 MetadataProvider 必填接口加方法
// （会打断全部方言编译），按 dbi/metadata.go 头部的「可选能力接口」规约扩展
//
// 每个实现类型建议保留编译期断言（var _ dbi.Xxx = (*Xxx)(nil)），接口签名漂移在编译期暴露
package dbm

import (
	"context"

	// 方言插件聚合：新增方言在此追加一行 blank import（注册在各方言包 init 完成）
	_ "mayfly-go/internal/db/dbm/dialect/clickhouse"
	_ "mayfly-go/internal/db/dbm/dialect/dm"
	_ "mayfly-go/internal/db/dbm/dialect/mssql"
	_ "mayfly-go/internal/db/dbm/dialect/mysql"
	_ "mayfly-go/internal/db/dbm/dialect/oracle"
	_ "mayfly-go/internal/db/dbm/dialect/postgres"
	_ "mayfly-go/internal/db/dbm/dialect/sqlite"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
)

var (
	poolGroup = pool.NewPoolGroup[*dbi.DbConn]()
)

// GetDbConn 从连接池中获取连接信息（dbCode 为 t_db 资源 code，fingerprint 为连接配置指纹）
func GetDbConn(ctx context.Context, dbCode, fingerprint, database string, getDbInfo func() (*dbi.DbInfo, error)) (*dbi.DbConn, error) {
	connId := dbi.GetDbConnId(dbCode, fingerprint, database)
	if connId == "" {
		// 未落库 / 无稳定身份：不入池，直接建连（调用方负责 Close）
		dbInfo, err := getDbInfo()
		if err != nil {
			return nil, err
		}
		return Conn(ctx, dbInfo)
	}

	pool, err := poolGroup.GetCachePool(connId, func(ctx context.Context) (*dbi.DbConn, error) {
		// 若缓存中不存在，则从回调函数中获取DbInfo
		dbInfo, err := getDbInfo()
		if err != nil {
			return nil, err
		}
		logx.Debugf("dbm - conn create, connId: %s, dbInfo: %v", connId, dbInfo)
		// 连接数据库：用获取方的 ctx 约束拨号与建隧道，冷池拨号挂死时请求方能按超时脱身
		return Conn(ctx, dbInfo)
	}, pool.WithIdleTimeout[*dbi.DbConn](0))

	if err != nil {
		return nil, err
	}
	// 从连接池中获取一个可用的连接
	return pool.Get(ctx)
}

// 使用指定dbInfo信息进行连接
func Conn(ctx context.Context, di *dbi.DbInfo) (*dbi.DbConn, error) {
	dc, err := di.Conn(ctx, dbi.GetBackend(di.Type))
	if err != nil {
		return nil, err
	}
	// 注册实例 code 到连接 ID 的反向索引
	//
	// 索引是关池时唯一的键清单来源（见 CloseDb/CloseInstanceConns）：InstanceCode 缺失会让
	// 这条连接永远进不了索引，之后删库配置、删实例都关不到它，只能留到进程退出，
	// 所以必须留痕而不是静默忽略。
	//
	// 连接键为空说明它根本不会被连接池接管（未落库实例的临时直连，调用方负责 Close），
	// 那种形态无池可回收，不能报成缺口
	if di.InstanceCode == "" && dc.Id != "" {
		logx.Warnf("dbm - connection %s was created without an instance code and cannot be reclaimed by CloseDb/CloseInstanceConns", dc.Id)
	}
	dbi.RegisterInstanceConn(di.InstanceCode, dc.Id)
	return dc, nil
}

// 根据实例 code 获取连接（使用反向索引 O(1) 查找，避免线性遍历所有连接池）
func GetDbConnByInstanceCode(ctx context.Context, instanceCode string) *dbi.DbConn {
	connIds := dbi.GetConnIdsByInstance(instanceCode)
	for _, connId := range connIds {
		if p, ok := poolGroup.Get(connId); ok {
			conn, err := p.Get(ctx)
			if err != nil {
				continue
			}
			return conn
		}
	}
	return nil
}

// CloseDb 关闭某个库资源（t_db 行）下的全部连接池。
//
// 清单只能取自实例反向索引：池键第四段是调用方实际打开的库位，而 t_db.Database 是授权
// 允许列表（「全部库」模式下为空串），按它拼键会去关一个从不存在的库位，
// 真实池原封不动地留下来，只能等对端空闲超时（与 CloseInstanceConns 同一条约束）。
//
// 摘除与关池都必须无条件执行：索引先摘干净再关，避免关失败时留下指不到实体的死 connId
func CloseDb(dbCode string) {
	for _, connId := range dbi.ForgetDbConns(dbCode) {
		if err := poolGroup.Close(connId); err != nil {
			logx.Errorf("close db connection pool[%s] failed: %v", connId, err)
		}
	}
}

// CloseInstanceConns 关闭某实例下的全部连接池。
//
// 用于连接级配置（TLS 证书/档位）变更后强制重建。不能按 (dbCode, locator) 逐个 CloseDb：
// 池键是调用方传入的原始 locator（`库` 或 `库/schema`），枚举不全必然残留按旧配置建立的连接；
// 实例反向索引是唯一完整清单（GetConnIdsByInstance 返回副本，可安全启停）。
func CloseInstanceConns(instanceCode string) {
	if instanceCode == "" {
		return
	}
	// 注销索引与关池都必须无条件执行：
	//   1. 不能为了注销先 poolGroup.Get——缓存为空时会按**旧配置**同步拨号一次
	//      （正是要废弃的配置，可能把保存请求卡在拨号超时上）；
	//   2. 拨号失败也必须注销，否则实例索引里留下死 connId，越改越脏。
	connIds := dbi.ForgetInstanceConns(instanceCode)
	for _, connId := range connIds {
		if err := poolGroup.Close(connId); err != nil {
			logx.Errorf("close db instance connection pool[%s] failed: %v", connId, err)
		}
	}
}
