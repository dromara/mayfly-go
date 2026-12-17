package pool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// isClosed 读取关闭状态（closed 由互斥锁保护，测试需要无竞争地观察）
func (c *mockConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// waitUntil 轮询等待条件成立，用于观察「稍后才会发生」的收尾动作
func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s（等待 %v 仍未满足）", msg, timeout)
}

// TestCachePoolGetCancelledWhileCreating 建连挂住时，Get 必须按 ctx 预算返回，
// 且迟到的连接要由池回收关闭。
//
// 这条锁住的是线上事故的直接成因：执行 SQL 的 60s 预算管不到「取连接」，
// 请求曾挂到 478~530s（等内核 TCP 放弃），期间会话与连接一直被占着
func TestCachePoolGetCancelledWhileCreating(t *testing.T) {
	release := make(chan struct{})
	created := make(chan *mockConn, 1)

	p := NewCachePool(func(ctx context.Context) (*mockConn, error) {
		// 故意不响应 ctx：模拟不可取消的拨号
		<-release
		conn := newMockConn(1)
		created <- conn
		return conn, nil
	})
	defer p.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := p.Get(ctx)
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("建连期间的取消必须原样返回 ctx 错误，实际: %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("Get 必须按 ctx 预算返回，实际等待 %v", elapsed)
	}

	close(release)
	var late *mockConn
	select {
	case late = <-created:
	case <-time.After(2 * time.Second):
		t.Fatal("工厂未按预期返回")
	}

	waitUntil(t, 2*time.Second, late.isClosed, "迟到连接必须被回收关闭")
	if n := len(p.cache.Values()); n != 0 {
		t.Fatalf("迟到连接不得进入缓存，实际缓存数: %d", n)
	}
}

// TestCachePoolGetWaitsCreateSlotCancellable 同一个池的建连临界区必须可取消：
// 一个挂死的拨号不能让后续请求全部堵在等锁上，故用容量 1 的 channel + select ctx
func TestCachePoolGetWaitsCreateSlotCancellable(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 1)

	p := NewCachePool(func(ctx context.Context) (*mockConn, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		return newMockConn(1), nil
	})
	defer p.Close()

	go func() { _, _ = p.Get(context.Background()) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("首个建连未进入临界区")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := p.Get(ctx)
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("等建连槽位时必须能被 ctx 打断，实际: %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("等槽位必须按 ctx 预算返回，实际等待 %v", elapsed)
	}

	close(release)
}

// TestCachePoolGetRejectedAfterCloseEvenIfCached 已关闭的池不能把缓存里的连接递出去：
// 那条连接正在被 Close 逐个关掉，递出去等于把「关闭中」的连接交给业务继续用
func TestCachePoolGetRejectedAfterCloseEvenIfCached(t *testing.T) {
	p := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	})
	p.Close()

	// 绕过 Close 的清理直接塞一条，模拟并发窗口里残留的缓存条目
	p.cache.Store("stale", newCacheEntry(newMockConn(9), time.Now()))

	if _, err := p.Get(context.Background()); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("已关闭的池必须 fail-closed 返回 ErrPoolClosed，实际: %v", err)
	}
}

// TestCachePoolGetRejectedWhenCtxAlreadyDone ctx 已结束时不应再触碰池与工厂
func TestCachePoolGetRejectedWhenCtxAlreadyDone(t *testing.T) {
	var factoryCalls int32
	p := NewCachePool(func(context.Context) (*mockConn, error) {
		factoryCalls++
		return newMockConn(1), nil
	})
	defer p.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := p.Get(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx 已取消时必须直接返回，实际: %v", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("ctx 已取消时不得调用工厂，实际调用 %d 次", factoryCalls)
	}
}

// TestCachePoolDropsConnEvenIfCloseFails Close 是「作废」语义：
//
// 关闭不干净（如 ErrCloseTimeout，后台仍在收尾）时也绝不能再把这条连接递给业务，
// 否则调用方拿到的是已失效句柄；池应在下次 Get 时重建。返回值需如实反映未关干净
func TestCachePoolDropsConnEvenIfCloseFails(t *testing.T) {
	var calls atomic.Int32
	p := NewCachePool(func(context.Context) (*mockConn, error) {
		conn := newMockConn(int(calls.Add(1)))
		conn.closeErr = errors.New("teardown failed")
		return conn, nil
	})
	defer p.Close()

	first, err := p.Get(context.Background())
	if err != nil {
		t.Fatalf("首次取连接失败: %v", err)
	}

	var key string
	p.cache.Range(func(k string, _ *cacheEntry[*mockConn]) bool {
		key = k
		return false
	})
	entry, ok := p.cache.Load(key)
	if !ok {
		t.Fatal("缓存中应存在刚创建的连接")
	}

	if closedOK := p.closeConn(key, entry, true); closedOK {
		t.Fatal("关闭失败时 closeConn 必须返回 false")
	}
	if n := p.cache.Len(); n != 0 {
		t.Fatalf("关闭失败也必须从缓存摘除（否则失效连接会被继续递出），实际剩余 %d", n)
	}

	second, err := p.Get(context.Background())
	if err != nil {
		t.Fatalf("摘除后应能重建连接，实际: %v", err)
	}
	if second == first {
		t.Fatal("不得复用一条已关闭的连接")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("应重建一次连接（工厂调用 2 次），实际 %d 次", got)
	}
}

