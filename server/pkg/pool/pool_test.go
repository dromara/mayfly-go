package pool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

/**
这个单元测试是ai写的：

提示词如下：
我写了一个连接池和缓存池  请帮忙帮我写一下单元测试，以完成对池的功能检查，需要做到以下目标：
1、连接池内的连接不共用，用完连接后需要归还到池中，通过监听ctx事件实现
2、连接池允许连接数满后，需要等待新的连接，等待超时时间为10秒
3、缓存池内的连接可以共用，连接超时或不可用时自动删除连接
4、group也并发测试一下，另外对各个池做一下压力测试
5、你通过阅读代码，尽可能多的覆盖测试

回答如下:
好的，你的需求很明确。下面我会为你的连接池（ChanPool）和缓存池（CachePool）分别设计详细的单元测试，覆盖你提到的所有核心功能点，并尽量覆盖更多边界和异常场景。
测试会用 Go 的 testing 包实现，并会模拟一个简单的 Conn 实现用于测试。
测试点设计说明：
1. 连接池（ChanPool）测试点
不同 goroutine 获取到的连接不是同一个实例。
连接用完后归还池中，池可复用。
连接池满时新请求会等待，超时后报错。
连接池关闭后无法再获取连接。
连接池 Resize 后行为正常。
健康检查能自动剔除失效连接。
2. 缓存池（CachePool）测试点
获取到的连接可以复用。
连接超时后自动删除。
Put 超过最大连接数时，最久未用的被清理。
池关闭后无法再获取连接。
Resize 后行为正常。

PoolGroup 并发测试：
测试多个 goroutine 并发创建和获取连接池
验证连接池的正确创建和管理
基准测试：
使用 testing.B 进行并发基准测试
测试连接池在高并发下的性能表现
压力测试：
模拟真实场景下的高并发使用
统计成功率和失败率
测试连接池在极限情况下的表现
异常情况测试：
测试连接失效时的行为
测试并发关闭时的行为
验证连接池的健壮性

*/

// mockConn 实现 Conn 接口
type mockConn struct {
	id       int
	closed   bool
	pingErr  error
	closeErr error
	mu       sync.Mutex
}

func (c *mockConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return c.closeErr
}

func (c *mockConn) Ping() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("closed")
	}
	return c.pingErr
}

func newMockConn(id int) *mockConn {
	return &mockConn{id: id}
}

// ========== ChanPool 单元测试 ==========

func TestChanPool_Basic(t *testing.T) {
	var idGen int
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		idGen++
		return newMockConn(idGen), nil
	}, WithMaxConns[*mockConn](2), WithIdleTimeout[*mockConn](time.Second))

	ctx := context.Background()
	conn1, _ := pool.Get(ctx)
	conn2, _ := pool.Get(ctx)
	if conn1 == conn2 {
		t.Fatal("连接池应返回不同连接")
	}

	// 归还后可复用
	_ = pool.Put(conn1)
	conn3, _ := pool.Get(ctx)
	if conn3 != conn1 {
		t.Fatal("归还的连接应被复用")
	}
	_ = pool.Put(conn2)
	_ = pool.Put(conn3)
	pool.Close()
}

func TestChanPool_WaitTimeout(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1), WithWaitTimeout[*mockConn](100*time.Millisecond))

	ctx := context.Background()
	conn1, _ := pool.Get(ctx)

	// 第二个请求会阻塞并超时
	ctx2, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := pool.Get(ctx2)
	if err == nil || time.Since(start) < 100*time.Millisecond {
		t.Fatal("应因池满而超时")
	}
	_ = pool.Put(conn1)
	pool.Close()
}

func TestChanPool_ContextCancel(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1))
	defer pool.Close()

	ctx, cancel := context.WithCancel(context.Background())
	conn, err := pool.Get(ctx)
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	// 成功借出后所有权已归调用方：ctx 取消不得自动归还（否则会与调用方的 Put 重复归还）
	cancel()
	time.Sleep(10 * time.Millisecond)
	if got := pool.Stats().IdleConns; got != 0 {
		t.Fatalf("ctx 取消后连接不应自动回到池中，实际空闲数=%d", got)
	}
	if err := pool.Put(conn); err != nil {
		t.Fatalf("Put 失败: %v", err)
	}
	if got := pool.Stats().IdleConns; got != 1 {
		t.Fatalf("归还后空闲数应为 1，实际 %d", got)
	}
	if poolStats := pool.Stats(); poolStats.TotalConns != 1 {
		t.Fatalf("重复归还不得把计数弄乱，TotalConns=%d", poolStats.TotalConns)
	}
	back, err := pool.Get(context.Background())
	if err != nil || back != conn {
		t.Fatalf("归还的连接应可复用，err=%v", err)
	}
	if back.Ping() != nil {
		t.Fatal("归还的连接不应被误关闭")
	}
	_ = pool.Put(back)
}

