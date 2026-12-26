package mcm

import (
	"context"
	"fmt"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
)

var (
	poolGroup = pool.NewPoolGroup[*Cli]()
)

// CliPoolKey 客户端连接池键：机器 code + 连接配置指纹。
// 改名/改备注/改自定义属性不换指纹、不重建连接；连接字段或凭证变化才换键。
func CliPoolKey(machineCode, fingerprint string) string {
	return fmt.Sprintf("machine-cli-%s-%s", machineCode, fingerprint)
}

// GetMachineCli 按 (机器 code, 连接配置指纹) 获取缓存客户端，不存在则回调获取机器信息并新建。
//
// getMachine 必须使用回调入参 ctx（本次取连接方的请求上下文）：池会按 key 长期复用建池时的工厂，
// 捕获外层首个请求的 ctx 会在该请求结束后被取消，后续重试时回调里的查询会立刻报 context canceled
func GetMachineCli(ctx context.Context, machineCode, fingerprint string, getMachine func(ctx context.Context) (*MachineInfo, error)) (*Cli, error) {
	pool, err := poolGroup.GetCachePool(CliPoolKey(machineCode, fingerprint), func(ctx context.Context) (*Cli, error) {
		mi, err := getMachine(ctx)
		if err != nil {
			return nil, err
		}
		return mi.Conn(ctx)
	})

	if err != nil {
		return nil, err
	}
	// 从连接池中获取一个可用的连接
	return pool.Get(ctx)
}

// DeleteCli 关闭该机器名下的全部缓存客户端与隧道。
//
// 池键以机器 code 为前缀，按前缀一次性回收该机器全部指纹对应的连接池（含旧指纹池）；
// 不再遍历各池取连接反查归属——池里恰好为空时取不到连接，那个 key 就漏关了。
func DeleteCli(machineCode string) {
	if machineCode == "" {
		return
	}
	closed := poolGroup.CloseByPrefix(CliPoolKey(machineCode, ""))
	tunnels := CloseSshTunnelMachineByCode(machineCode)
	if closed > 0 || tunnels > 0 {
		logx.Infof("[machine] closed %d cli pool(s) and %d tunnel pool(s) of machine[%s]", closed, tunnels, machineCode)
	}
}