// TestCachePoolConcurrentCloseNoPanic 并发关闭同一个池必须安全。
//
// 关闭标志必须用 CAS 原子置位：「先查再置」会让两个协程都通过检查，
// 第二个 close(closeCh) 直接 panic；而该协程没有 recover，会带走整个进程
func TestCachePoolConcurrentCloseNoPanic(t *testing.T) {
	p := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	})

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Close()
		}()
	}
	wg.Wait()

	if _, err := p.Get(context.Background()); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("关闭后必须返回 ErrPoolClosed，实际: %v", err)
	}
}

// TestCachePoolDoesNotStoreIntoClosedPool 白盒锁定「Store 前复检」：
//
// 建连完成到写缓存之间，池可能已被置为关闭。此时不能再把连接写进废弃缓存，
// 而应交出去异步关闭。为了稳定命中这段窗口，直接置 closed（不 close(closeCh)），
// 让 createConn 只能从 done 分支退出，从而必然经过复检
func TestCachePoolDoesNotStoreIntoClosedPool(t *testing.T) {
	release := make(chan struct{})
	created := make(chan *mockConn, 1)

	p := NewCachePool(func(context.Context) (*mockConn, error) {
		<-release
		conn := newMockConn(1)
		created <- conn
		return conn, nil
	})

	getErr := make(chan error, 1)
	go func() {
		_, err := p.Get(context.Background())
		getErr <- err
	}()
	waitUntil(t, 2*time.Second, func() bool { return len(p.createMu) == 1 }, "建连未进入临界区")

	// 模拟 Close 的「已置位」阶段（closeCh 尚未来得及关闭）
	p.closed.Store(true)
	close(release)

	var late *mockConn
	select {
	case late = <-created:
	case <-time.After(2 * time.Second):
		t.Fatal("工厂未按预期返回")
	}

	select {
	case err := <-getErr:
		if !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("池已关闭时不得把新建连接交给调用方，实际: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Get 未在关闭后返回")
	}

	waitUntil(t, 2*time.Second, late.isClosed, "不得驻留废弃池的连接")
	if n := p.cache.Len(); n != 0 {
		t.Fatalf("废弃池不得留下缓存条目，实际: %d", n)
	}
}

// TestCachePoolCloseDuringCreateLeavesNoLiveConn 建连完成与 Close 撞在一起时，
// 新建的连接必须被回收：不能留在已废弃的池里无人关闭（那是“泄漏换个位置继续存”）。
// 退出路径可能是 closeCh 分支也可能是 done 分支，这里断言的是最终不变量
func TestCachePoolCloseDuringCreateLeavesNoLiveConn(t *testing.T) {
	release := make(chan struct{})
	created := make(chan *mockConn, 1)

	p := NewCachePool(func(context.Context) (*mockConn, error) {
		<-release
		conn := newMockConn(1)
		created <- conn
		return conn, nil
	})

	getErr := make(chan error, 1)
	go func() {
		_, err := p.Get(context.Background())
		getErr <- err
	}()

	// 建连槽位被占住即表示建连已进入临界区，此时再关池
	waitUntil(t, 2*time.Second, func() bool { return len(p.createMu) == 1 }, "建连未进入临界区")
	p.Close()
	close(release)

	var late *mockConn
	select {
	case late = <-created:
	case <-time.After(2 * time.Second):
		t.Fatal("工厂未按预期返回")
	}

	select {
	case err := <-getErr:
		if !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("池已关闭时必须返回 ErrPoolClosed，实际: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Get 未在关闭后返回")
	}

	waitUntil(t, 2*time.Second, late.isClosed, "关闭期间建好的连接必须被回收")
	if n := p.cache.Len(); n != 0 {
		t.Fatalf("废弃池不得留下缓存条目，实际: %d", n)
	}
}
