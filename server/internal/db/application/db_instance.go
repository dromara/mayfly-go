package application

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/tlsx"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
)

// Instance 数据库实例应用服务：统一资源模型下的只读门面 + 连接信息装配。
//
// 实例的增删改查/测试连接由资源模块（/api/resources，type=2）统一承接；
// db 模块只保留连接装配、库名获取与运行时健康事实采集。
type Instance interface {
	// GetByCode 按实例 code 读取领域投影（来自统一资源稳定快照）
	GetByCode(ctx context.Context, code string) (*entity.DbInstance, error)

	// ListByCode 按 code 集合批量读取实例（不存在的 code 自动忽略）
	ListByCode(ctx context.Context, codes []string) ([]*entity.DbInstance, error)

	// ListAll 读取全部存活实例
	ListAll(ctx context.Context) ([]*entity.DbInstance, error)

	// GetDatabasesByAc 根据授权凭证名获取所有数据库名称列表（凭证已唯一确定实例）
	GetDatabasesByAc(ctx context.Context, acCode string) ([]string, error)

	// ToDbInfo 根据实例与授权凭证返回对应的 DbInfo（含连接指纹与运行期 TLS 配置）
	ToDbInfo(ctx context.Context, instance *entity.DbInstance, authCertCode string, database string) (*dbi.DbInfo, error)

	// Health 采样实例的运行时健康事实（可达性 + 活动会话），供告警评估器消费。
	//
	// 返回的 error 只表示「连采样都无法开始」；
	// 库不可达、方言不支持会话内省都是被采样到的**事实**，写进 DbHealth 而非当错误返回，
	// 否则上层无法区分「采样失败」与「采到了坏消息」，会把坏消息当成没有数据而静默放过
	Health(ctx context.Context, instanceCode string) (*dbi.DbHealth, error)
}

