package pool

import (
	"context"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"sync"
	"sync/atomic"
	"time"
)

// 缓存条目
//
// lastActive 是最后活跃时间的 UnixNano：每条 Get 命中都要更新它，用互斥锁
// 会让共享连接上的并发 Get 在热路径上串行化，故用原子读写。
//
// closed 是一次性关闭位：清理协程与整池关闭可能同时命同一条目（清理卡在探活上时池被关闭），
// 而 Conn.Close 不要求幂等（部分实现关闭后会把内部句柄置空，再关就空指针），
// 把「只关一次」收敛在条目上
type cacheEntry[T Conn] struct {
	conn       T // 连接
	lastActive atomic.Int64
	closed     atomic.Bool
}

func newCacheEntry[T Conn](conn T, now time.Time) *cacheEntry[T] {
	e := &cacheEntry[T]{conn: conn}
	e.lastActive.Store(now.UnixNano())
	return e
}

// touch 更新最后活跃时间（热路径，无锁）
func (e *cacheEntry[T]) touch() {
	e.lastActive.Store(time.Now().UnixNano())
}

// closeOnce 关闭条目持有的连接，重复调用直接返回 nil
func (e *cacheEntry[T]) closeOnce() error {
	if !e.closed.CompareAndSwap(false, true) {
		return nil
	}
	return e.conn.Close()
}

type CachePool[T Conn] struct {
	factory ConnFactory[T]                   // 创建连接的工厂方法
	cache   collx.SM[string, *cacheEntry[T]] // 使用字符串键的缓存
	config  PoolConfig[T]                    // 池配置
	closeCh chan struct{}
	closed  atomic.Bool
	// count 是 cache 的条目数，与 cache 的写点（Store/Delete/Clear）同步维护，
	// 供 Get 热路径判断是否已达上限：collx.SM 底层是 sync.Map，没有 O(1) 长度，
	// 取长度只能全量 Range，不能放进每条连接获取路径
	count atomic.Int64
	// createMu 串行化建连临界区。用容量 1 的 channel 而不是 sync.Mutex：
	// 排队等建连的调用方必须能被 ctx 取消，Mutex 会让一个挂死的拨号把同池全部请求堵在同一把锁上
	createMu chan struct{}
	// storeMu 把「判定未关闭 → 写入缓存」与「置关闭 → 取快照并清空」互斥起来，
	// 否则建连完成的瞬间碰上调 Close，会出现 Range 已经走过、连接又写进废弃缓存的漏网条目
	storeMu sync.Mutex
}

// connResult 一次建连的结果
type connResult[T Conn] struct {
	conn T
	err  error
}

var _ Pool[Conn] = (*CachePool[Conn])(nil)

func NewCachePool[T Conn](factory ConnFactory[T], opts ...Option[T]) *CachePool[T] {
	config := PoolConfig[T]{
		MaxConns:            1,
		IdleTimeout:         60 * time.Minute,
		WaitTimeout:         10 * time.Second,
		HealthCheckInterval: 3 * time.Minute,
	}
	for _, opt := range opts {
		opt(&config)
	}

	p := &CachePool[T]{
		factory:  factory,
		config:   config,
		closeCh:  make(chan struct{}),
		createMu: make(chan struct{}, 1),
	}

	gox.Go(func() {
		p.backgroundMaintenance()
	})

	return p
}

// Get 获取连接（命中则复用，未命中则创建）。返回的连接可被多方同时持有，
// 用到出错为止即可，没有归还这一步（本池不实现 Releaser）。
//
// ctx 贯穿「等建连权限 → 建连」全过程：被取消或超时即刻返回，让调用方（请求协程）脱身；
// 已在途的建连由 createConn 负责在迟到后关闭，不把泄漏换个地方继续存。
//
// 复用命中时不探活：给每次取连接加一次网络往返，对 SQL/Redis 这类高频路径代价过大。
// 代价是一条已死连接可能在一个 HealthCheckInterval 窗口内被递出去，所以调用方
// 必须把「用现有连接失败」当普通错误处理（重试会拿到健康检查剔除后重建的连接）。
//
// 本池按「单条共享连接」设计，MaxConns 应当保持 1：命中复用走 anyEntry（取遍历到的
// 第一条），多条时会长年偏向同一条、其余反被空闲回收；建连临界区又是容量 1 的
// channel，多条只会退化成串行拨号。真需要并发容量，先把这两处改成轮询 + 并发建连
func (p *CachePool[T]) Get(ctx context.Context, opts ...GetOption) (T, error) {
	var zero T

	if err := ctx.Err(); err != nil {
		return zero, err
	}

	options := defaultGetOptions // 默认更新 lastActive
	for _, apply := range opts {
		apply(&options)
	}

	// 已关闭的池不能从缓存里递出一条正被关闭的连接
	if p.closed.Load() {
		return zero, ErrPoolClosed
	}

	// 尝试查找可用连接
	if p.count.Load() >= int64(p.config.MaxConns) {
		if entry := p.anyEntry(); entry != nil {
			if options.updateLastActive {
				// 更新最后活跃时间
				entry.touch()
			}
			return entry.conn, nil
		}
		// 计数与条目来自两个非原子读点：回收刚摘掉条目时可能读到「计数满但缓存空」的瞬时空窗。
		// 继续走 createConn 由其在建连临界区内重查上限，不能把一次正常回收误报成无可用连接
	}

	if !options.newConn {
		return zero, ErrNoAvailableConn
	}

	return p.createConn(ctx, options.updateLastActive)
}

