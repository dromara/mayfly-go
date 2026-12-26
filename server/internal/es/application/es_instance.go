package application

import (
	"context"
	"fmt"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/es/domain/entity"
	"mayfly-go/internal/es/esm/esi"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/pool"
)

type Instance interface {
	// DoConn 获取连接并执行函数
	DoConn(ctx context.Context, code string, fn func(*esi.EsConn) error) error
}

var _ Instance = &instanceAppImpl{}

var poolGroup = pool.NewPoolGroup[*esi.EsConn]()

type instanceAppImpl struct {
	resourceApp         resourceapp.Resource    `inject:"T"`
	tagApp              tagapp.TagTreeReader    `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
}

var _ Instance = (*instanceAppImpl)(nil)

// DoConn 获取连接并执行函数。
//
// 连接池按 (资源 code, 连接配置指纹) 组键：改名/改备注/改自定义属性不换指纹、不重建连接；
// 连接字段或凭证变化时指纹变化，新请求不会命中旧池，旧池由监听器按前缀回收。
func (app *instanceAppImpl) DoConn(ctx context.Context, code string, fn func(*esi.EsConn) error) error {
	// 连接层统一进行数据权限校验，避免各操作接口(如proxy/导出等)遗漏鉴权
	if err := app.accessApp.CheckByCode(ctx, consts.ResourceTypeEsInstance, code); err != nil {
		return err
	}
	snap, err := app.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeEsInstance, code)
	if err != nil {
		return err
	}
	ac, err := app.resourceAuthCertApp.FindResourceAuthCert(ctx, tagentity.TagTypeEsInstance, code)
	if err != nil {
		return err
	}
	fp := resourceapp.Fingerprint(snap, ac)

	p, err := poolGroup.GetCachePool(esPoolKey(code, fp), func(ctx context.Context) (*esi.EsConn, error) {
		return app.createConn(ctx, snap, ac, fp)
	})
	if err != nil {
		return err
	}
	// 从连接池中获取一个可用的连接
	c, err := p.Get(ctx)
	if err != nil {
		return err
	}

	return fn(c)
}

func (app *instanceAppImpl) createConn(ctx context.Context, snap *resentity.ResourceSnapshot, ac *tagentity.ResourceAuthCert, fp string) (*esi.EsConn, error) {
	instance, err := entity.NewEsInstance(snap)
	if err != nil {
		return nil, err
	}
	ei, err := app.toEsInfo(instance, ac)
	if err != nil {
		return nil, err
	}
	ei.Fingerprint = fp
	codePaths, err := app.tagApp.ListTagPathByTypeAndCode(ctx, consts.ResourceTypeEsInstance, instance.Code)
	if err != nil {
		return nil, err
	}
	ei.CodePath = codePaths

	conn, _, err := ei.Conn(ctx)
	if err != nil {
		return nil, err
	}
	// 缓存连接信息
	return conn, nil
}

// esPoolKey 连接池键：es:<code>:<fingerprint>
func esPoolKey(code, fingerprint string) string {
	return fmt.Sprintf("es:%s:%s", code, fingerprint)
}

func (app *instanceAppImpl) toEsInfo(instance *entity.EsInstance, ac *tagentity.ResourceAuthCert) (*esi.EsInfo, error) {
	if instance == nil {
		return nil, fmt.Errorf("es instance not found")
	}
	return buildEsInfo(instance, ac), nil
}

// buildEsInfo 由实例与凭证构造连接信息：运行期建连与连接测试共用，避免两处字段拼装漂移
func buildEsInfo(instance *entity.EsInstance, ac *tagentity.ResourceAuthCert) *esi.EsInfo {
	ei := &esi.EsInfo{
		Code:                 instance.Code,
		Name:                 instance.Name,
		Protocol:             instance.Protocol(),
		Host:                 instance.Host,
		Port:                 instance.Port,
		Network:              instance.Spec.Network,
		Version:              esi.EsVersion(instance.Spec.Version),
		SshTunnelMachineCode: instance.SshTunnelMachineCode,
		OriginUrl:            fmt.Sprintf("%s://%s:%d", instance.Protocol(), instance.Host, instance.Port),
	}
	if ac != nil && ac.Ciphertext != "" {
		ei.Username = ac.Username
		ei.Password = ac.Ciphertext
	}
	return ei
}

// closeEsPools 回收该资源的全部连接池（含旧指纹池）
func closeEsPools(code string) {
	if code == "" {
		return
	}
	poolGroup.CloseByPrefix("es:" + code + ":")
}
