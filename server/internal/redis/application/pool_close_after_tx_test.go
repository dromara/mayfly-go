package application

import (
	"os"
	"strings"
	"testing"
)

// TestPoolCloseAfterTxCommit 删改资源时的关池必须排在事务提交成功之后：
// 事务失败时配置未变，提前拆池会让在跑的会话与派生请求白白重建连接
func TestPoolCloseAfterTxCommit(t *testing.T) {
	src, err := os.ReadFile("redis.go")
	if err != nil {
		t.Fatalf("read redis.go: %v", err)
	}
	body := string(src)

	for _, sig := range []string{"func (r *redisAppImpl) SaveRedis(", "func (r *redisAppImpl) Delete("} {
		start := strings.Index(body, sig)
		if start == -1 {
			t.Fatalf("%s 应存在", sig)
		}
		fn := body[start:]
		if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
			fn = fn[:end+1]
		}
		closePos := strings.Index(fn, "closeRedisConnPools(")
		if closePos == -1 {
			t.Fatalf("%s 必须回收该资源的连接池", sig)
		}
		txPos := strings.LastIndex(fn, ".Tx(")
		if txPos == -1 || txPos > closePos {
			t.Fatalf("%s 的关池必须排在事务提交之后（txPos=%d, closePos=%d）", sig, txPos, closePos)
		}
	}
	if !strings.Contains(body, "rdm.CloseConn(") {
		t.Fatal("closeRedisConnPools 必须实际关闭连接池")
	}
}