// createConn 串行建连，并保证等待与建连都可被 ctx 取消
func (p *CachePool[T]) createConn(ctx context.Context, updateLastActive bool) (T, error) {
	var zero T

	select {
	case p.createMu <- struct{}{}:
	case <-ctx.Done():
		return zero, ctx.Err()
	case <-p.closeCh:
		return zero, ErrPoolClosed
	}
	defer func() { <-p.createMu }()

	if p.closed.Load() {
		return zero, ErrPoolClosed
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}

	// 再次检查是否已创建（防止并发）：等锁期间可能已被其他协程填满
	if p.count.Load() >= int64(p.config.MaxConns) {
		if entry := p.anyEntry(); entry != nil {
			if updateLastActive {
				entry.touch()
			}
			return entry.conn, nil
		}
		return zero, ErrNoAvailableConn
	}

	done := make(chan connResult[T], 1)
	// 工厂 panic 必须转成建连失败返回，否则等待方只能挂到 ctx 超时
	gox.Go(func() {
		conn, err := p.factory(ctx)
		done <- connResult[T]{conn: conn, err: err}
	}, func(panicErr error) {
		done <- connResult[T]{err: panicErr}
	})

	select {
	case r := <-done:
		if r.err != nil {
			return zero, r.err
		}
		key := generateCacheKey()
		entry := newCacheEntry(r.conn, time.Now())

		p.storeMu.Lock()
		if p.closed.Load() {
			p.storeMu.Unlock()
			// 建连完成的同时池被关闭：这条连接已无人使用，必须回收，
			// 且不阻塞建连槽位（关闭可能很慢）
			p.closeDetached(r.conn, "discarded")
			return zero, ErrPoolClosed
		}
		// key 为随机 UUID，永不覆盖既有键，故入缓存即计数 +1
		p.cache.Store(key, entry)
		p.count.Add(1)
		p.storeMu.Unlock()
		return r.conn, nil
	case <-p.closeCh:
		// 建连期间池被关闭：迟到的连接不能再回到已废弃的池里
		p.reclaimLateConn(done)
		return zero, ErrPoolClosed
	case <-ctx.Done():
		p.reclaimLateConn(done)
		return zero, ctx.Err()
	}
}

// closeDetached 在独立协程里关闭一条已不属于池的连接（建连迟到 / 被关闭抢占）。
//
// 关闭走 BoundedClose 并记录失败：关闭动作不可取消，无界等待会让一条关不掉的
// 连接连同本协程永远留着；失败必须留痕，否则取消/抢占路径上的回收问题不可观测
func (p *CachePool[T]) closeDetached(conn T, reason string) {
	gox.Go(func() {
		if err := BoundedClose(conn.Close); err != nil {
			logx.Errorf("cache pool - close %s connection failed: %v", reason, err)
		}
	})
}

// reclaimLateConn 回收一次已被取消但仍在途的建连：
// 拨号不可主动取消，等它落地后立即关闭，否则取消只是把泄漏换个位置。
// 若工厂永远不返回，这里会留一个等待协程——比把调用方一起挂住可接受，
// 真正的兜底是工厂自身感知 ctx
func (p *CachePool[T]) reclaimLateConn(done <-chan connResult[T]) {
	gox.Go(func() {
		r, ok := <-done
		if ok && r.err == nil {
			p.closeDetached(r.conn, "late")
		}
	})
}

// anyEntry 返回缓存中任意一条连接（池满时复用），缓存为空时返回 nil。
// 用 Range 提前终止取单条，避免把 keys/Values 全量拷出后再随机取一个。
func (p *CachePool[T]) anyEntry() *cacheEntry[T] {
	var found *cacheEntry[T]
	p.cache.Range(func(_ string, entry *cacheEntry[T]) bool {
		found = entry
		return false
	})
	return found
}

// Close 关闭连接池。
//
// 先把池置为关闭并从缓存摘空（此后 Get 一律 ErrPoolClosed），再逐个关闭已取出的连接；
// 不等待在途使用者自然结束，它们会以连接被关闭的错误收尾
func (p *CachePool[T]) Close() {
	// CAS 而非「先查后置」：并发对同一池 Close 时，两个协程都能通过 Load 检查，
	// 第二个 close(closeCh) 会 panic（本协程无 recover，会带走整个进程）
	if !p.closed.CompareAndSwap(false, true) {
		return
	}

	close(p.closeCh)

	// 在 storeMu 内一次性取快照并清空：与 createConn 的写入互斥，
	// 保证不会出现「Range 已经走过、连接又写进废弃缓存」这样无人回收的条目
	p.storeMu.Lock()
	entries := make([]*cacheEntry[T], 0, p.count.Load())
	p.cache.Range(func(_ string, entry *cacheEntry[T]) bool {
		entries = append(entries, entry)
		return true
	})
	p.cache.Clear()
	p.count.Store(0)
	p.storeMu.Unlock()

	// 以下是 IO，放在锁外：一条卡住的连接不该把其他协程的收尾一起堵住
	for _, entry := range entries {
		if err := safeCloseFn(entry.closeOnce); err != nil {
			logx.Errorf("cache pool - closing connection error: %v", err)
		}
	}

	// 触发关闭回调
	if p.config.OnPoolClose != nil {
		if err := safeCloseFn(p.config.OnPoolClose); err != nil {
			logx.Errorf("cache pool - OnPoolClose error: %v", err)
		}
	}
}