func TestChanPool_Resize(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](2))
	ctx := context.Background()
	conn1, _ := pool.Get(ctx)
	conn2, _ := pool.Get(ctx)
	pool.Resize(1)
	_ = pool.Put(conn1)
	_ = pool.Put(conn2)
	pool.Close()
}

func TestChanPool_HealthCheck(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1), WithIdleTimeout[*mockConn](10*time.Millisecond), WithHealthCheckInterval[*mockConn](10*time.Millisecond))
	ctx := context.Background()
	conn, _ := pool.Get(ctx)
	_ = pool.Put(conn)
	time.Sleep(30 * time.Millisecond)
	stats := pool.Stats()
	if stats.IdleConns != 0 {
		t.Fatal("健康检查应清理超时连接")
	}
	pool.Close()
}

// ========== CachePool 单元测试 ==========

func TestCachePool_Basic(t *testing.T) {
	var idGen int
	// 缓存池语义：连接可被多方同时持有，MaxConns=1 时第二次 Get 直接复用同一条
	pool := NewCachePool(func(context.Context) (*mockConn, error) {
		idGen++
		return newMockConn(idGen), nil
	}, WithMaxConns[*mockConn](1), WithIdleTimeout[*mockConn](time.Second))

	ctx := context.Background()
	conn1, _ := pool.Get(ctx)
	conn2, _ := pool.Get(ctx)
	if conn1 != conn2 {
		t.Fatal("缓存池应复用同一连接")
	}
	pool.Close()
}

func TestCachePool_TimeoutCleanup(t *testing.T) {
	pool := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1), WithIdleTimeout[*mockConn](10*time.Millisecond), WithHealthCheckInterval[*mockConn](10*time.Millisecond))
	ctx := context.Background()
	if _, err := pool.Get(ctx); err != nil {
		t.Fatalf("取连接失败: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	stats := pool.Stats()
	if stats.TotalConns != 0 {
		t.Fatal("超时连接应被清理")
	}
	pool.Close()
}

// TestCachePool_NeverExceedsMaxConns 上限必须是真的：MaxConns=1 时反复取连接
// 只能复用同一条，既不能超建连接也不能多跑一次工厂
func TestCachePool_NeverExceedsMaxConns(t *testing.T) {
	var created atomic.Int64
	pool := NewCachePool(func(context.Context) (*mockConn, error) {
		created.Add(1)
		return newMockConn(int(created.Load())), nil
	}, WithMaxConns[*mockConn](1), WithIdleTimeout[*mockConn](time.Hour))
	defer pool.Close()

	ctx := context.Background()
	first, err := pool.Get(ctx)
	if err != nil {
		t.Fatalf("首次取连接失败: %v", err)
	}
	for i := 0; i < 5; i++ {
		conn, err := pool.Get(ctx)
		if err != nil {
			t.Fatalf("第 %d 次取连接失败: %v", i+1, err)
		}
		if conn != first {
			t.Fatal("MaxConns=1 时多次 Get 必须复用同一条，不得超建")
		}
	}
	if got := pool.Stats().TotalConns; got != 1 {
		t.Fatalf("池内应始终只有 1 条连接，实际 %d", got)
	}
	if n := created.Load(); n != 1 {
		t.Fatalf("工厂只应被调用一次，实际 %d 次", n)
	}
}

// TestCachePoolCountMatchesCache 锁定计数器与实际缓存条目始终一致：
// 不一致会让上限判断失真（要么疯狂超建，要么复用不到）。
// 覆盖 Store/Delete/Clear 三个写点，以及并发对同一 key 的重复删除
func TestCachePoolCountMatchesCache(t *testing.T) {
	var idGen atomic.Int64
	pool := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(int(idGen.Add(1))), nil
	}, WithMaxConns[*mockConn](4), WithIdleTimeout[*mockConn](time.Hour))

	ctx := context.Background()
	// 填到上限，每次都应新建（尚未填满前）
	for i := 0; i < 4; i++ {
		if _, err := pool.Get(ctx); err != nil {
			t.Fatalf("第 %d 次 Get 失败: %v", i+1, err)
		}
	}
	if pool.count.Load() != 4 || int64(pool.cache.Len()) != 4 {
		t.Fatalf("填满后计数应=4且与实际一致，实际 count=%d cache.Len=%d", pool.count.Load(), pool.cache.Len())
	}
	// 满池后再 Get 应复用不新增，计数不变
	if _, err := pool.Get(ctx); err != nil {
		t.Fatalf("满池复用 Get 失败: %v", err)
	}
	if pool.count.Load() != 4 {
		t.Fatalf("满池复用不得改变计数，实际 count=%d", pool.count.Load())
	}

	// 并发触发 closeConn 摘除同一条：只有一个能减计数，不能减成负数
	e := newCacheEntry(newMockConn(999), time.Now())
	key := "dup-key"
	pool.cache.Store(key, e)
	pool.count.Add(1)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pool.closeConn(key, e, true)
		}()
	}
	wg.Wait()
	if _, existed := pool.cache.Load(key); existed {
		t.Fatal("并发 closeConn 后条目应已被摘除")
	}
	if pool.count.Load() != 4 {
		// 回到填满时的 4（刚才临时 +1 的那条只应被减一次）
		t.Fatalf("重复删同一 key 不得把计数多减，期望回到 4，实际 %d", pool.count.Load())
	}

	// Close 后计数归零
	pool.Close()
	if pool.count.Load() != 0 {
		t.Fatalf("Close 后计数应归零，实际 %d", pool.count.Load())
	}
}

