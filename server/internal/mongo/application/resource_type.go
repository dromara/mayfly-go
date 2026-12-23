package application

import (
	"context"
	"mayfly-go/internal/mongo/domain/entity"
	"mayfly-go/internal/mongo/imsg"
	"mayfly-go/internal/mongo/mgm"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/resmodel"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"strings"
	"time"
)

// 资源注册：mongo 类型（host 为脱敏连接串，账号口令由授权凭证承载；凭证可空）
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeMongo,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHost, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrSshTunnelMachineCode},
		Capabilities:  resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: false},
	},
		resourceapp.WithNormalizer(func() resourceapp.SaveNormalizer { return mongoNormalizer{} }),
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return mongoConnTester{} }),
		resourceapp.WithPoolEvictListener(closeMongoPools),
	)
}

// mongoNormalizer 保证 host 列不变量：mongo 连接串不得内嵌 userinfo（账号口令由授权凭证承载）。
// 迁移侧同用 resmodel.SplitMongoUserinfo 剥离并落默认凭证，运行时不剥会导致明文凭证进
// host 列、详情回显、变更 diff 与身份指纹（与实体列注释声明的不变量一致）
type mongoNormalizer struct{}

func (mongoNormalizer) NormalizeSave(_ context.Context, _, nr *resentity.Resource, sc *resourceapp.SaveContext) error {
	host := strings.TrimSpace(nr.Host)
	if host == "" {
		return nil
	}
	stripped, _, _, hasUser, err := resmodel.SplitMongoUserinfo(host)
	if err != nil {
		// 非法连接串（无 scheme 却含 @）不落库：身份/池键/diff 均基于 host，入口拒绝优于连接期失败
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMongoUriInvalid, err.Error(), "reason", err.Error())
	}
	if !hasUser {
		nr.Host = host
		return nil
	}
	// 连接串带账号口令必须显式改用授权凭证（不自动代建凭证，避免静默改变用户的凭证规划）；
	// sc.AuthCerts 是本次保存生效的凭证集合（新建取请求、存量无请求凭证时取库中现有），
	// 无有效凭证时剥离 userinfo 会静默丢弃账号口令，故拒绝
	if sc == nil || len(sc.AuthCerts) == 0 {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMongoUriEmbeddedCredentials,
			"mongo uri must not embed credentials; provide them via auth certs")
	}
	nr.Host = stripped
	return nil
}

// mongoConnTester mongo 连接测试：建连并探测「匿名能连上但服务器要求认证」的配置缺陷
type mongoConnTester struct{}

func (mongoConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	me, err := entity.NewMongo(r.ToSnapshot())
	if err != nil {
		return mongoConnFailResult(start, r.Host, err), nil
	}
	mi := me.ToMongoInfo(ac, "")
	conn, err := mi.Conn()
	if err != nil {
		return mongoConnFailResult(start, r.Host, err), nil
	}
	defer conn.Close()

	hasCredentials := ac != nil && (ac.Username != "" || ac.Ciphertext != "")
	if !hasCredentials {
		// 超时沿用数据面配置（与查询/聚合同一预算），不再另立一个写死的秒数
		probeCtx, cancel, _ := execContext(ctx)
		defer cancel()
		if err := conn.ProbeAuthorized(probeCtx); err != nil {
			return mongoConnFailResult(start, r.Host, err), nil
		}
	}
	authMode := "credential"
	if !hasCredentials {
		authMode = "anonymous"
	}
	return resourceapp.ConnTestOK(start,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: mgm.MaskUri(r.Host), Status: "ok"},
		resourceapp.DiagnosticItem{Key: "auth", Label: "auth", Value: authMode, Status: "ok"},
	), nil
}

func mongoConnFailResult(start time.Time, uri string, err error) *resourceapp.ConnTestResult {
	return resourceapp.ConnTestFail(start, err,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: mgm.MaskUri(uri), Status: "error"},
	)
}

// closeMongoPools 提交后回收该资源的全部连接池（含旧指纹池）
func closeMongoPools(code string) {
	mgm.CloseResourceConns(code)
}
