package pool

import (
	"errors"
	"fmt"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/collx"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

// errPoolClosedDuringCreate 表示建池期间该 key 被 Close：新池已当场作废，调用方应重来一次
var errPoolClosedDuringCreate = errors.New("pool was closed while creating")

type PoolGroup[T Conn] struct {
	poolGroup   collx.SM[string, Pool[T]]
	createGroup singleflight.Group
	closingWg   sync.WaitGroup
	closingMu   sync.Mutex

	// genMu 保护 closeGen，并与「建池落地」互斥：建池工厂可能耗时数秒（拨号/建隧道），
	// 期间一次 Close 若只做 LoadAndDelete 会扑空，工厂返回后新池写进注册表就成了
	// 无人回收的孤儿（删实例/改配置的回收静默失效）。用关闭代际识别这种交错
	genMu    sync.Mutex
	closeGen map[string]uint64

	// closeTimeouts 累计关闭超时次数：每次超时意味着一个关闭协程与它持有的连接没能回收，
	// 只靠翻日志难以发现持续泄漏，这里留一个可直接取的观测面
	closeTimeouts atomic.Int64
}

// CloseTimeout 是等待池关闭的上限：超过则认为该池的关闭卡在链路/对端上。
//
// 超时只影响回收者的观察，不影响隔离：池已被置关闭并从注册表摘除，不会再发出新连接；
// 关不完的是那条挂住的关闭协程及其持有的连接，累计次数由 CloseTimeoutCount 暴露
var CloseTimeout = 10 * time.Second

// CloseTimeoutCount 返回池关闭超时的累计次数
func (pg *PoolGroup[T]) CloseTimeoutCount() int64 {
	return pg.closeTimeouts.Load()
}

func NewPoolGroup[T Conn]() *PoolGroup[T] {
	return &PoolGroup[T]{
		createGroup: singleflight.Group{},
		closeGen:    make(map[string]uint64),
	}
}

// GetOrCreate 按 key 取得或创建连接池。池配置由 poolFactory 自己携带。
//
// 建池与按 key 关闭可能交错：工厂耗时期间该 key 被 Close，建好的新池不能写进注册表
// （否则成了无人回收的孤儿池），而是当场作废并重来——重来后拿到的是关闭之后新建的池
func (pg *PoolGroup[T]) GetOrCreate(key string, poolFactory func() Pool[T]) (Pool[T], error) {
	if p, ok := pg.poolGroup.Load(key); ok {
		return p, nil
	}

	for {
		// 与 Close 在同一把锁下取「代际快照」，作为本次建池是否有效的判据
		pg.genMu.Lock()
		gen := pg.closeGen[key]
		if p, ok := pg.poolGroup.Load(key); ok {
			pg.genMu.Unlock()
			return p, nil
		}
		pg.genMu.Unlock()

		v, err, _ := pg.createGroup.Do(key, func() (any, error) {
			// 再次检查，避免在等待期间其他 goroutine 已创建
			pg.genMu.Lock()
			if p, ok := pg.poolGroup.Load(key); ok {
				pg.genMu.Unlock()
				return p, nil
			}
			pg.genMu.Unlock()

			logx.Infof("pool group - create pool, key: %s", key)
			p := poolFactory()

			pg.genMu.Lock()
			if pg.closeGen[key] != gen {
				pg.genMu.Unlock()
				// 建池期间该 key 已被关闭：这个池属于已作废的配置，当场异步回收
				pg.asyncClose(p, key)
				return nil, errPoolClosedDuringCreate
			}
			// 幂等投递：同一代际下若已有池落地（重试/并发路径），不能再 Store 覆盖，
			// 否则旧池会成为无人回收的孤儿池
			if existing, ok := pg.poolGroup.Load(key); ok {
				pg.genMu.Unlock()
				pg.asyncClose(p, key)
				return existing, nil
			}
			pg.poolGroup.Store(key, p)
			pg.genMu.Unlock()

			return p, nil
		})

		if err != nil {
			if errors.Is(err, errPoolClosedDuringCreate) {
				continue
			}
			return nil, err
		}

		return v.(Pool[T]), nil
	}
}

// withGroupOpts 复制调用方的选项并追加组归属信息。
//
// 必须复制后再追加：可变参数透传的是调用方切片的底层数组，直接 append 会在其
// 容量有富余时越界写入预留位置，导致同一个 opts 复用于多个池时后一个池拿到前一个池的组归属
func withGroupOpts[T Conn](pg *PoolGroup[T], key string, opts []Option[T]) []Option[T] {
	out := make([]Option[T], 0, len(opts)+2)
	out = append(out, opts...)
	return append(out, WithGroup[T](pg), WithGroupKey[T](key))
}

// GetChanPool 获取或创建 ChannelPool 类型连接池
// key: 连接池标识
// factory: 连接创建函数
// opts: 配置项
func (pg *PoolGroup[T]) GetChanPool(key string, factory ConnFactory[T], opts ...Option[T]) (Pool[T], error) {
	return pg.GetOrCreate(key, func() Pool[T] {
		return NewChannelPool(factory, withGroupOpts(pg, key, opts)...)
	})
}

// GetCachePool 获取或创建 CachePool 类型连接池
// key: 连接池标识
// factory: 连接创建函数
// opts: 配置项
func (pg *PoolGroup[T]) GetCachePool(key string, factory ConnFactory[T], opts ...Option[T]) (Pool[T], error) {
	return pg.GetOrCreate(key, func() Pool[T] {
		return NewCachePool(factory, withGroupOpts(pg, key, opts)...)
	})
}

// Get 获取指定 key 的连接池
func (pg *PoolGroup[T]) Get(key string) (Pool[T], bool) {
	return pg.poolGroup.Load(key)
}

// asyncClose 异步关闭一个池，超过 CloseTimeout 则只记录超时与计数。
//
// 内外两层协程都用 gox.Go 起：Close 会调用户提供的 Conn.Close/OnPoolClose，
// 裸 goroutine 里的 panic 会带走整个进程；内层 panic 也必须关掉 done，
// 否则外层要空等满超时才能收尾
func (pg *PoolGroup[T]) asyncClose(pool Pool[T], key string) {
	pg.closingMu.Lock()
	pg.closingWg.Add(1)
	pg.closingMu.Unlock()

	gox.Go(func() {
		defer func() {
			pg.closingMu.Lock()
			pg.closingWg.Done()
			pg.closingMu.Unlock()
		}()

		// 设置超时检测
		done := make(chan struct{})
		var panicked atomic.Bool
		gox.Go(func() {
			pool.Close()
			close(done)
		}, func(err error) {
			panicked.Store(true)
			close(done)
			logx.Errorf("pool group - pool close panic, key: %s: %v", key, err)
		})

		// 等待关闭完成或超时
		timer := time.NewTimer(CloseTimeout)
		defer timer.Stop()
		select {
		case <-done:
			if panicked.Load() {
				return
			}
			logx.Infof("pool group - pool closed successfully, key: %s", key)
		case <-timer.C:
			pg.closeTimeouts.Add(1)
			// 此处刻意不打印全量 goroutine 堆栈：runtime.Stack(buf, true) 会 stopTheWorld，
			// 而关闭超时通常正是链路/锁把一堆请求同时挂住的时候——诊断动作本身会成为第二次故障，
			// 且固定缓冲在堆栈多时会被截断到看不见元凶。这里只给不阻塞的事实，
			// 完整堆栈由运维按提示从 pprof 取（按需、不停世界）
			logx.Errorf("pool group - pool close timeout after %v, key: %s, goroutines: %d, total close timeouts: %d; "+
				"the pool and its connections are still held by the hung close (leaked until it returns); full stacks: http://127.0.0.1:6060/debug/pprof/goroutine?debug=2",
				CloseTimeout, key, runtime.NumGoroutine(), pg.closeTimeouts.Load())
		}
	})
}

func (pg *PoolGroup[T]) Close(key string) error {
	// 递增关闭代际、摘注册表与 Forget 正在创建的单飞都在同一把锁内：
	// 若等解锁后再 Forget，可能把解锁后刚开始的新一代建池误忘，导致两个单飞同时建池
	pg.genMu.Lock()
	pg.closeGen[key]++
	p, ok := pg.poolGroup.LoadAndDelete(key)
	pg.createGroup.Forget(key)
	pg.genMu.Unlock()

	if !ok {
		return nil
	}
	// LoadAndDelete 保证同一个池只有一个调用方能拿到它去关闭：
	// 两步（Load+Delete）的并发 Close 会让同一个池被关两次，对 CachePool 即 close(closeCh) 重复执行而 panic
	logx.Infof("pool group - closing pool, key: %s", key)
	pg.asyncClose(p, key)
	return nil
}

// CloseIfMatch 仅当 key 当前仍指向 p 时才关闭它，返回是否真的发起了关闭。
//
// 供池自己的空闲回收协程使用（缓存空了就向组登记回收）。必须校验身份：
// 旧池的尾随回收（如健康检查正卡在探活上，期间旧池已被关、同 key 已建新池）
// 若不验身份直接调 Close(key)，会把正在服务的新池关掉
//
// 要求池实现是指针类型（当前所有实现都是），接口值比较才会按指针身份生效
func (pg *PoolGroup[T]) CloseIfMatch(key string, p Pool[T]) bool {
	if key == "" || p == nil {
		return false
	}
	pg.genMu.Lock()
	cur, ok := pg.poolGroup.Load(key)
	if !ok || cur != p {
		pg.genMu.Unlock()
		return false
	}
	pg.closeGen[key]++
	pg.poolGroup.LoadAndDelete(key)
	pg.createGroup.Forget(key)
	pg.genMu.Unlock()

	logx.Infof("pool group - closing pool, key: %s", key)
	pg.asyncClose(p, key)
	return true
}

// CloseByPrefix 关闭所有以 prefix 开头的连接池，返回实际发起关闭的数量。
//
// 池键按「资源身份 + 连接配置指纹」组织时（如 resource:<type>:<code>:<fingerprint>），
// 配置变更后旧指纹对应的池已无法从新快照推出；按前缀回收可一次性释放该资源的全部旧池，
// 旧池即使关闭失败也不会被新请求命中（新请求使用新指纹键）。
func (pg *PoolGroup[T]) CloseByPrefix(prefix string) int {
	if prefix == "" {
		return 0
	}
	keys := make([]string, 0)
	pg.poolGroup.Range(func(k string, _ Pool[T]) bool {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
		return true
	})
	for _, k := range keys {
		_ = pg.Close(k)
	}
	return len(keys)
}

// Keys 返回当前已注册的池键快照（只读遍历，供按业务维度定位池，如按机器 code 回收隧道池）
func (pg *PoolGroup[T]) Keys() []string {
	keys := make([]string, 0)
	pg.poolGroup.Range(func(k string, _ Pool[T]) bool {
		keys = append(keys, k)
		return true
	})
	return keys
}

func (pg *PoolGroup[T]) CloseAll() {
	// 先收集所有 key，再逐个走 Close(key)，确保与 Close 行为一致：
	// 不仅关闭池，还要从注册表中摘除，避免关闭后 GetOrCreate 命中已关闭的死池
	keys := make([]string, 0)
	pg.poolGroup.Range(func(k string, _ Pool[T]) bool {
		keys = append(keys, k)
		return true
	})
	for _, k := range keys {
		_ = pg.Close(k)
	}
}

// WaitForClose 等待所有已发起的异步关闭结束。
//
// 仅供测试/停机后的收尾观察：它与 Close 并发使用时属于 sync.WaitGroup 的误用
// （Add 与 Wait 同时进行会 panic），生产代码不要在关闭途中调用
func (pg *PoolGroup[T]) WaitForClose(timeout time.Duration) error {
	// 创建一个新的通道用于通知等待完成
	done := make(chan struct{})

	// 启动一个 goroutine 来等待所有关闭操作完成
	gox.Go(func() {
		pg.closingWg.Wait()
		close(done)
	})

	// 等待完成或超时
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		// 在超时时打印当前状态
		remainingPools := len(pg.poolGroup.Values())
		logx.Errorf("pool group - close timeout, remaining pools: %d", remainingPools)
		return fmt.Errorf("wait for pool group close timeout after %v", timeout)
	}
}

func (pg *PoolGroup[T]) AllPool() []Pool[T] {
	return pg.poolGroup.Values()
}
