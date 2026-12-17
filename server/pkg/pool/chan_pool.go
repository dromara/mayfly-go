package pool

import (
	"context"
	"errors"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/anyx"
	"sync"
	"sync/atomic"
	"time"
)

// chanConn 封装连接及其元数据
type chanConn[T Conn] struct {
	conn       T
	lastActive time.Time   // 最后活跃时间
	valid      atomic.Bool // 连接是否有效
}

func newChanConn[T Conn](conn T, now time.Time) *chanConn[T] {
	w := &chanConn[T]{conn: conn, lastActive: now}
	w.valid.Store(true)
	return w
}

func (w *chanConn[T]) Ping() error {
	if !w.valid.Load() {
		return errors.New("connection marked invalid")
	}
	return w.conn.Ping()
}

func (w *chanConn[T]) Close() error {
	w.valid.Store(false)
	return w.conn.Close()
}

// ChanPool 借还式连接池：Get 借出一条连接归调用方独占，用完必须 Put 归还，
// 未归还的连接不会被下一个使用者拿到。因此它除了 Pool 还实现 Releaser；
// 用不到归还能力的调用方仍可按 Pool 接口持有它
type ChanPool[T Conn] struct {
	mu           sync.RWMutex
	factory      ConnFactory[T]
	idleConns    chan *chanConn[T]
	config       PoolConfig[T]
	currentConns int32
	activeConns  int32
	waitCount    int64
	closeChan    chan struct{} // 用于关闭健康检查 goroutine
	closed       bool          // 关闭状态标识
}

var (
	_ Pool[Conn]     = (*ChanPool[Conn])(nil)
	_ Releaser[Conn] = (*ChanPool[Conn])(nil)
)

// PoolStats 统计信息。
//
// IdleConns/ActiveConns/WaitCount 只在借还式池上有意义；
// 共享式池只填 TotalConns，其余字段保持零值
type PoolStats struct {
	TotalConns  int32 // 总连接数
	IdleConns   int32 // 空闲连接数
	ActiveConns int32 // 活跃连接数
	WaitCount   int64 // 等待连接次数
}

func NewChannelPool[T Conn](factory ConnFactory[T], opts ...Option[T]) *ChanPool[T] {
	// 1. 初始化配置（使用默认值 + Option 覆盖）
	config := PoolConfig[T]{
		MaxConns:            5,
		IdleTimeout:         60 * time.Minute,
		WaitTimeout:         10 * time.Second,
		HealthCheckInterval: 10 * time.Minute,
	}
	for _, opt := range opts {
		opt(&config)
	}

	// 2. 创建连接池
	p := &ChanPool[T]{
		factory:   factory,
		idleConns: make(chan *chanConn[T], config.MaxConns),
		config:    config,
		closeChan: make(chan struct{}),
	}

	// 3. 启动健康检查
	gox.Go(p.healthCheck)
	return p
}

// getResult 一次 Get 的结果（连接与创建错误二选一）
type getResult[T Conn] struct {
	conn T
	err  error
}

func (p *ChanPool[T]) Get(ctx context.Context, opts ...GetOption) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}

	options := defaultGetOptions // 默认更新 lastActive
	for _, apply := range opts {
		apply(&options)
	}

	// 结果通道带缓冲 1：生产协程总是恰好投递一次，即使调用方已经按 ctx 返回，
	// 迟到的结果也能被回收协程接走而不阻塞
	resCh := make(chan getResult[T], 1)
	gox.Go(func() {
		conn, err := p.get(ctx, options)
		resCh <- getResult[T]{conn: conn, err: err}
	}, func(panicErr error) {
		resCh <- getResult[T]{err: panicErr}
	})

	select {
	case <-ctx.Done():
		// 调用方已放弃：结果落地后若拿到了连接必须归还，否则无人再持有它
		gox.Go(func() {
			r := <-resCh
			if r.err == nil {
				p.discard(r.conn)
			}
		})
		return zero, ctx.Err()
	case r := <-resCh:
		if r.err != nil {
			return zero, r.err
		}
		// 成功返回后连接归调用方独占，生命周期由调用方的 Put 接管（Releaser 契约）。
		// 这里不能再挂 ctx.Done 自动归还：调用方通常会 defer cancel() 又 defer Put()，
		// 同一连接会被归还两次，在池里出现两份并被并发借出。
		return r.conn, nil
	}
}