type instanceAppImpl struct {
	accessApp           accessapp.Access          `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert   `inject:"T"`
	resourceApp         resourceapp.Resource      `inject:"T"`
	dbApp               Db                        `inject:"T"`
	baselineRepo        repository.SchemaBaseline `inject:"T"`
}

var _ Instance = (*instanceAppImpl)(nil)

// GetByCode 按 code 读取实例领域投影
func (app *instanceAppImpl) GetByCode(ctx context.Context, code string) (*entity.DbInstance, error) {
	if strings.TrimSpace(code) == "" {
		return nil, errorx.NewBiz("db instance not found")
	}
	snap, err := app.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeDbInstance, code)
	if err != nil {
		if errors.Is(err, resourceapp.ErrResourceNotFound) {
			return nil, errorx.NewBiz("db instance not found")
		}
		return nil, err
	}
	return entity.NewDbInstance(snap)
}

// ListByCode 按 code 集合批量读取实例
func (app *instanceAppImpl) ListByCode(ctx context.Context, codes []string) ([]*entity.DbInstance, error) {
	if len(codes) == 0 {
		return []*entity.DbInstance{}, nil
	}
	snaps, err := app.resourceApp.ListSnapshotsByCodes(ctx, consts.ResourceTypeDbInstance, codes)
	if err != nil {
		return nil, err
	}
	return toDbInstances(snaps)
}

// ListAll 读取全部存活实例
func (app *instanceAppImpl) ListAll(ctx context.Context) ([]*entity.DbInstance, error) {
	snaps, err := app.resourceApp.ListSnapshotsByType(ctx, consts.ResourceTypeDbInstance)
	if err != nil {
		return nil, err
	}
	return toDbInstances(snaps)
}

// toDbInstances 把资源快照批量转换为实例领域投影
func toDbInstances(snaps []*resentity.ResourceSnapshot) ([]*entity.DbInstance, error) {
	out := make([]*entity.DbInstance, 0, len(snaps))
	for _, snap := range snaps {
		inst, err := entity.NewDbInstance(snap)
		if err != nil {
			return nil, err
		}
		if inst != nil {
			out = append(out, inst)
		}
	}
	return out, nil
}

func (app *instanceAppImpl) GetDatabasesByAc(ctx context.Context, acCode string) ([]string, error) {
	ac, err := app.resourceAuthCertApp.GetAuthCert(acCode)
	if err != nil {
		return nil, errorx.NewBiz("db ac not found")
	}
	// 浏览型鉴权：只被授权到该实例下某个库记录的账号，也要能把资源树的库列表展开
	// （取库名不碰任何数据，具体能连哪个库仍由 GetDbConn 按库标签路径逐个把关）
	if err := app.assertAuthCertBranchAccess(ctx, ac); err != nil {
		return nil, err
	}

	instance, err := app.GetByCode(ctx, ac.ResourceCode)
	if err != nil {
		return nil, errorx.NewBiz("the db instance information for this ac does not exist")
	}

	return app.getDatabases(ctx, instance, ac)
}

func (app *instanceAppImpl) ToDbInfo(ctx context.Context, instance *entity.DbInstance, authCertCode string, database string) (*dbi.DbInfo, error) {
	ac, err := app.resourceAuthCertApp.GetAuthCert(authCertCode)
	if err != nil {
		return nil, err
	}

	return app.toDbInfo(ctx, instance, ac, database)
}

func (app *instanceAppImpl) getDatabases(ctx context.Context, instance *entity.DbInstance, ac *tagentity.ResourceAuthCert) ([]string, error) {
	info, err := app.toDbInfo(ctx, instance, ac, "")
	if err != nil {
		return nil, err
	}

	dbConn, err := dbm.Conn(ctx, info)
	if err != nil {
		return nil, err
	}
	defer dbConn.Close()

	return dbConn.Metadata().GetDbNames()
}

// toDbInfo 把实例 + 授权凭证 + 库位组装成连接信息。
//
// 这是「实例配置 → 连接参数」的唯一转换点：TLS 材料的解密与结构化解码也收在这里，
// 因此测试连接、取库名、正式建连三条路径看到的加密配置必然一致。
func (app *instanceAppImpl) toDbInfo(ctx context.Context, instance *entity.DbInstance, ac *tagentity.ResourceAuthCert, database string) (*dbi.DbInfo, error) {
	secrets, err := app.resourceApp.GetSecrets(ctx, consts.ResourceTypeDbInstance, instance.Code)
	if err != nil {
		return nil, err
	}
	tlsCfg, err := resolveTLSFromSecrets(instance.Spec, secrets)
	if err != nil {
		return nil, err
	}
	fp := resourceapp.Fingerprint(&instance.ResourceSnapshot, ac)
	return instance.ToDbInfo(ac, database, fp, tlsCfg), nil
}

// resolveTLS 把实例上「可读参数 + secret_attrs 中的证书材料」组装成运行期 TLS 配置。
func (app *instanceAppImpl) resolveTLS(ctx context.Context, instance *entity.DbInstance) (*tlsx.Config, error) {
	mode := tlsx.Mode(strings.TrimSpace(instance.Spec.TLSMode))
	if !mode.Encrypted() {
		return nil, nil
	}
	secrets, err := app.resourceApp.GetSecrets(ctx, consts.ResourceTypeDbInstance, instance.Code)
	if err != nil {
		return nil, err
	}
	return resolveTLSFromSecrets(instance.Spec, secrets)
}

// assertAuthCertBranchAccess 凭证所属资源的浏览型鉴权（允许授权落在该资源的子树内），
// 语义与适用边界见 tagapp.TagTreeChecker.CanAccessBranchByCode。
//
// 内联新凭证没有 ResourceCode，此处直接放行并由入口功能权限兜底；已存凭证必须命中可达集合
func (app *instanceAppImpl) assertAuthCertBranchAccess(ctx context.Context, ac *tagentity.ResourceAuthCert) error {
	if ac == nil {
		return errorx.NewBiz("auth cert cannot be empty")
	}
	if ac.ResourceCode == "" {
		return nil
	}
	return app.accessApp.CheckBranchByCode(ctx, int8(ac.ResourceType), ac.ResourceCode)
}

// Health 见接口注释：事实采集，不做判定（阈值语义归告警规则）
func (app *instanceAppImpl) Health(ctx context.Context, instanceCode string) (*dbi.DbHealth, error) {
	health := &dbi.DbHealth{InstanceCode: instanceCode, CheckedAt: time.Now()}

	// 漂移事实先填：它存在平台自己的基线表里，不依赖库可达——库连不上时「结构有没有走形」仍然是已知事实，
	// 排在后面就会被两条提前 return 跳过
	if rows, drifted, err := app.baselineRepo.DriftStat(ctx, instanceCode); err == nil {
		// 基线行数为 0 就是没建过基线：BaselineExists 保持 false，不能拿「没漂移行」当成「有基线且稳定」
		health.BaselineExists = rows > 0
		health.DriftedTables = int(drifted)
	} else {
		logx.DebugfContext(ctx, "count schema drift for db instance [%s] failed: %s", instanceCode, err.Error())
	}

	// TLS 证书剩余天数不依赖库可达：它来自平台保存的证书本身，库连不上时「证书什么时候过期」
	// 依然是已知事实，因此排在取连接之前
	if instance, instErr := app.GetByCode(ctx, instanceCode); instErr == nil {
		if tlsCfg, tlsErr := app.resolveTLS(ctx, instance); tlsErr == nil && tlsCfg != nil {
			if expiry, ok := tlsCfg.Material.EarliestExpiry(); ok {
				days := int(math.Floor(time.Until(expiry).Hours() / 24))
				health.TLSCertDaysLeft = &days
			}
		} else if tlsErr != nil {
			// 解密失败同样是事实（如 aes.key 轮换后旧密文读不出），但证书指标只能标不可判定
			logx.DebugfContext(ctx, "resolve tls config of db instance [%s] failed: %s", instanceCode, tlsErr.Error())
		}
	}

	conn, err := app.dbApp.GetDbConnByInstanceCode(ctx, instanceCode)
	if err != nil {
		// 取不到连接句柄本身就是「不可达」的事实（含实例不存在），而不是采样故障：
		// 若按 error 返回，规则里的 ping_fail 指标永远取不到值，实例真挂了也不告警
		health.PingErr = err
		return health, nil
	}

	if err := conn.Ping(); err != nil {
		health.PingErr = err
		return health, nil
	}

	// PITR 前提：与可达性一起采，但失败不影响其它事实（读不到就保持 nil，不谎报为「未就绪」）
	if readiness, recErr := conn.Metadata().RecoveryReadiness(ctx); recErr == nil {
		prepared := readiness.Prepared
		health.RecoveryPrepared = &prepared
		health.RecoveryReason = readiness.Reason
	} else {
		logx.DebugfContext(ctx, "inspect recovery readiness of db instance [%s] failed: %s", instanceCode, recErr.Error())
	}

	sessions, err := conn.Metadata().ListSessions(ctx)
	if err != nil {
		// 能力缺失（或库侧拒绝查系统表）：标记为不可观测，让依赖会话的指标返回错误而非 0
		logx.DebugfContext(ctx, "list sessions for db instance [%s] health failed: %s", instanceCode, err.Error())
		return health, nil
	}
	health.Sessions = sessions
	health.SessionsAvailable = true
	return health, nil
}
