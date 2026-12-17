package pool

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingPool 只用于验证 PoolGroup 的关闭语义：能记录 Close 次数，也能让关闭挂住
type countingPool struct {
	closeCalls atomic.Int32
	blockClose chan struct{} // 非 nil 时 Close 会阻塞直到该通道被关闭
}

func (p *countingPool) Get(context.Context, ...GetOption) (*mockConn, error) {
	return newMockConn(1), nil
}

func (p *countingPool) Put(*mockConn) error { return nil }

func (p *countingPool) Close() {
	if p.blockClose != nil {
		<-p.blockClose
	}
	p.closeCalls.Add(1)
}

func (p *countingPool) Resize(int) {}

func (p *countingPool) Stats() PoolStats { return PoolStats{} }

// TestPoolGroupCloseSingleOwner 同一个池只能被关闭一次。
//
// 取池与摘除必须是单步（LoadAndDelete）：两步之间的并发 Close 会让同一个池被
// 两个协程同时关闭，对 CachePool 即 close(closeCh) 执行两次 → panic 带走进程
func TestPoolGroupCloseSingleOwner(t *testing.T) {
	group := NewPoolGroup[*mockConn]()
	cp := &countingPool{}
	if _, err := group.GetOrCreate("k", func() Pool[*mockConn] { return cp }); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = group.Close("k")
		}()
	}
	wg.Wait()
	// 关闭是异步的：等所有关闭协程收尾后再断言次数，才能区分「一次」和「并发多次」
	if err := group.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("关闭协程应能收尾: %v", err)
	}

	if got := cp.closeCalls.Load(); got != 1 {
		t.Fatalf("同一个池必须只被关闭一次，实际: %d", got)
	}
	if len(group.AllPool()) != 0 {
		t.Fatalf("关闭后注册表应为空，实际仍有 %d 个池", len(group.AllPool()))
	}
	if got := group.CloseTimeoutCount(); got != 0 {
		t.Fatalf("正常关闭不应计入超时，实际: %d", got)
	}
}

