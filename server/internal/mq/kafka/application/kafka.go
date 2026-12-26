package application

import (
	"context"

	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/mq/kafka/domain/entity"
	"mayfly-go/internal/mq/kafka/kfm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

type Kafka interface {
	// GetKafkaConn 获取Kafka连接实例
	GetKafkaConn(ctx context.Context, code string) (*kfm.KafkaConn, error)
}

type kafkaAppImpl struct {
	resourceApp         resourceapp.Resource    `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
}

var _ Kafka = (*kafkaAppImpl)(nil)

// GetKafkaConn 按资源 code 获取连接。
//
// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权；
// 连接池按 (资源 code, 连接配置指纹) 组键，改名/改备注/改自定义属性不重建连接。
// 授权凭证可选：未绑定凭证时匿名连接，凭证读取/解密失败必须中断而不是降级匿名。
func (d *kafkaAppImpl) GetKafkaConn(ctx context.Context, code string) (*kfm.KafkaConn, error) {
	if err := d.accessApp.CheckByCode(ctx, consts.ResourceTypeMqKafka, code); err != nil {
		return nil, err
	}
	snap, err := d.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeMqKafka, code)
	if err != nil {
		return nil, err
	}
	me, err := entity.NewKafka(snap)
	if err != nil {
		return nil, err
	}
	ac, err := d.resourceAuthCertApp.FindResourceAuthCert(ctx, tagentity.TagTypeMqKafka, code)
	if err != nil {
		return nil, err
	}
	fp := resourceapp.Fingerprint(snap, ac)
	return kfm.GetKafkaConn(ctx, code, fp, func() (*kfm.KafkaInfo, error) {
		return me.ToKafkaInfo(ac, fp), nil
	})
}
