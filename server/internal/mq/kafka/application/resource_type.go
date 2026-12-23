package application

import (
	"context"
	"mayfly-go/internal/mq/kafka/domain/entity"
	"mayfly-go/internal/mq/kafka/kfm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"time"
)

// 资源注册：kafka 类型（host 为 broker 地址列表；账号口令改由授权凭证承载；saslMechanism 为内置 extra 属性）
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeMqKafka,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHost, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrSshTunnelMachineCode},
		Attrs: []resourceapp.AttrDef{
			{Key: "saslMechanism", Label: "saslMechanism", DataType: resentity.AttrTypeString, Group: "conn", MaxLen: 32},
		},
		Capabilities: resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: false},
	},
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return kafkaConnTester{} }),
		resourceapp.WithPoolEvictListener(closeKafkaPools),
	)
}

// kafkaConnTester kafka 连接测试：建连并拉取 topic 列表验证可用性
type kafkaConnTester struct{}

func (kafkaConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	me, err := entity.NewKafka(r.ToSnapshot())
	if err != nil {
		return kafkaConnFailResult(start, r.Host, err), nil
	}
	info := me.ToKafkaInfo(ac, "")
	conn, err := info.Conn()
	if err != nil {
		return kafkaConnFailResult(start, r.Host, err), nil
	}
	// 测试连接是独立建连（非缓存池），用完必须关闭，否则每次测试都会漏一个客户端
	defer conn.Close()

	if _, err := conn.GetTopics(); err != nil {
		return kafkaConnFailResult(start, r.Host, err), nil
	}
	authMode := "anonymous"
	if ac != nil && ac.Username != "" {
		authMode = "sasl"
	}
	return resourceapp.ConnTestOK(start,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: r.Host, Status: "ok"},
		resourceapp.DiagnosticItem{Key: "auth", Label: "auth", Value: authMode, Status: "ok"},
	), nil
}

func kafkaConnFailResult(start time.Time, hosts string, err error) *resourceapp.ConnTestResult {
	return resourceapp.ConnTestFail(start, err,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: hosts, Status: "error"},
	)
}

// closeKafkaPools 提交后回收该资源的全部连接池与消费者组客户端（含旧指纹池）
func closeKafkaPools(code string) {
	kfm.CloseResourceConns(code)
}