// discard 归还一条调用方未使用的连接。池仍存活时 Put 负责回收或丢弃；
// 池已关闭时 Put 只关闭连接并把关闭错误交回，计数已由 recycle 回退，这里不能再扣
func (p *ChanPool[T]) discard(conn T) {
	if err := p.Put(conn); err != nil {
		logx.Errorf("Failed to return leaked connection: %v", err)
	}
}

func (p *ChanPool[T]) get(ctx context.Context, opts getOptions) (T, error) {
	var zero T
	// 检查连接池是否已关闭
	p.mu.RLock()
	if p.closed {
		p.mu.RUnlock()
		return zero, ErrPoolClosed
	}
	idleConns := p.idleConns
	p.mu.RUnlock()

	// 优先从 channel 获取空闲连接（无锁）
	select {
	case wrapper := <-idleConns:
		// 取到后复核关闭位：Close 置位并搬空队列的瞬间，本条连接仍可能被无锁接收抢到，
		// 关闭后的池不能再发出连接，这里就地回收并回退计数
		p.mu.RLock()
		closed := p.closed
		p.mu.RUnlock()
		if closed {
			p.closeWrapper(wrapper)
			atomic.AddInt32(&p.currentConns, -1)
			return zero, ErrPoolClosed
		}
		atomic.AddInt32(&p.activeConns, 1)
		if opts.updateLastActive {
			wrapper.lastActive = time.Now()
		}
		return wrapper.conn, nil
	default:
		if !opts.newConn {
			return zero, ErrNoAvailableConn
		}
		return p.createConn(ctx)
	}
}

func (p *ChanPool[T]) createConn(ctx context.Context) (T, error) {
	var zero T

	// 配置与关闭位都在读锁下取快照：Resize 与 Close 会并发改写它们
	p.mu.RLock()
	closed := p.closed
	maxConns := int32(p.config.MaxConns)
	waitTimeout := p.config.WaitTimeout
	p.mu.RUnlock()
	if closed {
		return zero, ErrPoolClosed
	}

	// 使用CAS保证原子性
	for {
		current := atomic.LoadInt32(&p.currentConns)
		if current >= maxConns {
			if waitTimeout > 0 {
				return p.waitForConn(ctx)
			}
			return zero, errors.New("connection pool exhausted")
		}

		if atomic.CompareAndSwapInt32(&p.currentConns, current, current+1) {
			break
		}
	}

	// 预占名额后的任一路径（关闭、建连失败或工厂 panic）都必须回退计数，
	// 否则一次 panic 会永久少一个可用名额，长期把池打满
	reserved := true
	defer func() {
		if reserved {
			atomic.AddInt32(&p.currentConns, -1)
		}
	}()

	// 预占名额后再判已关闭：先判后占之间池可能已被关掉，新连接没人回收
	p.mu.RLock()
	closed = p.closed
	p.mu.RUnlock()
	if closed {
		return zero, ErrPoolClosed
	}

	// 直接创建新连接
	conn, err := p.factory(ctx)
	if err != nil {
		return zero, err
	}

	// 建连期间池被关闭：新连接不能再交出去（否则池已摘除而调用方还拿着一条
	// 没人追踪的连接），当场关掉并回退预占名额
	p.mu.RLock()
	closed = p.closed
	p.mu.RUnlock()
	if closed {
		if closeErr := safeCloseFn(conn.Close); closeErr != nil {
			logx.Errorf("chan pool - close connection created during pool close error: %v", closeErr)
		}
		return zero, ErrPoolClosed
	}

	reserved = false
	atomic.AddInt32(&p.activeConns, 1)
	return conn, nil
}

