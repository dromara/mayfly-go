package application

import (
	"context"
	"mayfly-go/internal/docker/dkm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"time"
)

// 资源注册：容器类型（无凭证、无内置扩展属性；启停为全类型统一能力）
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeContainer,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHost},
		IdentityAttrs: []string{resourceapp.AttrHost},
		Capabilities:  resourceapp.Capabilities{UsesAuthCert: false},
	},
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return containerConnTester{} }),
		resourceapp.WithPoolEvictListener(closeContainerPools),
	)
}

// containerConnTester 容器连接测试：按地址建立 Docker 客户端并 Ping
type containerConnTester struct{}

func (containerConnTester) TestConn(ctx context.Context, r *resentity.Resource, _ *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	cli, err := dkm.NewClient(&dkm.ContainerServer{Code: r.Code, Addr: r.Host})
	if err != nil {
		return containerTestResult(start, r.Host, err), nil
	}
	defer cli.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := cli.PingContext(pingCtx); err != nil {
		return containerTestResult(start, r.Host, err), nil
	}
	return resourceapp.ConnTestOK(start,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: displayContainerAddr(r.Host), Status: "ok"},
	), nil
}

func containerTestResult(start time.Time, host string, err error) *resourceapp.ConnTestResult {
	return resourceapp.ConnTestFail(start, err,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: displayContainerAddr(host), Status: "error"},
	)
}

func displayContainerAddr(host string) string {
	if host == "" {
		return dkm.DefaultServer
	}
	return host
}
