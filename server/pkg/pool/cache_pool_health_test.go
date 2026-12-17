package pool

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// pingFuncConn 探活行为可注入的连接，用于覆盖健康检查各分支
type pingFuncConn struct {
	ping   func() error
	closed atomic.Bool
}

func (c *pingFuncConn) Ping() error { return c.ping() }

func (c *pingFuncConn) Close() error {
	c.closed.Store(true)
	return nil
}

// TestCachePoolHealthCheckPingOutcome 健康检查按探活结果裁决：
// 探活通过时不得误删；探活失败时摘掉并关闭该连接
func TestCachePoolHealthCheckPingOutcome(t *testing.T) {
	var fail atomic.Bool
	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error {
			if fail.Load() {
				return errors.New("ping failed")
			}
			return nil
		}}, nil
	}, WithHealthCheckInterval[*pingFuncConn](5*time.Millisecond), WithIdleTimeout[*pingFuncConn](time.Hour))
	defer pool.Close()

	ctx := context.Background()
	conn, err := pool.Get(ctx)
	if err != nil {
		t.Fatalf("取连接失败: %v", err)
	}

	// 探活健康：多轮健康检查后连接仍在
	time.Sleep(30 * time.Millisecond)
	if pool.Stats().TotalConns != 1 {
		t.Fatalf("探活健康时不得剔除连接，当前 %d 条", pool.Stats().TotalConns)
	}
	if conn.closed.Load() {
		t.Fatal("探活健康时不得关闭连接")
	}

	// 探活失败：被摘除并关闭
	fail.Store(true)
	waitUntil(t, 2*time.Second, func() bool {
		return pool.Stats().TotalConns == 0 && conn.closed.Load()
	}, "探活失败的连接必须被摘除并关闭")
}

// TestCachePoolPingTimeoutCountsAsUnhealthy 探活超时必须判为不可用（不能无限等）
func TestCachePoolPingTimeoutCountsAsUnhealthy(t *testing.T) {
	old := HealthCheckTimeout
	HealthCheckTimeout = 30 * time.Millisecond
	defer func() { HealthCheckTimeout = old }()

	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error { return nil }}, nil
	})
	defer pool.Close()

	block := make(chan struct{})
	defer close(block)
	conn := &pingFuncConn{ping: func() error {
		<-block
		return nil
	}}

	start := time.Now()
	if pool.ping(conn) {
		t.Fatal("探活超时必须判为不可用")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("探活必须在预算内返回，实际等待 %v", elapsed)
	}
}

// TestCachePoolPingPanicFailsFast 探活 panic 必须按不可用处理并立即唤醒，
// 不能空等满 HealthCheckTimeout（那会让一轮健康检查凭空多等 5s）
func TestCachePoolPingPanicFailsFast(t *testing.T) {
	old := HealthCheckTimeout
	HealthCheckTimeout = 2 * time.Second
	defer func() { HealthCheckTimeout = old }()

	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error { return nil }}, nil
	})
	defer pool.Close()

	conn := &pingFuncConn{ping: func() error { panic("ping boom") }}
	start := time.Now()
	if pool.ping(conn) {
		t.Fatal("探活 panic 必须判为不可用")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("探活 panic 必须立即唤醒，不得空等预算，实际等待 %v", elapsed)
	}
}