// pingBounded 在探活预算内检查一条连接（Ping 无上界时不能直接放进等待循环）
func (p *ChanPool[T]) pingBounded(wrapper *chanConn[T]) bool {
	if !wrapper.valid.Load() {
		return false
	}
	done := make(chan bool, 1)
	gox.Go(func() {
		done <- wrapper.Ping() == nil
	}, func(panicErr error) {
		done <- false
	})
	timer := time.NewTimer(HealthCheckTimeout)
	defer timer.Stop()
	select {
	case ok := <-done:
		return ok
	case <-timer.C:
		return false
	}
}

// 新增等待连接方法
func (p *ChanPool[T]) waitForConn(ctx context.Context) (T, error) {
	var zero T
	timeout := time.NewTimer(p.config.WaitTimeout)
	defer timeout.Stop()
	// Resize 会替换空闲通道：没有元素入队时 select 不会自行醒来切换到新通道，
	// 保留短间隔轮询作为切换通道的兜底；关闭则直接由 closeChan 唤醒
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		p.mu.RLock()
		closed := p.closed
		idleConns := p.idleConns
		closeCh := p.closeChan
		p.mu.RUnlock()
		if closed {
			return zero, ErrPoolClosed
		}

		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-closeCh:
			return zero, ErrPoolClosed
		case wrapper := <-idleConns:
			p.mu.RLock()
			closed = p.closed
			p.mu.RUnlock()
			if closed {
				p.closeWrapper(wrapper)
				atomic.AddInt32(&p.currentConns, -1)
				return zero, ErrPoolClosed
			}
			if !p.pingBounded(wrapper) {
				p.closeWrapper(wrapper)
				atomic.AddInt32(&p.currentConns, -1)
				continue
			}
			// 探活期间池可能被关闭，交还前再确认一次，已关闭则就地回收
			p.mu.RLock()
			closed = p.closed
			p.mu.RUnlock()
			if closed {
				p.closeWrapper(wrapper)
				atomic.AddInt32(&p.currentConns, -1)
				return zero, ErrPoolClosed
			}
			atomic.AddInt32(&p.activeConns, 1)
			wrapper.lastActive = time.Now()
			return wrapper.conn, nil
		case <-timeout.C:
			atomic.AddInt64(&p.waitCount, 1)
			return zero, errors.New("connection pool wait timeout")
		case <-ticker.C:
			// 轮询兜底：Resize 后重新读取新的空闲通道
		}
	}
}

// Put 归还一条自己不再使用的连接（Releaser 能力位）。
//
// 对借还式池这是必须的一步：不归还会让连接一直被前一个使用者扣着，
// 直到被健康检查或空闲超时回收
func (p *ChanPool[T]) Put(conn T) error {
	if anyx.IsBlank(conn) {
		return nil
	}

	// 「谁持有这条连接」的决策必须在写锁内做：Close 在持锁期间置 closed 并排空空闲队列，
	// 而「先无锁查 closed、再发送」之间存在窗口——并发时连接会被塞进已经废弃的队列
	// 永久泄漏，若队列已被关闭则直接 send-on-closed panic
	discard, poolClosed := p.recycle(conn)
	if !discard {
		return nil
	}

	// Close 是 IO（要走协议报文、等对端响应），必须放到锁外做：一条卡住的连接不该把
	// 整池的 Get/Put 都挡在写锁上，而那正是慢连接最容易出现的时候
	if poolClosed {
		// 池已关闭，调用方是最后一个碰这条连接的人，把关闭结果如实交回去
		return safeCloseFn(conn.Close)
	}
	// 池还活着时的丢弃是正常的水位控制（超出 MaxConns、队列已满），不是调用方归还失败；
	// 这里的 Close 只是清理，它的错误不该被翻译成 Put 失败让调用方去重试
	if err := safeCloseFn(conn.Close); err != nil {
		logx.Errorf("chan pool - close discarded connection error: %v", err)
	}
	return nil
}

