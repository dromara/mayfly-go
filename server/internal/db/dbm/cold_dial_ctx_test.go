package dbm

import (
	"context"
	"net"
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
	const dbCode = "dbname_987654"
	const database = "cold_dial_ctx"
	defer CloseDb(dbCode)

	port := startSilentEndpoint(t)
	getDbInfo := func() (*dbi.DbInfo, error) {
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
	_, err := GetDbConn(ctx, dbCode, "fp", database, getDbInfo)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("对端静默时建连必须失败")
	}
	// 预算 500ms；给足调度与收尾余量，但绝不能等到驱动拨号超时（8s）或更久
	if elapsed > 3*time.Second {
		t.Fatalf("冷池拨号必须按 ctx 预算返回，实际等待 %v", elapsed)
	}
}
