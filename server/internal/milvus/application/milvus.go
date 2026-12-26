package application

import (
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/milvus/domain/entity"
	"mayfly-go/internal/milvus/mvm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
)

type Milvus interface {
	// GetMilvusConn 获取Milvus连接实例
	GetMilvusConn(rc *req.Ctx) (*mvm.MilvusConn, error)
}

// MilvusApp Milvus 应用服务
type milvusAppImpl struct {
	resourceApp         resourceapp.Resource    `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
}

var _ Milvus = (*milvusAppImpl)(nil)

// GetMilvusConn 按路径参数 code 获取 Milvus 连接。
//
// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权；
// 连接池按 (资源 code, 连接配置指纹, 目标库) 组键，改名/改备注/改自定义属性不重建连接。
func (a *milvusAppImpl) GetMilvusConn(rc *req.Ctx) (*mvm.MilvusConn, error) {
	code := rc.PathParam("code")
	if code == "" {
		return nil, errorx.NewBiz("milvus code is required")
	}

	if err := a.accessApp.CheckByCode(rc.MetaCtx, consts.ResourceTypeMilvus, code); err != nil {
		return nil, err
	}
	snap, err := a.resourceApp.GetSnapshotByCode(rc.MetaCtx, consts.ResourceTypeMilvus, code)
	if err != nil {
		return nil, err
	}
	me, err := entity.NewMilvus(snap)
	if err != nil {
		return nil, err
	}

	// 目标库：请求参数 db 覆盖 > 资源内置 database 属性 > default
	db := rc.Query("db")
	if db == "" {
		db = me.Spec.Database
	}
	if db == "" {
		db = "default"
	}

	// 读取 ac（授权凭证名），未指定则使用默认授权凭证
	acCode := rc.Query("ac")
	var ac *tagentity.ResourceAuthCert
	if acCode != "" {
		ac, err = a.resourceAuthCertApp.GetAuthCert(acCode)
		if err != nil {
			return nil, errorx.NewBizf("auth cert [%s] not found", acCode)
		}
	} else {
		ac, err = a.resourceAuthCertApp.GetResourceAuthCert(rc.MetaCtx, tagentity.TagTypeMilvus, code)
		if err != nil {
			return nil, err
		}
	}
	fp := resourceapp.Fingerprint(snap, ac)
	return mvm.GetMilvusConn(rc.MetaCtx, code, db, fp, func() (*mvm.MilvusInfo, error) {
		return me.ToMilvusInfo(ac, fp, db), nil
	})
}