// recycle 在写锁内裁定一条归还连接的归宿：是否要丢弃（discard），以及池是否已关闭（poolClosed）。
//
// 这里只做决策与计数，不做任何 IO——连接的 Close 由调用方在锁外执行。
func (p *ChanPool[T]) recycle(conn T) (discard, poolClosed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		// 池已关闭：连接不会再回到池里，名额与活跃计数在此一并回退
		atomic.AddInt32(&p.currentConns, -1)
		atomic.AddInt32(&p.activeConns, -1)
		return true, true
	}

	now := time.Now()
	// 快速路径：队列有位置就直接回收
	select {
	case p.idleConns <- newChanConn(conn, now):
		atomic.AddInt32(&p.activeConns, -1)
		return false, false
	default:
	}

	// 队列已满：超出水位就直接丢弃，否则再试一次入队
	if atomic.LoadInt32(&p.currentConns) > int32(p.config.MaxConns) {
		atomic.AddInt32(&p.currentConns, -1)
	} else {
		select {
		case p.idleConns <- newChanConn(conn, now):
			atomic.AddInt32(&p.activeConns, -1)
			return false, false
		default:
			atomic.AddInt32(&p.currentConns, -1)
		}
	}
	atomic.AddInt32(&p.activeConns, -1)

	return true, false
}

// drainChan 非阻塞取走通道中的全部元素。
//
// 不能用「for len(ch) > 0 { <-ch }」：Get/waitForConn 从空闲通道取连接时并不持有池锁，
// 它们可能在 len 判定之后、<-ch 之前抢走最后一个元素，使持写锁的排空方永久阻塞在 <-ch 上，
// 整池随之死锁。非阻塞接收循环没有这个窗口：通道空了立即走 default
func drainChan[T any](ch chan T) []T {
	out := make([]T, 0, len(ch))
	for {
		select {
		case v := <-ch:
			out = append(out, v)
		default:
			return out
		}
	}
}

// closeWrapper 关闭一条包装连接并记录错误；连接实现可能 panic，safeCloseFn 统一转为 error
func (p *ChanPool[T]) closeWrapper(wrapper *chanConn[T]) {
	if err := safeCloseFn(wrapper.Close); err != nil {
		logx.Errorf("chan pool - close connection error: %v", err)
	}
}

// drainIdle 在写锁内取走当前全部空闲连接，取走后这些连接归调用方独占。
//
// 存在的理由：Ping 与 Close 都是网络 IO，绝不能持锁做——一轮健康检查要 Ping 全部空闲连接，
// 一个慢连接就能把整池的 Get/Put 挡在写锁上。因此采用「锁内排空 → 锁外体检 → 锁内回填」
func (p *ChanPool[T]) drainIdle() []*chanConn[T] {
	p.mu.Lock()
	defer p.mu.Unlock()

	// 池已关闭时空闲连接由 Close 负责回收，这里不能再抢
	if p.closed {
		return nil
	}
	return drainChan(p.idleConns)
}

// refillIdle 在写锁内把仍可用的连接放回空闲队列，返回必须丢弃的连接。
// 丢弃动作（Close 是 IO）留给调用方在锁外执行
func (p *ChanPool[T]) refillIdle(wrappers []*chanConn[T]) (discard []*chanConn[T]) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, wrapper := range wrappers {
		// 排空之后池被关闭了：连接不会再回池，交给调用方关掉并回退总数
		if p.closed {
			atomic.AddInt32(&p.currentConns, -1)
			discard = append(discard, wrapper)
			continue
		}
		select {
		case p.idleConns <- wrapper:
		default:
			discard = append(discard, wrapper)
			atomic.AddInt32(&p.currentConns, -1)
		}
	}
	return discard
}

