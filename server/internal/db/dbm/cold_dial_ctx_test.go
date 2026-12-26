package dbm

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"mayfly-go/internal/db/dbm/dbi"
)

// startSilentEndpoint 起一个只接受 TCP、永远不回任何报文的端点。
// 这是「对端假死」的最小真实形态：拨号成功、握手永远等不到响应
func startSilentEndpoint(t *testing.T) int {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	// 必须持有已接受的连接：net.Conn 有 finalizer，丢掉引用会被提前关闭，
	// 握手会以 EOF 立刻结束，用例就验证不到「静默」这条路径
	var mu sync.Mutex
	var held []net.Conn
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, conn := range held {
			_ = conn.Close()
		}
	})

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()

	return ln.Addr().(*net.TCPAddr).Port
}

// TestDbInfoConnHonorsCtxBudget 建连（拨号 + 握手 + 首次探活）必须吃调用方 ctx。
//
// 与下一条不同：这里直接调 dbi.DbInfo.Conn，不经过连接池的 select 兜底，
// 锁的是「工厂内部真的把 ctx 用起来了」（拨号/探活不回退到 Background）
func TestDbInfoConnHonorsCtxBudget(t *testing.T) {
	port := startSilentEndpoint(t)
	dbInfo := &dbi.DbInfo{
		DbCode:   "dbname_1",
		Type:     "mysql",
		Host:     "127.0.0.1",
		Port:     port,
		Username: "audit",
		Password: "secret",
		Database: "cold_dial_ctx",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()

	start := time.Now()
	conn, err := dbInfo.Conn(ctx, dbi.GetBackend(dbInfo.Type))
	elapsed := time.Since(start)

	if err == nil {
		_ = conn.Close()
		t.Fatal("对端静默时建连必须失败")
	}
	// 不回退到 Background 的话会在预算附近返回；回退则要等驱动拨号超时（8s）
	if elapsed > 2*time.Second {
		t.Fatalf("建连必须按 ctx 预算返回，实际等待 %v", elapsed)
	}
}

// TestGetDbConnColdDialHonorsCtxBudget 冷池拨号（含握手）必须落在调用方 ctx 预算内。
//
// 这条锁住线上事故的核心成因：exec-sql 的 60s 预算原先只在真正执行时生效，
// 而「取连接」走的是 context.Background() 且连接池不感知 ctx——拨号挂住时请求
// 只能等到内核 TCP 放弃（实测 478~530s），期间会话与连接一直被占着
func TestGetDbConnColdDialHonorsCtxBudget(t *testing.T) {
	const instanceCode = "inst_cold_dial"
	const dbCode = "dbname_987654"
	const database = "cold_dial_ctx"
	defer CloseDb(dbCode)

	port := startSilentEndpoint(t)
	getDbInfo := func(context.Context) (*dbi.DbInfo, error) {
		return &dbi.DbInfo{
			DbCode:   dbCode,
			Type:     "mysql",
			Host:     "127.0.0.1",
			Port:     port,
			Username: "audit",
			Password: "secret",
			Database: database,
		}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := GetDbConn(ctx, instanceCode, dbCode, "fp", database, getDbInfo)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("对端静默时建连必须失败")
	}
	// 预算 500ms；给足调度与收尾余量，但绝不能等到驱动拨号超时（8s）或更久
	if elapsed > 3*time.Second {
		t.Fatalf("冷池拨号必须按 ctx 预算返回，实际等待 %v", elapsed)
	}
}

// TestGetDbConnRetryUsesCurrentCallerCtx 建池失败后池对象仍留在池组里且缓存为空，
// 后续重试复用建池时的旧工厂。工厂回调必须吃「本次取连接方」的 ctx：
// 若回调闭包捕获首个请求的 ctx，首个请求结束后它被取消，
// 重试就会在回调的首条查询上立即报 context canceled，把真实建连错误盖掉。
func TestGetDbConnRetryUsesCurrentCallerCtx(t *testing.T) {
	const instanceCode = "inst_stale_ctx"
	const dbCode = "dbname_stale_ctx"
	const database = "stale_ctx"
	defer CloseDb(dbCode)

	type ctxKey struct{}
	firstCtx, cancelFirst := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "first"))
	var seen []any
	getDbInfo := func(ctx context.Context) (*dbi.DbInfo, error) {
		seen = append(seen, ctx.Value(ctxKey{}))
		// 模拟真实回调里用 ctx 查库：ctx 已取消时 IO 之前就会返回 context canceled
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("database unreachable")
	}

	// 首轮：池已注册但工厂失败（如库不可达），缓存为空
	if _, err := GetDbConn(firstCtx, instanceCode, dbCode, "fp", database, getDbInfo); err == nil {
		t.Fatal("首轮建连应失败")
	}
	connId := dbi.GetDbConnId(dbCode, "fp", database)
	firstPool, ok := poolGroup.Get(connId)
	if !ok {
		t.Fatal("首轮失败后连接池对象应留在池组中供重试复用")
	}
	if !slices.Contains(dbi.GetConnIdsByInstance(instanceCode), connId) {
		t.Fatal("建池即应登记实例反向索引，否则实例级回收无法回收空池")
	}
	// 首轮请求结束，请求 ctx 取消
	cancelFirst()

	// 重试：新的请求 ctx 仍有效，应拿到真实建连错误而不是 context canceled
	retryCtx := context.WithValue(context.Background(), ctxKey{}, "retry")
	_, err := GetDbConn(retryCtx, instanceCode, dbCode, "fp", database, getDbInfo)
	if retryPool, ok := poolGroup.Get(connId); !ok || retryPool != firstPool {
		t.Fatal("重试必须复用首轮建池的工厂实例，否则本用例未覆盖旧工厂路径")
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("重试吃到了首轮已取消的 ctx，报 context canceled 而非真实错误: %v", err)
	}
	if err == nil || err.Error() != "database unreachable" {
		t.Fatalf("重试应返回真实建连错误，实际: %v", err)
	}
	if len(seen) != 2 || seen[0] != "first" || seen[1] != "retry" {
		t.Fatalf("工厂回调应依次收到本次取连接方的 ctx，实际: %v", seen)
	}

	// 建连失败的空池从未登记过连接，CloseDb 也必须按池键前缀把它回收掉，并同步收敛索引
	CloseDb(dbCode)
	if _, ok := poolGroup.Get(connId); ok {
		t.Fatal("CloseDb 必须回收从未建成过连接的空池")
	}
	if slices.Contains(dbi.GetConnIdsByInstance(instanceCode), connId) {
		t.Fatal("CloseDb 必须同步摘除实例反向索引中的空池登记")
	}
}

// TestCloseInstanceConnsClosesEmptyPool 从未建成过连接的空池也必须能被实例级回收。
// 实例保存/删除触发的是 CloseInstanceConns(instanceCode)，它只认实例反向索引；
// 因此建池时就应登记索引，不能等到连接真正建成才登记。
func TestCloseInstanceConnsClosesEmptyPool(t *testing.T) {
	const instanceCode = "inst_empty_pool"
	const dbCode = "dbname_empty_pool"
	const database = "empty_pool"
	defer CloseDb(dbCode)

	if _, err := GetDbConn(context.Background(), instanceCode, dbCode, "fp", database, func(context.Context) (*dbi.DbInfo, error) {
		return nil, errors.New("database unreachable")
	}); err == nil {
		t.Fatal("建连应失败")
	}
	connId := dbi.GetDbConnId(dbCode, "fp", database)
	if _, ok := poolGroup.Get(connId); !ok {
		t.Fatal("首轮失败后连接池对象应留在池组中")
	}

	CloseInstanceConns(instanceCode)
	if _, ok := poolGroup.Get(connId); ok {
		t.Fatal("CloseInstanceConns 必须回收从未建成过连接的空池")
	}
}