// TestPoolGroupDoesNotClobberCallerOptions 锁定池不会写穿调用方的选项切片。
//
// 可变参数透传的是调用方切片的底层数组，池内部复制后再追加组归属；本用例验证
// 预留容量未被占用（同一个 opts 复用于多个池时才不会串上另一个池的组归属），
// 且复制后组归属与调用方选项仍然生效
func TestPoolGroupDoesNotClobberCallerOptions(t *testing.T) {
	group := NewPoolGroup[*mockConn]()
	factory := func(context.Context) (*mockConn, error) { return newMockConn(1), nil }

	opts := make([]Option[*mockConn], 1, 4)
	opts[0] = WithIdleTimeout[*mockConn](time.Minute)
	spare := opts[:cap(opts)]
	for i := 1; i < len(spare); i++ {
		spare[i] = nil
	}

	if _, err := group.GetCachePool("caller-opts", factory, opts...); err != nil {
		t.Fatalf("建池失败: %v", err)
	}

	// 预留容量必须仍是空的（未被池内部写入）
	for i := 1; i < len(spare); i++ {
		if spare[i] != nil {
			t.Fatalf("池内部越界写入了调用方 opts 的预留容量 [%d]，复用同一切片会串上另一个池的组归属", i)
		}
	}

	// 复制不等于丢失：组归属必须仍然生效，否则池永远不会被组回收
	got, ok := group.Get("caller-opts")
	if !ok {
		t.Fatal("池未注册到组")
	}
	cp, ok := got.(*CachePool[*mockConn])
	if !ok {
		t.Fatalf("预期 *CachePool，实际 %T", got)
	}
	if cp.config.Group != group || cp.config.GroupKey != "caller-opts" {
		t.Fatalf("复制选项后组归属丢失：group 相等=%v, key=%q",
			cp.config.Group == group, cp.config.GroupKey)
	}
	if cp.config.IdleTimeout != time.Minute {
		t.Fatalf("调用方选项应仍生效，实际 IdleTimeout=%v", cp.config.IdleTimeout)
	}
	cp.Close()
}

// TestReleaserCapabilityBoundary 锁定两种池的能力位边界：
//   - 共享式池不能提供归还，否则调用方会以为「用完 Put 回去」有效（它本就该用到出错为止）
//   - 借还式池必须提供归还，否则借出的连接再也回不到池里
func TestReleaserCapabilityBoundary(t *testing.T) {
	cachePool := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	})
	defer cachePool.Close()

	chanPool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	})
	defer chanPool.Close()

	var shared Pool[*mockConn] = cachePool
	var borrowed Pool[*mockConn] = chanPool

	if _, ok := shared.(Releaser[*mockConn]); ok {
		t.Fatal("CachePool 不应实现 Releaser：共享式连接没有归还语义")
	}
	if _, ok := borrowed.(Releaser[*mockConn]); !ok {
		t.Fatal("ChanPool 必须实现 Releaser，否则借出的连接无法归还")
	}
}

// ========== PoolGroup 并发测试 ==========

