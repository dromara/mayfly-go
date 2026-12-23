package application

import (
	"context"
	"mayfly-go/internal/milvus/domain/entity"
	"mayfly-go/internal/milvus/mvm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"time"
)

// 资源注册：milvus 类型（host 为 host:port；database 为内置 extra 属性；凭证必填）
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeMilvus,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHost, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrSshTunnelMachineCode},
		Attrs: []resourceapp.AttrDef{
			{Key: "database", Label: "milvus.database", DataType: resentity.AttrTypeString, Group: "conn", MaxLen: 100},
		},
		Capabilities: resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	},
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return milvusConnTester{} }),
		resourceapp.WithPoolEvictListener(closeMilvusPools),
	)
}

// milvusConnTester milvus 连接测试：按凭证建连并列出数据库
type milvusConnTester struct{}

func (milvusConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	me, err := entity.NewMilvus(r.ToSnapshot())
	if err != nil {
		return milvusConnFailResult(start, r.Host, err), nil
	}
	mi := me.ToMilvusInfo(ac, "", "")
	conn, err := mi.Conn()
	if err != nil {
		return milvusConnFailResult(start, r.Host, err), nil
	}
	// 测试连接是独立建连（非缓存池），用完必须关闭，否则每次测试都会漏一个 gRPC 客户端
	defer conn.Close()
	if _, err := conn.ListDatabases(); err != nil {
		return milvusConnFailResult(start, r.Host, err), nil
	}
	details := []resourceapp.DiagnosticItem{
		{Key: "endpoint", Label: "endpoint", Value: r.Host, Status: "ok"},
		{Key: "database", Label: "database", Value: mi.Database, Status: "ok"},
	}
	if conn.Version != "" {
		details = append(details, resourceapp.DiagnosticItem{Key: "version", Label: "version", Value: conn.Version, Status: "ok"})
	}
	return resourceapp.ConnTestOK(start, details...), nil
}

func milvusConnFailResult(start time.Time, host string, err error) *resourceapp.ConnTestResult {
	return resourceapp.ConnTestFail(start, err,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: host, Status: "error"},
	)
}

// closeMilvusPools 提交后回收该资源的全部连接池（含旧指纹池与各库连接）
func closeMilvusPools(code string) {
	mvm.CloseResourceConns(code)
}
