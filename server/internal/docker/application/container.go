package application

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/docker/dkm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/logx"
)

// Container 容器资源应用服务：资源的增删改查/启停/列表由资源模块统一提供，
// 本模块只保留运行期能力（按 code 获取连接客户端、连接测试与连接池回收）。
type Container interface {
	// GetContainerCli 按资源 code 获取 Docker 客户端（含数据权限校验）
	GetContainerCli(ctx context.Context, code string) (*dkm.Client, error)
}

type containerAppImpl struct {
	resourceApp resourceapp.Resource `inject:"T"`
	accessApp   accessapp.Access     `inject:"T"`
}

var _ Container = (*containerAppImpl)(nil)

func (c *containerAppImpl) GetContainerCli(ctx context.Context, code string) (*dkm.Client, error) {
	// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权
	if err := c.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeContainer), code); err != nil {
		return nil, err
	}
	snap, err := c.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeContainer, code)
	if err != nil {
		return nil, err
	}
	return dkm.GetCli(ctx, code, resourceapp.Fingerprint(snap), func() (*dkm.ContainerServer, error) {
		return &dkm.ContainerServer{Code: code, Addr: snap.Host}, nil
	})
}

// closeContainerPools 回收资源的全部连接池（旧指纹池即使关闭失败也不会再被新请求命中）
func closeContainerPools(code string) {
	if n := dkm.CloseResource(code); n > 0 {
		logx.Infof("[docker] closed %d container pool(s) for resource %s", n, code)
	}
}