func TestPoolGroup_Concurrent(t *testing.T) {
	group := NewPoolGroup[Conn]()
	var wg sync.WaitGroup
	const goroutines = 10
	const iterations = 100

	// 并发创建和获取连接池
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				key := fmt.Sprintf("pool_%d", id)
				pool, err := group.GetChanPool(key, func(context.Context) (Conn, error) {
					return newMockConn(id), nil
				})
				if err != nil {
					t.Errorf("获取连接池失败: %v", err)
					return
				}
				if pool == nil {
					t.Error("连接池不应为nil")
					return
				}
			}
		}(i)
	}
	wg.Wait()

	// 验证所有池都被正确创建
	pools := group.AllPool()
	if len(pools) != goroutines {
		t.Errorf("期望 %d 个连接池，实际有 %d 个", goroutines, len(pools))
	}

	// 清理所有池
	group.CloseAll()
}

// ========== 压力测试 ==========

func BenchmarkChanPool_Concurrent(b *testing.B) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](100))

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		ctx := context.Background()
		for pb.Next() {
			conn, err := pool.Get(ctx)
			if err != nil {
				b.Fatal(err)
			}
			_ = pool.Put(conn)
		}
	})
	pool.Close()
}

func BenchmarkCachePool_Concurrent(b *testing.B) {
	pool := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](100))

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		ctx := context.Background()
		for pb.Next() {
			conn, err := pool.Get(ctx)
			if err != nil {
				b.Fatal(err)
			}
			if conn == nil {
				b.Fatal("取到了空连接")
			}
		}
	})
	pool.Close()
}

// 模拟真实场景的压力测试
func TestChanPool_Stress(t *testing.T) {
	const (
		goroutines = 50
		iterations = 1000
	)

	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](20), WithWaitTimeout[*mockConn](time.Second))

	var wg sync.WaitGroup
	var errCount int32
	var successCount int32

	// 添加一个 done channel 用于通知所有 goroutine 停止
	done := make(chan struct{})

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				select {
				case <-done:
					return
				default:
					ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
					conn, err := pool.Get(ctx)
					if err != nil {
						atomic.AddInt32(&errCount, 1)
						cancel()
						continue
					}

					// 模拟使用连接
					time.Sleep(time.Millisecond)
					_ = pool.Put(conn)
					atomic.AddInt32(&successCount, 1)
					cancel()
				}
			}
		}()
	}

	// 等待所有操作完成
	wg.Wait()
	close(done) // 通知所有 goroutine 停止

	// 确保所有连接都被正确关闭
	pool.Close()

	t.Logf("总请求数: %d", goroutines*iterations)
	t.Logf("成功请求数: %d", successCount)
	t.Logf("失败请求数: %d", errCount)
	t.Logf("成功率: %.2f%%", float64(successCount)/float64(goroutines*iterations)*100)
}

func TestCachePool_Stress(t *testing.T) {
	const (
		goroutines = 50
		iterations = 1000
	)

	pool := NewCachePool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](20), WithIdleTimeout[*mockConn](time.Minute))

	var wg sync.WaitGroup
	var errCount int32
	var successCount int32

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
				_, err := pool.Get(ctx)
				if err != nil {
					atomic.AddInt32(&errCount, 1)
					cancel()
					continue
				}

				// 共享式连接用到出错为止，不存在归还一步
				time.Sleep(time.Millisecond)
				atomic.AddInt32(&successCount, 1)
				cancel()
			}
		}()
	}

	wg.Wait()
	pool.Close()

	t.Logf("总请求数: %d", goroutines*iterations)
	t.Logf("成功请求数: %d", successCount)
	t.Logf("失败请求数: %d", errCount)
	t.Logf("成功率: %.2f%%", float64(successCount)/float64(goroutines*iterations)*100)
}

// 测试连接池在连接失效时的行为
func TestChanPool_InvalidConn(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		conn := newMockConn(1)
		conn.pingErr = errors.New("connection invalid")
		return conn, nil
	}, WithMaxConns[*mockConn](1), WithHealthCheckInterval[*mockConn](10*time.Millisecond))

	ctx := context.Background()
	conn, _ := pool.Get(ctx)
	_ = pool.Put(conn)

	// 等待健康检查
	time.Sleep(20 * time.Millisecond)

	// 获取新连接
	newConn, err := pool.Get(ctx)
	if err != nil {
		t.Fatal("应该能获取到新连接")
	}
	if newConn == conn {
		t.Fatal("应该获取到新的连接实例")
	}

	_ = pool.Put(newConn)
	pool.Close()
}

