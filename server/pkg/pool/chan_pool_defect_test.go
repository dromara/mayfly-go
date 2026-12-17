package pool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 连接池的回归用例。
//
// 这里的每一条都对应一个「不会报错、只会静默漏资源或静默卡住」的问题：连接泄漏要等到
// 目标实例的连接数打满才暴露，锁内做 IO 要等到某条连接变慢才暴露，两者在功能测试里都看不见

// slowCloseConn 的 Close 会一直阻塞到 release 被关闭，用来模拟「对端不响应」的慢连接
type slowCloseConn struct {
	*mockConn
	release chan struct{}
	once    sync.Once
}

func (c *slowCloseConn) Close() error {
	c.once.Do(func() { <-c.release })
	return c.mockConn.Close()
}

// TestChanPoolSlowCloseDoesNotBlockPool 关连接是网络 IO，不能持锁做。
//
// 写锁内 Close 会让一条卡住的连接把整池的 Get/Put 全部挡在锁上，
// 连「池已关闭」这么个纯内存判断都答不出来，池的可用性被最慢的那条连接决定
func TestChanPoolSlowCloseDoesNotBlockPool(t *testing.T) {
	release := make(chan struct{})

	var idGen int32
	p := NewChannelPool(func(context.Context) (*slowCloseConn, error) {
		return &slowCloseConn{mockConn: newMockConn(int(atomic.AddInt32(&idGen, 1))), release: release}, nil
	}, WithMaxConns[*slowCloseConn](1))
	// 一个 defer 里按序做两件事：先放开慢连接、再关池。
	// 拆成两个 defer 就会在实现退化成「锁内 Close」时死锁（关池要拿写锁，而写锁正被卡在
	// Close 上的 Put 持有），用例本该快速变红却会把整个测试二进制挂死
	defer func() {
		close(release)
		p.Close()
	}()

	ctx := context.Background()
	conn, err := p.Get(ctx)
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}

	// 池关闭后再归还，必然走到「关掉这条连接」这条路
	p.Close()

	putDone := make(chan error, 1)
	go func() { putDone <- p.Put(conn) }()

	// 先确认 Put 确实卡在 Close 上，否则这条用例什么也没验到
	select {
	case err := <-putDone:
		t.Fatalf("Put 在 Close 返回前就结束了，用例没能复现「锁内做 IO」: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	got := make(chan error, 1)
	go func() {
		_, err := p.Get(ctx)
		got <- err
	}()
	select {
	case err := <-got:
		if !errors.Is(err, ErrPoolClosed) {
			t.Errorf("Get 的错误 = %v，期望 ErrPoolClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("慢连接的 Close 把整池锁住了：Get 连「池已关闭」都答不出来")
	}
}

// TestChanPoolResizeDoesNotOrphanIdleConns Resize 会重建空闲通道，而通道里躺着的都是活连接。
//
// 「channel 本身无状态」这个前提是错的：换掉通道等于把里面的连接原地丢弃，它们既回不了池、
// 也再没有任何人会去 Close，只能等对端的空闲超时。缩容路径只关掉 oldMax-newMax 条，
// 剩下的同样被换通道丢掉；不缩容时更是一条都关不掉
func TestChanPoolResizeDoesNotOrphanIdleConns(t *testing.T) {
	for _, tc := range []struct {
		name   string
		newMax int
	}{
		{"容量不变", 3},
		{"缩容", 1},
		{"扩容", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				regMu sync.Mutex
				conns []*mockConn
			)
			p := NewChannelPool(func(context.Context) (*mockConn, error) {
				c := newMockConn(0)
				regMu.Lock()
				c.id = len(conns) + 1
				conns = append(conns, c)
				regMu.Unlock()
				return c, nil
			}, WithMaxConns[*mockConn](3), WithHealthCheckInterval[*mockConn](time.Hour))

			ctx := context.Background()
			obtained := make([]*mockConn, 0, 3)
			for i := 0; i < 3; i++ {
				c, err := p.Get(ctx)
				if err != nil {
					t.Fatalf("第 %d 次 Get 失败: %v", i, err)
				}
				obtained = append(obtained, c)
			}
			for _, c := range obtained {
				if err := p.Put(c); err != nil {
					t.Fatalf("Put 失败: %v", err)
				}
			}

			p.Resize(tc.newMax)
			p.Close()

			regMu.Lock()
			defer regMu.Unlock()
			if len(conns) != 3 {
				t.Fatalf("一共创建了 %d 条连接，期望 3 条", len(conns))
			}
			for _, c := range conns {
				if c.Ping() == nil {
					t.Errorf("连接 %d 在 Resize+Close 之后仍然是活的：它被换通道时丢掉了，再也没人会去关它", c.id)
				}
			}
		})
	}
}

// TestChanPoolHealthCheckKeepsHealthyConns 健康检查走「锁内排空 → 锁外体检 → 锁内回填」时，
// 仍可用的连接必须原样回到池里。这条是防止把 IO 挪出锁的时候顺手把连接弄丢
func TestChanPoolHealthCheckKeepsHealthyConns(t *testing.T) {
	p := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](1), WithIdleTimeout[*mockConn](time.Hour), WithHealthCheckInterval[*mockConn](time.Hour))
	defer p.Close()

	ctx := context.Background()
	conn, err := p.Get(ctx)
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if err := p.Put(conn); err != nil {
		t.Fatalf("put failed: %v", err)
	}

	p.checkIdleConns()

	if got := p.Stats().IdleConns; got != 1 {
		t.Fatalf("健康检查之后空闲连接数 = %d，期望 1：未超时的健康连接不该被清掉", got)
	}
	back, err := p.Get(ctx)
	if err != nil {
		t.Fatalf("健康检查之后取不到连接: %v", err)
	}
	if back != conn {
		t.Error("健康检查之后拿到的不是原来那条连接")
	}
}