// TestGracefulCloseUsesConnCloseTimeoutBudget 公共入口 GracefulClose 必须按
// ConnCloseTimeout 的总预算工作（含优雅窗口），不能两段相加
func TestGracefulCloseUsesConnCloseTimeoutBudget(t *testing.T) {
	oldConn := ConnCloseTimeout
	ConnCloseTimeout = 80 * time.Millisecond
	defer func() { ConnCloseTimeout = oldConn }()
	oldGrace := GracefulCloseTimeout
	GracefulCloseTimeout = 30 * time.Millisecond
	defer func() { GracefulCloseTimeout = oldGrace }()

	// 优雅窗口内完成：原样返回关闭结果，不打断
	sentinel := errors.New("close returned error")
	forced := false
	if err := GracefulClose(func() { forced = true }, func() error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("优雅窗口内完成必须原样返回关闭结果，实际: %v", err)
	}
	if forced {
		t.Fatal("关闭已成功不得打断")
	}

	// 挂住：窗口后强断，且总耗时不超过 ConnCloseTimeout
	block := make(chan struct{})
	defer close(block)
	forced = false
	start := time.Now()
	err := GracefulClose(func() { forced = true }, func() error {
		<-block
		return nil
	})
	if !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("强断后仍未完成必须返回 ErrCloseTimeout，实际: %v", err)
	}
	if !forced {
		t.Fatal("超过优雅窗口必须执行打断")
	}
	if elapsed := time.Since(start); elapsed > 130*time.Millisecond {
		t.Fatalf("总耗时不得超过 ConnCloseTimeout 预算，实际 %v", elapsed)
	}
}

// TestCachePoolOnConnCloseCanVetoCleanup OnConnClose 返回错误时不得关闭该连接，
// 返回 nil 后才允许清理；OnPoolClose 在池关闭时被触发
func TestCachePoolOnConnCloseCanVetoCleanup(t *testing.T) {
	var failPing atomic.Bool
	var veto atomic.Bool
	veto.Store(true)
	var poolClosed atomic.Bool

	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error {
			if failPing.Load() {
				return errors.New("down")
			}
			return nil
		}}, nil
	},
		WithHealthCheckInterval[*pingFuncConn](5*time.Millisecond),
		WithIdleTimeout[*pingFuncConn](time.Hour),
		WithOnConnClose(func(*pingFuncConn) error {
			if veto.Load() {
				return errors.New("busy")
			}
			return nil
		}),
		WithOnPoolClose[*pingFuncConn](func() error {
			poolClosed.Store(true)
			return nil
		}),
	)

	ctx := context.Background()
	conn, err := pool.Get(ctx)
	if err != nil {
		t.Fatalf("取连接失败: %v", err)
	}

	// 探活失败但回调否决：连接必须保留
	failPing.Store(true)
	time.Sleep(30 * time.Millisecond)
	if pool.Stats().TotalConns != 1 {
		t.Fatalf("OnConnClose 返回错误时不得关闭连接，当前 %d 条", pool.Stats().TotalConns)
	}
	if conn.closed.Load() {
		t.Fatal("被回调否决时连接不得被关闭")
	}

	// 放行回调后：连接被摘除并关闭
	veto.Store(false)
	waitUntil(t, 2*time.Second, func() bool {
		return pool.Stats().TotalConns == 0 && conn.closed.Load()
	}, "回调放行后应清理连接")

	pool.Close()
	if !poolClosed.Load() {
		t.Fatal("Close 必须触发 OnPoolClose 回调")
	}
}

// TestCachePoolGetOptions Get 的两个行为开关：
// WithGetNoNewConn 在空池时不建新连接；WithGetNoUpdateLastActive 不刷新活跃时间（默认会刷新）
func TestCachePoolGetOptions(t *testing.T) {
	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error { return nil }}, nil
	}, WithIdleTimeout[*pingFuncConn](time.Hour))
	defer pool.Close()

	ctx := context.Background()
	if _, err := pool.Get(ctx, WithGetNoNewConn()); !errors.Is(err, ErrNoAvailableConn) {
		t.Fatalf("空池 + WithGetNoNewConn 必须返回 ErrNoAvailableConn，实际: %v", err)
	}

	if _, err := pool.Get(ctx); err != nil {
		t.Fatalf("首次取连接失败: %v", err)
	}
	var entry *cacheEntry[*pingFuncConn]
	pool.cache.Range(func(_ string, e *cacheEntry[*pingFuncConn]) bool {
		entry = e
		return false
	})
	if entry == nil {
		t.Fatal("缓存里应有一条连接")
	}

	before := entry.lastActive.Load()
	time.Sleep(2 * time.Millisecond)
	if _, err := pool.Get(ctx, WithGetNoUpdateLastActive()); err != nil {
		t.Fatalf("复用取连接失败: %v", err)
	}
	if entry.lastActive.Load() != before {
		t.Fatal("WithGetNoUpdateLastActive 不得刷新活跃时间")
	}

	time.Sleep(2 * time.Millisecond)
	if _, err := pool.Get(ctx); err != nil {
		t.Fatalf("复用取连接失败: %v", err)
	}
	if entry.lastActive.Load() == before {
		t.Fatal("默认 Get 必须刷新活跃时间")
	}
}

