package application

import (
	"context"
	"mayfly-go/internal/es/domain/entity"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"time"
)

// 资源注册：es 类型（variant: http/https；network/version 为内置 extra 属性；凭证可空）
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeEsInstance,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHostPort, resourceapp.AttrSetVariant, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrPort, resourceapp.AttrSshTunnelMachineCode},
		Variants: []resourceapp.VariantDef{
			{Value: "http", Label: "es.http", Default: true},
			{Value: "https", Label: "es.https"},
		},
		Attrs: []resourceapp.AttrDef{
			{Key: "network", Label: "es.network", DataType: resentity.AttrTypeString, Group: "conn", MaxLen: 64},
			{Key: "version", Label: "es.version", DataType: resentity.AttrTypeString, Group: "conn", MaxLen: 50},
		},
		Capabilities: resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: false},
	},
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return esConnTester{} }),
		resourceapp.WithPoolEvictListener(closeEsPools),
	)
}

// esConnTester es 连接测试：按协议与凭证建连并 ping，成功时回填版本信息
type esConnTester struct{}

func (esConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	instance, err := entity.NewEsInstance(r.ToSnapshot())
	if err != nil {
		return resourceapp.ConnTestFail(start, err), nil
	}
	ei := buildEsInfo(instance, ac)
	conn, res, err := ei.Conn(ctx)
	if err != nil {
		return resourceapp.ConnTestFail(start, err), nil
	}
	// 测试连接是独立建连（非缓存池），用完必须关闭以释放 ssh 隧道引用
	_ = conn.Close()

	details := []resourceapp.DiagnosticItem{
		{Key: "endpoint", Label: "endpoint", Value: ei.OriginUrl, Status: "ok"},
	}
	if version, ok := res["version"].(map[string]any); ok {
		if num, ok := version["number"].(string); ok && num != "" {
			details = append(details, resourceapp.DiagnosticItem{Key: "version", Label: "version", Value: num, Status: "ok"})
		}
	}
	if clusterName, ok := res["cluster_name"].(string); ok && clusterName != "" {
		details = append(details, resourceapp.DiagnosticItem{Key: "cluster", Label: "cluster", Value: clusterName, Status: "ok"})
	}
	return resourceapp.ConnTestOK(start, details...), nil
}
