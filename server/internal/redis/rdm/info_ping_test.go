package rdm

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// TestPingWithBudgetBoundsSilentPeer standalone/sentinel 为兼容 SSH 通道把 ReadTimeout 设成 -1，
// 对端接受连接后不说话时这次 Ping 的读没有上界；而它跑在连接池的建连协程里，
// 会连协程带连接一起漏。pingWithBudget 必须在预算内返回，并关掉客户端让阻塞读退出
func TestPingWithBudgetBoundsSilentPeer(t *testing.T) {
	budget := 300 * time.Millisecond

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()

	accepted := make(chan net.Conn, 1)
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			// 只接受、不回任何字节（模拟对端假死）
			select {
			case accepted <- conn:
			default:
				_ = conn.Close()
			}
		}
	}()

	cli := redis.NewClient(&redis.Options{
		Addr:         ln.Addr().String(),
		ReadTimeout:  -1, // 复现 SSH 通道上的配置：读没有超时
		WriteTimeout: -1,
		DialTimeout:  time.Second,
	})
	defer cli.Close()

	start := time.Now()
	if err := pingWithBudget(cli, budget); err == nil {
		t.Fatal("对端静默时探活必须失败")
	}
	if elapsed := time.Since(start); elapsed > 3*budget {
		t.Fatalf("探活必须在预算内返回，实际等待 %v（预算 %v）", elapsed, budget)
	}

	// 超时后客户端应被关闭：对端读到 EOF，卡住的读协程才能真正退出
	select {
	case conn := <-accepted:
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		// 先把客户端发来的 PING 报文读完，再等 EOF
		buf := make([]byte, 256)
		for {
			_, readErr := conn.Read(buf)
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				t.Fatalf("探活超时后必须关闭客户端连接（对端应读到 EOF），实际: %v", readErr)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("客户端根本没有建立连接")
	}
}