// TestChanPoolCheckLeaksReportsLongIdle CheckLeaks 能报出长期未使用的空闲连接并回收
func TestChanPoolCheckLeaksReportsLongIdle(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1), WithIdleTimeout[*mockConn](time.Millisecond), WithHealthCheckInterval[*mockConn](time.Hour))
	defer pool.Close()

	ctx := context.Background()
	conn, err := pool.Get(ctx)
	if err != nil {
		t.Fatalf("取连接失败: %v", err)
	}
	if err := pool.Put(conn); err != nil {
		t.Fatalf("归还连接失败: %v", err)
	}
	time.Sleep(20 * time.Millisecond) // 超过 10 倍空闲阈值

	leaks := pool.CheckLeaks()
	if len(leaks) != 1 || leaks[0] != conn {
		t.Fatalf("应报出 1 条长期空闲连接，实际 %d 条", len(leaks))
	}
	if pool.Stats().IdleConns != 0 {
		t.Fatalf("泄漏连接应已从空闲队列摘除，实际剩余 %d 条", pool.Stats().IdleConns)
	}
}

// TestChanPoolCancelDuringCreateReclaimsConn 建连期间调用方按 ctx 取消：
// 迟到的连接必须被归还到池，不能留在结果通道里无人认领
func TestChanPoolCancelDuringCreateReclaimsConn(t *testing.T) {
	release := make(chan struct{})
	created := make(chan *mockConn, 1)
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		<-release
		c := newMockConn(7)
		created <- c
		return c, nil
	}, WithMaxConns[*mockConn](1), WithWaitTimeout[*mockConn](time.Second))
	defer pool.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()

	if _, err := pool.Get(ctx); err == nil {
		t.Fatal("ctx 已取消时 Get 必须返回错误")
	}
	close(release)
	conn := <-created

	waitUntil(t, 2*time.Second, func() bool {
		return pool.Stats().IdleConns == 1
	}, "取消后迟到的连接必须被归还到池")

	got, err := pool.Get(context.Background())
	if err != nil || got != conn {
		t.Fatalf("归还的连接应可被复用，err=%v", err)
	}
}

// TestCachePoolFactoryErrorAndPanic 建连工厂的失败与 panic 都必须转成 error 返回，
// 且不得把半截状态写进池（失败后可再次取连接）
func TestCachePoolFactoryErrorAndPanic(t *testing.T) {
	var mode atomic.Int32 // 0: 正常 1: 返回错误 2: panic
	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		switch mode.Load() {
		case 1:
			return nil, errors.New("dial failed")
		case 2:
			panic("factory boom")
		}
		return &pingFuncConn{ping: func() error { return nil }}, nil
	}, WithIdleTimeout[*pingFuncConn](time.Hour))
	defer pool.Close()

	ctx := context.Background()
	mode.Store(1)
	if _, err := pool.Get(ctx); err == nil || errors.Is(err, ErrPoolClosed) {
		t.Fatalf("工厂返回错误时必须原样返回 error，实际: %v", err)
	}
	if pool.Stats().TotalConns != 0 {
		t.Fatalf("建连失败不得写入缓存，当前 %d 条", pool.Stats().TotalConns)
	}

	mode.Store(2)
	if _, err := pool.Get(ctx); err == nil {
		t.Fatal("工厂 panic 必须转成 error 返回，不能静默成功")
	}
	if pool.Stats().TotalConns != 0 {
		t.Fatalf("工厂 panic 不得写入缓存，当前 %d 条", pool.Stats().TotalConns)
	}

	mode.Store(0)
	if _, err := pool.Get(ctx); err != nil {
		t.Fatalf("工厂恢复后应能正常建连: %v", err)
	}
	if pool.Stats().TotalConns != 1 {
		t.Fatalf("建连成功后缓存应有 1 条连接，实际 %d", pool.Stats().TotalConns)
	}
}

