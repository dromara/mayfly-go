package mcm

import (
	"os"
	"strings"
	"testing"
)

// TestDeleteCliClosesByMachineCodePrefix 关客户端池必须按机器 code 前缀直接关，
// 不得靠遍历各池并把连接取出来反查归属：池里恰好为空时取不到连接，那个 key 就漏关了
func TestDeleteCliClosesByMachineCodePrefix(t *testing.T) {
	src, err := os.ReadFile("client_cache.go")
	if err != nil {
		t.Fatalf("read client_cache.go: %v", err)
	}
	body := string(src)

	start := strings.Index(body, "func DeleteCli(")
	if start == -1 {
		t.Fatal("DeleteCli 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}
	for _, forbidden := range []string{"AllPool(", "WithGetNoNewConn", ".Get("} {
		if strings.Contains(fn, forbidden) {
			t.Fatalf("DeleteCli 不得通过遍历池/取连接反查归属（命中 %s）", forbidden)
		}
	}
	if !strings.Contains(fn, "poolGroup.CloseByPrefix(CliPoolKey(machineCode") {
		t.Fatal("DeleteCli 必须按机器 code 前缀关闭 Cli 池")
	}
	if !strings.Contains(fn, "CloseSshTunnelMachineByCode(machineCode)") {
		t.Fatal("DeleteCli 必须同时回收该机器的隧道池")
	}
}
