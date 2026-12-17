package pool

import (
	"context"
)

// Conn 连接接口
// 连接池的连接必须实现 Conn 接口
//
// 实现约定：Close 必须自身有界（或足够快）——它跑在池的回收路径上，
// 无界等待会拖住整池关闭（对端假死的 SDK 用 BoundedClose/GracefulClose 包一层）
type Conn interface {
	// Close 关闭连接
	Close() error

	// Ping 检查连接是否有效
	Ping() error
}

// ConnFactory 创建一条连接。
//
// ctx 来自连接的获取方（请求上下文），实现应尽量用它约束建连全过程（拨号、握手、建隧道）：
// 对端或链路半死时，忽略 ctx 的工厂会让等待方一直挂到内核 TCP 重传超时（分钟级）。
// 连接池保证调用方在 ctx 到期时拿回控制权并回收迟到连接，但工厂自身若无法贯穿 ctx
// （如第三方 SDK 不提供 ctx 入口），必须在工厂内部给出硬预算，否则会漏一个建连协程与一条连接
// （参考 rdm.pingWithBudget 的写法）。
type ConnFactory[T Conn] func(ctx context.Context) (T, error)

// Pool 连接池的共同契约：取连接、关池、观测。
//
// 取到的是可被多方同时持有的连接，使用方用完不需要也不能归还：
// 被缓存的对象（*sql.DB、redis.UniversalClient、ssh.Cli）自身就是并发安全的。
// 需要「借出后独占、用完归还」的形态请实现 Releaser，不要把归还塞进本接口。
//
// Close 不等待在途使用排空：共享连接被关闭时，正在用它的请求可能以连接错误结束，
// 调用方按普通错误处理（重试会拿到重建的连接）即可。
//
// Stats 的字段可用性由具体池决定：共享式池只填 TotalConns，
// IdleConns/ActiveConns/WaitCount 只有支持借还的池才报得出意义
type Pool[T Conn] interface {
	// Get 获取连接：命中则复用，未命中则按工厂创建；ctx 取消/超时会中止等待
	Get(ctx context.Context, opts ...GetOption) (T, error)
	// Close 关闭整池，回收所有连接
	Close()
	// Stats 连接数等观测指标
	Stats() PoolStats
}

// Releaser 可选能力位：只有「借出后需归还」的池才实现它（如 ChanPool）。
//
// 调用方用类型断言探测，而不是假设所有池都能归还：
//
//	if r, ok := p.(pool.Releaser[*DbConn]); ok {
//		defer r.Put(conn)
//	}
//
// 拿到未实现本接口的池却当独占资源用，是调用方的缺陷：连接应该一直用到出错为止，
// 而不是被归回一个不会接收它的池
type Releaser[T Conn] interface {
	// Put 归还一条自己不再使用的连接，使其可被后续使用者复用
	Put(T) error
}