// TestPoolGroupCloseTimeoutCountedAndNonBlocking 关闭卡住时必须立刻返回、计入超时次数，
// 且不得为了打印诊断而做全量 goroutine 快照（那次快照会 stopTheWorld，把故障放大）。
func TestPoolGroupCloseTimeoutCountedAndNonBlocking(t *testing.T) {
	old := CloseTimeout
	CloseTimeout = 60 * time.Millisecond
	defer func() { CloseTimeout = old }()

	group := NewPoolGroup[*mockConn]()
	cp := &countingPool{blockClose: make(chan struct{})}
	if _, err := group.GetOrCreate("k", func() Pool[*mockConn] { return cp }); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	if err := group.Close("k"); err != nil {
		t.Fatalf("Close 不应返回错误: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Close 必须立即返回（关闭动作在后台进行），实际等待 %v", elapsed)
	}

	waitUntil(t, 2*time.Second, func() bool { return group.CloseTimeoutCount() == 1 }, "关闭超时必须被计数")

	// 关闭还挂着的池已经从注册表摘除：同 key 重新获取必须是新建的池，
	// 不能把半关闭状态的旧池交回去（否则新请求会踩上正在关闭的连接）
	recreated := false
	if _, err := group.GetOrCreate("k", func() Pool[*mockConn] {
		recreated = true
		return &countingPool{}
	}); err != nil {
		t.Fatal(err)
	}
	if !recreated {
		t.Fatal("关闭后同 key 必须重新建池，不能复活正在关闭的旧池")
	}

	// 放行卡住的关闭，确认收尾协程都能退出
	close(cp.blockClose)
	if err := group.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("关闭协程应能收尾: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool { return cp.closeCalls.Load() == 1 }, "挂住的池最终也必须只关闭一次")
}

// TestBoundedCloseReportsTimeout 关闭动作超预算时必须明确返回 ErrCloseTimeout，
// 而不是让调用方无声挂住（线上曾把整个池的回收拖到 10s 超时）
func TestBoundedCloseReportsTimeout(t *testing.T) {
	old := ConnCloseTimeout
	ConnCloseTimeout = 50 * time.Millisecond
	defer func() { ConnCloseTimeout = old }()

	block := make(chan struct{})
	defer close(block)

	start := time.Now()
	err := BoundedClose(func() error {
		<-block
		return nil
	})
	if err != ErrCloseTimeout {
		t.Fatalf("超预算的关闭必须返回 ErrCloseTimeout，实际: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("必须按预算返回，实际等待 %v", elapsed)
	}
}

// TestBoundedCloseReturnsCloseError 关闭自身失败时原样返回，不能被超时语义吞掉
func TestBoundedCloseReturnsCloseError(t *testing.T) {
	want := context.DeadlineExceeded
	if err := BoundedClose(func() error { return want }); err != want {
		t.Fatalf("关闭错误必须原样返回，实际: %v", err)
	}
}

// TestPoolGroupCloseDuringCreateDoesNotLeakPool 建池工厂耗时期间发生 Close：
// 建好的新池不能写进注册表（那会成了无人回收的孤儿池），必须当场作废并重来
func TestPoolGroupCloseDuringCreateDoesNotLeakPool(t *testing.T) {
	group := NewPoolGroup[*mockConn]()

	entered := make(chan struct{})
	release := make(chan struct{})
	var built []*countingPool
	factory := func() Pool[*mockConn] {
		p := &countingPool{}
		built = append(built, p) // 工厂在 singleflight 内串行调用，无需加锁
		if len(built) == 1 {
			close(entered)
			<-release
		}
		return p
	}

	done := make(chan Pool[*mockConn], 1)
	errCh := make(chan error, 1)
	go func() {
		p, err := group.GetOrCreate("k", factory)
		if err != nil {
			errCh <- err
			return
		}
		done <- p
	}()

	<-entered
	// 建池还未落地时关闭：此时注册表里拿不到它
	if err := group.Close("k"); err != nil {
		t.Fatal(err)
	}
	close(release)

	select {
	case err := <-errCh:
		t.Fatalf("建池期间的关闭应触发重来并成功: %v", err)
	case p := <-done:
		if len(built) != 2 {
			t.Fatalf("Close 后必须重建，工厂调用次数应为 2，实际 %d", len(built))
		}
		if p != built[1] {
			t.Fatal("必须返回关闭之后新建的池")
		}
		if got, ok := group.Get("k"); !ok || got != p {
			t.Fatal("注册表里应是新池")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("建池与关闭交错后 GetOrCreate 未返回")
	}

	// 第一个池属于已作废配置，必须被异步回收
	if err := group.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("作废池的回收协程应能收尾: %v", err)
	}
	if got := built[0].closeCalls.Load(); got != 1 {
		t.Fatalf("被关闭打断的旧池必须被回收一次，实际 %d", got)
	}

	_ = group.Close("k")
	if err := group.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("关闭新池失败: %v", err)
	}
}

// panicOnClosePool 关闭时 panic 的池：验证异步关闭协程的 panic 兼底
type panicOnClosePool struct {
	countingPool
}

func (p *panicOnClosePool) Close() {
	panic("close boom")
}

// TestPoolGroupClosePanicDoesNotCrashOrWaitTimeout 关闭动作 panic 不得带走进程，
// 也不能让外层空等满 CloseTimeout（内层 panic 时必须关闭 done）
func TestPoolGroupClosePanicDoesNotCrashOrWaitTimeout(t *testing.T) {
	old := CloseTimeout
	CloseTimeout = 5 * time.Second
	defer func() { CloseTimeout = old }()

	group := NewPoolGroup[*mockConn]()
	if _, err := group.GetOrCreate("k", func() Pool[*mockConn] { return &panicOnClosePool{} }); err != nil {
		t.Fatal(err)
	}

	if err := group.Close("k"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := group.WaitForClose(time.Second); err != nil {
		t.Fatalf("panic 后收尾协程不得空等满 CloseTimeout: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("panic 后应立即收尾，实际等待 %v", elapsed)
	}
	if got := group.CloseTimeoutCount(); got != 0 {
		t.Fatalf("panic 不应被计成关闭超时，实际计数 %d", got)
	}
}

// TestPoolGroupCloseIfMatch 身份核验：只有 key 当前指向的池才允许被它自己提请关闭
func TestPoolGroupCloseIfMatch(t *testing.T) {
	group := NewPoolGroup[*mockConn]()
	current := &countingPool{}
	group.poolGroup.Store("k", current)

	stale := &countingPool{}
	if group.CloseIfMatch("k", stale) {
		t.Fatal("stale 不是注册表里的池，不得关掉当前池")
	}
	if _, ok := group.Get("k"); !ok {
		t.Fatal("误关后注册表里应仍是当前池")
	}
	if stale.closeCalls.Load() != 0 {
		t.Fatal("stale 不应被关闭")
	}

	if !group.CloseIfMatch("k", current) {
		t.Fatal("当前池提请关闭应生效")
	}
	if _, ok := group.Get("k"); ok {
		t.Fatal("关闭后注册表不应再有该 key")
	}
	if err := group.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("关闭协程应收尾: %v", err)
	}
	if current.closeCalls.Load() != 1 {
		t.Fatalf("当前池必须被关闭一次，实际 %d", current.closeCalls.Load())
	}
}

// TestPoolGroupCloseIfMatchEmptyKey CloseIfMatch 对空 key / nil 池必须直接放弃
func TestPoolGroupCloseIfMatchEmptyKey(t *testing.T) {
	group := NewPoolGroup[*mockConn]()
	if group.CloseIfMatch("", &countingPool{}) {
		t.Fatal("空 key 不得关闭任何池")
	}
	if group.CloseIfMatch("k", nil) {
		t.Fatal("nil 池不得发起关闭")
	}
}

// TestPoolGroupWaitForCloseReportsTimeout 关闭尚未收尾时 WaitForClose 必须按时报超时
// （而不是无限等下去）；收尾完成后应能重新正常返回
func TestPoolGroupWaitForCloseReportsTimeout(t *testing.T) {
	group := NewPoolGroup[*mockConn]()
	block := make(chan struct{})
	cp := &countingPool{blockClose: block}
	if _, err := group.GetOrCreate("k", func() Pool[*mockConn] { return cp }); err != nil {
		t.Fatal(err)
	}
	if err := group.Close("k"); err != nil {
		t.Fatal(err)
	}

	if err := group.WaitForClose(20 * time.Millisecond); err == nil {
		t.Fatal("关闭未完成时 WaitForClose 应报超时")
	}

	close(block)
	if err := group.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("关闭收尾后 WaitForClose 应正常返回: %v", err)
	}
}