// 测试连接池在并发关闭时的行为
func TestChanPool_ConcurrentClose(t *testing.T) {
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](10))

	var wg sync.WaitGroup
	const goroutines = 10
	done := make(chan struct{}) // 用于通知所有 goroutine 停止

	// 并发获取连接
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
					conn, err := pool.Get(ctx)
					if err != nil {
						cancel()
						continue
					}
					_ = pool.Put(conn)
					cancel()
				}
			}
		}()
	}

	// 等待一段时间让 goroutine 运行
	time.Sleep(100 * time.Millisecond)

	// 关闭连接池
	pool.Close()

	// 通知所有 goroutine 停止
	close(done)

	// 等待所有 goroutine 完成
	wg.Wait()

	// 验证连接池已关闭
	ctx := context.Background()
	_, err := pool.Get(ctx)
	if err != ErrPoolClosed {
		t.Errorf("期望错误 %v，实际错误 %v", ErrPoolClosed, err)
	}
}

func TestPoolGroup_ConcurrentAccess(t *testing.T) {
	group := NewPoolGroup[Conn]()
	var wg sync.WaitGroup
	const goroutines = 10
	const iterations = 100

	// 并发创建和获取连接池
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				key := fmt.Sprintf("pool_%d", id)
				pool, err := group.GetChanPool(key, func(context.Context) (Conn, error) {
					return newMockConn(id), nil
				})
				if err != nil {
					t.Errorf("获取连接池失败: %v", err)
					return
				}
				if pool == nil {
					t.Error("连接池不应为nil")
					return
				}

				// 模拟使用连接池
				ctx := context.Background()
				conn, err := pool.Get(ctx)
				if err != nil {
					t.Errorf("获取连接失败: %v", err)
					continue
				}
				// 持有的是 Pool 接口，归还能力按可选位探测
				if r, ok := pool.(Releaser[Conn]); ok {
					_ = r.Put(conn)
				}
			}
		}(i)
	}
	wg.Wait()

	// 验证所有池都被正确创建
	pools := group.AllPool()
	if len(pools) != goroutines {
		t.Errorf("期望 %d 个连接池，实际有 %d 个", goroutines, len(pools))
	}

	// 并发关闭所有池
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := fmt.Sprintf("pool_%d", id)
			_ = group.Close(key)
		}(i)
	}
	wg.Wait()

	// 等待所有池关闭完成
	err := group.WaitForClose(10 * time.Second)
	if err != nil {
		t.Errorf("等待池关闭超时: %v", err)
	}

	// 验证所有池都已关闭
	pools = group.AllPool()
	if len(pools) != 0 {
		t.Errorf("所有池应已关闭，但还有 %d 个池", len(pools))
	}
}

func TestPoolGroup_ConcurrentClose(t *testing.T) {
	group := NewPoolGroup[Conn]()
	const goroutines = 10

	// 先创建一些池
	for i := 0; i < goroutines; i++ {
		key := fmt.Sprintf("pool_%d", i)
		_, err := group.GetChanPool(key, func(context.Context) (Conn, error) {
			return newMockConn(i), nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// 并发关闭所有池
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			group.CloseAll()
		}()
	}
	wg.Wait()

	// 等待所有池关闭完成
	err := group.WaitForClose(10 * time.Second)
	if err != nil {
		t.Errorf("等待池关闭超时: %v", err)
	}

	// 验证所有池都已关闭
	pools := group.AllPool()
	if len(pools) != 0 {
		t.Errorf("所有池应已关闭，但还有 %d 个池", len(pools))
	}
}

// TestCachePoolStaleCleanupDoesNotCloseNewPool 旧池的尾随清理（探活卡住期间池被关、
// 同 key 已建新池）不得关掉注册表里的新池，且条目只允许被关闭一次
func TestCachePoolStaleCleanupDoesNotCloseNewPool(t *testing.T) {
	group := NewPoolGroup[*mockConn]()
	newPool := &countingPool{}
	group.poolGroup.Store("k", newPool)

	oldPool := NewCachePool(func(context.Context) (*mockConn, error) { return newMockConn(1), nil },
		WithGroup[*mockConn](group), WithGroupKey[*mockConn]("k"))
	defer oldPool.Close()

	entry := newCacheEntry(newMockConn(1), time.Now())
	oldPool.cache.Store("x", entry)
	oldPool.count.Store(1)

	// 模拟清理协程把唯一连接关掉后触发组回收
	oldPool.closeConn("x", entry, true)

	if _, ok := group.Get("k"); !ok {
		t.Fatal("旧池的尾随清理不得关掉同 key 的新池")
	}
	if newPool.closeCalls.Load() != 0 {
		t.Fatal("新池不应被旧池的清理关闭")
	}
	if got := oldPool.count.Load(); got != 0 {
		t.Fatalf("旧池计数应归零，实际 %d", got)
	}
	// 条目已关闭：重复关不得再调一次 Conn.Close
	if err := entry.closeOnce(); err != nil {
		t.Fatalf("重复关闭应直接返回 nil，实际: %v", err)
	}
}