// Stats 获取统计信息
func (p *CachePool[T]) Stats() PoolStats {
	return PoolStats{
		TotalConns: int32(p.count.Load()),
	}
}

// 后台维护协程
func (p *CachePool[T]) backgroundMaintenance() {
	ticker := time.NewTicker(p.config.HealthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			p.cleanupIdle()
		case <-p.closeCh:
			return
		}
	}
}

// cleanupIdle 清理ping失败或者闲置超时的连接
func (p *CachePool[T]) cleanupIdle() {
	// 池已被关闭（维护协程可能正卡在上一次探活里，关池后才会回到这里）：
	// 此时缓存已清空，继续清理只会干扰同 key 上按新配置重建的池
	if p.closed.Load() {
		return
	}

	p.cache.Range(func(key string, entry *cacheEntry[T]) bool {
		shouldClean := false

		// 检查是否设置了超时时间，且连接已超时
		if p.config.IdleTimeout > 0 {
			cutoff := time.Now().Add(-p.config.IdleTimeout).UnixNano()
			if entry.lastActive.Load() < cutoff {
				shouldClean = true
			}
		}

		// 检查连接健康状态
		if !shouldClean && !p.ping(entry.conn) {
			shouldClean = true
		}

		if shouldClean {
			logx.Infof("cache pool - cleaning up connection (timeout or ping failed), key: %s", key)
			p.closeConn(key, entry, false)
		}
		return true
	})
}

func (p *CachePool[T]) ping(conn T) bool {
	done := make(chan struct{})
	var result bool
	gox.Go(func() {
		err := conn.Ping()
		if err != nil {
			logx.Errorf("conn pool - ping failed: %s", err.Error())
		}
		result = err == nil
		close(done)
	}, func(panicErr error) {
		// Ping panic 同样按不可用处理，并立即唤醒等待方，不空等探活预算
		logx.Errorf("conn pool - ping panic: %v", panicErr)
		close(done)
	})
	timer := time.NewTimer(HealthCheckTimeout)
	defer timer.Stop()
	select {
	case <-done:
		return result
	case <-timer.C: // 超时认为不可用
		logx.Debugf("cache pool - ping timeout")
		return false
	}
}

func (p *CachePool[T]) closeConn(key string, entry *cacheEntry[T], force bool) bool {
	if !force {
		// 如果不是强制关闭且有连接关闭回调，则调用回调
		// 如果回调返回错误，则不关闭连接
		if onConnClose := p.config.OnConnClose; onConnClose != nil {
			if err := safeCloseFn(func() error { return onConnClose(entry.conn) }); err != nil {
				logx.Infof("cache pool - connection close callback returned error, skip closing connection:: %v", err)
				return false
			}
		}
	}

	err := safeCloseFn(entry.closeOnce)
	if err != nil {
		// Close 是「作废」语义：没关干净也绝不能再被取出来用。
		// 超时（ErrCloseTimeout）时关闭动作仍在后台收尾，继续留在缓存里
		// 只会把一条已失效的连接递给业务；关不干净的事实如实返回给调用方判断
		logx.Errorf("cache pool - closing connection error: %v", err)
	}
	// 用 LoadAndDelete 而非 Delete：只有确认条目真被本协程摘掉才回退计数，
	// 并发重复删同一 key 时不会把计数减成负数（负数会让上限判断恒假而无限建连）。
	// 摘除与计数在同一把 storeMu 下进行：Close 的「快照→清空→计数归零」也持这把锁，
	// 否则清理协程的 -1 可能落在 Store(0) 之后把计数打成负数
	p.storeMu.Lock()
	_, existed := p.cache.LoadAndDelete(key)
	if existed {
		p.count.Add(-1)
	}
	p.storeMu.Unlock()

	// 如果连接池组存在且当前缓存已空，则从组中移除该池。
	// 必须按实例身份核验（CloseIfMatch）：本协程可能属于一个已被关闭、同 key 已被新池取代的旧池，
	// 盲调 Close(key) 会把正在服务的新池关掉
	if p.closed.Load() {
		return err == nil
	}
	if group := p.config.Group; group != nil && p.config.GroupKey != "" && p.count.Load() == 0 {
		logx.Infof("cache pool - closing group pool, key: %s", p.config.GroupKey)
		group.CloseIfMatch(p.config.GroupKey, p)
	}

	return err == nil
}

// 生成缓存键
func generateCacheKey() string {
	return stringx.RandUUID()
}
