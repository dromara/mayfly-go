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

// 从缓存中获取客户端信息，不存在则回调获取机器信息函数，并新建。
//   - 机器的授权凭证名
func GetMachineCli(ctx context.Context, authCertName string, getMachine func(string) (*MachineInfo, error)) (*Cli, error) {
	pool, err := poolGroup.GetCachePool(authCertName, func(ctx context.Context) (*Cli, error) {
		mi, err := getMachine(authCertName)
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

// DeleteCli 关闭该机器名下的缓存客户端与隧道。
//
// authCertNames 是该机器名下全部授权凭证名：Cli 池的 key 就是凭证名，清单由调用方从资源
// 凭证关系取来（事实清单）。不再遍历各池并把连接取出来读 Info.Id 反查归属——池里恰好为空时
// 取不到连接，那个 key 就漏关了
func DeleteCli(machineId uint64, authCertNames ...string) {
	for _, ac := range authCertNames {
		if ac == "" {
			continue
		}
		if err := poolGroup.Close(ac); err != nil {
			logx.Errorf("[machine] close cli pool[%s] failed: %v", ac, err)
		}
	}
	// 删除隧道
	if err := tunnelPoolGroup.Close(fmt.Sprintf("machine-tunnel-%d", machineId)); err != nil {
		logx.Errorf("[machine] close tunnel pool[%d] failed: %v", machineId, err)
	}
}