// TestChanPoolCloseDuringCreateDiscardsNewConn 建连期间关池：工厂返回的新连接必须当场关掉，
// Get 不能从已关闭的池里发出连接，预占名额也要回退
func TestChanPoolCloseDuringCreateDiscardsNewConn(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	created := make(chan *mockConn, 1)
	p := NewChannelPool(func(context.Context) (*mockConn, error) {
		close(started)
		<-release
		conn := newMockConn(1)
		created <- conn
		return conn, nil
	}, WithMaxConns[*mockConn](1), WithWaitTimeout[*mockConn](time.Second))

	done := make(chan error, 1)
	go func() {
		_, err := p.Get(context.Background())
		done <- err
	}()
	<-started
	p.Close()
	close(release)

	select {
	case err := <-done:
		if !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("Get 的错误 = %v，期望 ErrPoolClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("建连期间关池后 Get 未返回")
	}

	conn := <-created
	conn.mu.Lock()
	closed := conn.closed
	conn.mu.Unlock()
	if !closed {
		t.Fatal("建连期间池被关闭，新连接必须被关闭，不能交给调用方")
	}
	if stats := p.Stats(); stats.TotalConns != 0 || stats.ActiveConns != 0 {
		t.Fatalf("建连期间关池后计数应归零，实际 %+v", stats)
	}
}

// TestChanPoolCloseReleasesCounters 关池回收空闲连接、归还的在途连接都必须回退计数，
// 全部归还后 Stats 应归零，池后的连接不能再被使用
func TestChanPoolCloseReleasesCounters(t *testing.T) {
	p := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(1), nil
	}, WithMaxConns[*mockConn](2), WithHealthCheckInterval[*mockConn](time.Hour))

	ctx := context.Background()
	c1, err := p.Get(ctx)
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}
	c2, err := p.Get(ctx)
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if err := p.Put(c1); err != nil {
		t.Fatalf("put failed: %v", err)
	}

	p.Close()
	if got := p.Stats().TotalConns; got != 1 {
		t.Fatalf("关池应回收空闲连接，剩余总数 = %d，期望 1（仅 c2 仍被借出）", got)
	}
	if c1.Ping() == nil {
		t.Fatal("关池时空闲连接应被关闭")
	}
	if err := p.Put(c2); err != nil {
		t.Fatalf("关池后归还失败: %v", err)
	}
	if stats := p.Stats(); stats.TotalConns != 0 || stats.ActiveConns != 0 || stats.IdleConns != 0 {
		t.Fatalf("全部连接归还后计数应归零，实际 %+v", stats)
	}
	if c2.Ping() == nil {
		t.Fatal("关池后归还的连接应被关闭")
	}
}

// TestChanPoolResizeConcurrentGetDoesNotDeadlock 并发 Get 与 Resize/Close 不得因排空通道时
// 「先判长再阻塞接收」的窗口死锁：Get 无锁取空闲连接，可能抢走排空方即将接收的最后一条
func TestChanPoolResizeConcurrentGetDoesNotDeadlock(t *testing.T) {
	for round := 0; round < 20; round++ {
		var id atomic.Int32
		p := NewChannelPool(func(context.Context) (*mockConn, error) {
			return newMockConn(int(id.Add(1))), nil
		}, WithMaxConns[*mockConn](2), WithHealthCheckInterval[*mockConn](time.Hour))

		ctx := context.Background()
		c1, err := p.Get(ctx)
		if err != nil {
			t.Fatalf("get failed: %v", err)
		}
		c2, err := p.Get(ctx)
		if err != nil {
			t.Fatalf("get failed: %v", err)
		}
		_ = p.Put(c1)
		_ = p.Put(c2)

		done := make(chan struct{})
		go func() {
			defer close(done)
			for i := 0; i < 100; i++ {
				conn, err := p.Get(ctx)
				if err == nil {
					_ = p.Put(conn)
				}
			}
		}()
		p.Resize(1)
		p.Resize(2)
		p.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("round %d: 并发 Get 与 Resize/Close 发生死锁", round)
		}
	}
}

// TestChanPoolConcurrentLifecycle 并发 Get/Put/Resize/Stats 与关池同时进行时不得有数据竞争。
// ChanPool 目前生产零调用，这套用例保证它至少在被启用时经得起 -race 检验
func TestChanPoolConcurrentLifecycle(t *testing.T) {
	var idGen atomic.Int64
	pool := NewChannelPool(func(context.Context) (*mockConn, error) {
		return newMockConn(int(idGen.Add(1))), nil
	}, WithMaxConns[*mockConn](4), WithWaitTimeout[*mockConn](30*time.Millisecond), WithHealthCheckInterval[*mockConn](2*time.Millisecond))

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
				conn, err := pool.Get(ctx)
				if err == nil && conn != nil {
					_ = pool.Put(conn)
				}
				cancel()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 25; j++ {
			pool.Resize(2 + j%3)
			_ = pool.Stats()
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()

	pool.Close()
	_ = pool.Stats()
}