// TestCachePoolClosedPaths 关池后的取连接/建连/清理/单条回收都必须可预期地早退
func TestCachePoolClosedPaths(t *testing.T) {
	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error { return nil }}, nil
	}, WithIdleTimeout[*pingFuncConn](time.Hour))
	ctx := context.Background()

	pool.Close()

	if _, err := pool.Get(ctx); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("关闭后 Get 必须返回 ErrPoolClosed，实际: %v", err)
	}
	if _, err := pool.createConn(ctx, true); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("关闭后 createConn 必须返回 ErrPoolClosed，实际: %v", err)
	}

	// 关闭后即使缓存里被塞入条目，清理也不得再动手（避免干扰同 key 新池）
	entry := newCacheEntry(&pingFuncConn{ping: func() error { return errors.New("down") }}, time.Now())
	pool.cache.Store("k", entry)
	pool.count.Store(1)
	pool.cleanupIdle()
	if pool.Stats().TotalConns != 1 {
		t.Fatal("已关闭的池不得再执行空闲清理")
	}
}

// TestCachePoolCountAtLimitWithoutEntry 计数达上限却取不到条目（并发回收瞬时空窗）
// 必须返回 ErrNoAvailableConn，不能因此超建
func TestCachePoolCountAtLimitWithoutEntry(t *testing.T) {
	pool := NewCachePool(func(context.Context) (*pingFuncConn, error) {
		return &pingFuncConn{ping: func() error { return nil }}, nil
	}, WithMaxConns[*pingFuncConn](1))
	defer pool.Close()

	pool.count.Store(1) // 模拟计数显示已满但条目刚被摘走的瞬间
	if _, err := pool.Get(context.Background()); !errors.Is(err, ErrNoAvailableConn) {
		t.Fatalf("已达上限却无条目必须返回 ErrNoAvailableConn，实际: %v", err)
	}
}

// TestChanPoolExhaustedAndOptions ChanPool 资源耗尽与 Get 选项分支
func TestChanPoolExhaustedAndOptions(t *testing.T) {
	closed := false
	pool := NewChannelPool(func(_ context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1), WithWaitTimeout[*mockConn](0), WithOnPoolClose[*mockConn](func() error {
		closed = true
		return nil
	}))
	defer pool.Close()

	ctx := context.Background()
	if _, err := pool.Get(ctx, WithGetNoNewConn()); !errors.Is(err, ErrNoAvailableConn) {
		t.Fatalf("空池 + WithGetNoNewConn 必须返回 ErrNoAvailableConn，实际: %v", err)
	}

	conn, err := pool.Get(ctx)
	if err != nil {
		t.Fatalf("取连接失败: %v", err)
	}
	if _, err := pool.Get(ctx); err == nil {
		t.Fatal("池满且 WaitTimeout=0 时必须立刻报耗尽")
	}

	// ctx 取消时等待方必须返回 ctx 错误（不能耗到 WaitTimeout）
	pool2 := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(2), nil
	}, WithMaxConns[*mockConn](1), WithWaitTimeout[*mockConn](5*time.Second))
	defer pool2.Close()
	if c, err := pool2.Get(context.Background()); err == nil {
		defer pool2.Put(c)
	}
	cctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := pool2.Get(cctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("等待取连接必须响应 ctx 取消，实际: %v", err)
	}

	if err := pool.Put(nil); err != nil {
		t.Fatalf("归还空连接应为无操作: %v", err)
	}
	if err := pool.Put(conn); err != nil {
		t.Fatalf("归还失败: %v", err)
	}
	pool.Close()
	if !closed {
		t.Fatal("Close 必须触发 OnPoolClose 回调")
	}
}