func (p *ChanPool[T]) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true

	// 1. 停止健康检查
	close(p.closeChan)

	// 2. 临时转移空闲连接
	//
	// 这里不 close(p.idleConns)：没有任何消费端 range 该通道（healthCheck 靠 closeChan 退出），
	// 关闭它换不来任何语义，只会让并发中的 Put 撞上 send-on-closed；连接回收由上面的排空 +
	// 下面的逐个 Close 完成
	idle := drainChan(p.idleConns)

	p.mu.Unlock() // 提前释放锁，避免阻塞其他操作

	// 3. 关闭所有连接（无需持有锁），并逐条回退总数使关闭后的 Stats 归零
	for _, wrapper := range idle {
		p.closeWrapper(wrapper)
		atomic.AddInt32(&p.currentConns, -1)
	}

	// 4. 触发关闭回调
	if p.config.OnPoolClose != nil {
		if err := safeCloseFn(p.config.OnPoolClose); err != nil {
			logx.Errorf("chan pool - OnPoolClose error: %v", err)
		}
	}
}

func (p *ChanPool[T]) healthCheck() {
	ticker := time.NewTicker(p.config.HealthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			p.checkIdleConns()
		case <-p.closeChan:
			return
		}
	}
}

func (p *ChanPool[T]) checkIdleConns() {
	drained := p.drainIdle()
	if len(drained) == 0 {
		return
	}

	now := time.Now()
	keep := make([]*chanConn[T], 0, len(drained))
	for _, wrapper := range drained {
		// Ping 是网络往返，此处已不持锁；必须走有界探活，半死连接不能把健康检查协程永久卡住
		if now.Sub(wrapper.lastActive) > p.config.IdleTimeout || !p.pingBounded(wrapper) {
			p.closeWrapper(wrapper)
			atomic.AddInt32(&p.currentConns, -1)
			continue
		}
		keep = append(keep, wrapper)
	}

	for _, wrapper := range p.refillIdle(keep) {
		p.closeWrapper(wrapper)
	}
}

func (p *ChanPool[T]) Resize(newMaxConns int) {
	if newMaxConns <= 0 {
		logx.Warnf("ignore invalid pool resize capacity: %d", newMaxConns)
		return
	}

	// 排空旧通道、替换配置与新通道必须在同一写锁临界区内完成：
	// 若分成两次加锁，窗口期内的并发 Put 会把连接写入即将被丢弃的旧通道，
	// 这些连接既不在新通道中也不会被关闭，直接泄漏。
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	old := p.idleConns
	p.config.MaxConns = newMaxConns
	// 容量必须跟着变，否则扩容后 Put 永远填不满、缩容后也拦不住
	p.idleConns = make(chan *chanConn[T], newMaxConns)
	drained := drainChan(old)
	keep := drained
	if len(keep) > newMaxConns {
		keep = keep[:newMaxConns]
	}
	// 容量已按 keep 的长度留足，这里的发送不会阻塞，因此可以持锁做
	for _, wrapper := range keep {
		p.idleConns <- wrapper
	}
	p.mu.Unlock()

	// 超出新水位的部分关掉，Close 是 IO，放到锁外
	overflow := drained[len(keep):]
	for _, wrapper := range overflow {
		p.closeWrapper(wrapper)
	}
	if len(overflow) > 0 {
		atomic.AddInt32(&p.currentConns, -int32(len(overflow)))
	}
}

func (p *ChanPool[T]) CheckLeaks() []T {
	drained := p.drainIdle()

	now := time.Now()
	var leaks []T
	keep := make([]*chanConn[T], 0, len(drained))
	for _, wrapper := range drained {
		// 判定泄漏条件：长期未使用
		if now.Sub(wrapper.lastActive) > 10*p.config.IdleTimeout {
			leaks = append(leaks, wrapper.conn)
			p.closeWrapper(wrapper)
			atomic.AddInt32(&p.currentConns, -1)
			continue
		}
		keep = append(keep, wrapper)
	}

	for _, wrapper := range p.refillIdle(keep) {
		p.closeWrapper(wrapper)
	}
	return leaks
}

func (p *ChanPool[T]) Stats() PoolStats {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return PoolStats{
		TotalConns:  atomic.LoadInt32(&p.currentConns),
		IdleConns:   int32(len(p.idleConns)), // 直接读取通道长度
		ActiveConns: atomic.LoadInt32(&p.activeConns),
		WaitCount:   atomic.LoadInt64(&p.waitCount),
	}
}
