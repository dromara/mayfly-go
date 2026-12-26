package application

import (
	"context"

	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/mongo/domain/entity"
	"mayfly-go/internal/mongo/mgm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

type Mongo interface {
	// GetMongoConn 获取mongo连接实例
	GetMongoConn(ctx context.Context, code string) (*mgm.MongoConn, error)
}

type mongoAppImpl struct {
	resourceApp         resourceapp.Resource    `inject:"T"`
	tagTreeApp          tagapp.TagTreeReader    `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
}

var _ Mongo = (*mongoAppImpl)(nil)

// GetMongoConn 按资源 code 获取连接。
//
// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权；
// 连接池按 (资源 code, 连接配置指纹) 组键，改名/改备注/改自定义属性不重建连接。
// 授权凭证可选：未绑定凭证时匿名连接，凭证读取/解密失败必须中断而不是降级匿名。
func (d *mongoAppImpl) GetMongoConn(ctx context.Context, code string) (*mgm.MongoConn, error) {
	if err := d.accessApp.CheckByCode(ctx, consts.ResourceTypeMongo, code); err != nil {
		return nil, err
	}
	snap, err := d.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeMongo, code)
	if err != nil {
		return nil, err
	}
	me, err := entity.NewMongo(snap)
	if err != nil {
		return nil, err
	}
	ac, err := d.resourceAuthCertApp.FindResourceAuthCert(ctx, tagentity.TagTypeMongo, code)
	if err != nil {
		return nil, err
	}
	fp := resourceapp.Fingerprint(snap, ac)
	codePaths, err := d.tagTreeApp.ListTagPathByTypeAndCode(ctx, consts.ResourceTypeMongo, code)
	if err != nil {
		return nil, err
	}
	return mgm.GetMongoConn(ctx, code, fp, func() (*mgm.MongoInfo, error) {
		return me.ToMongoInfo(ac, fp, codePaths...), nil
	})
}
