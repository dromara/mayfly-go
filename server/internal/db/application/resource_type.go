package application

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"time"

	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/tlsx"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/spf13/cast"
)

// 资源注册：数据库实例类型（type=2）。
//
// variant 即方言类型（mysql/oracle/...），sid/serviceName 为 oracle 条件属性，
// TLS 可读项（tlsMode/tlsServerName/tlsUseSystemCA/tlsFingerprint）走 extra，
// 证书材料存 secret_attrs.tlsMaterial（共享控件 tlsMaterial）。
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeDbInstance,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHostPort, resourceapp.AttrSetVariant, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrPort, resourceapp.AttrSshTunnelMachineCode},
		Variants: []resourceapp.VariantDef{
			{Value: "mysql", Label: "db.type.mysql", Default: true},
			{Value: "mariadb", Label: "db.type.mariadb"},
			{Value: "postgres", Label: "db.type.postgres"},
			{Value: "gauss", Label: "db.type.gauss"},
			{Value: "kingbaseEs", Label: "db.type.kingbaseEs"},
			{Value: "vastbase", Label: "db.type.vastbase"},
			{Value: "sqlite", Label: "db.type.sqlite"},
			{Value: "mssql", Label: "db.type.mssql"},
			{Value: "oracle", Label: "db.type.oracle"},
			{Value: "dm", Label: "db.type.dm"},
			{Value: "clickhouse", Label: "db.type.clickhouse"},
		},
		Attrs: []resourceapp.AttrDef{
			{Key: entity.ExtraKeyNetwork, Label: "db.network", DataType: resentity.AttrTypeString, Group: "conn", Default: "tcp", MaxLen: 32},
			{Key: entity.ExtraKeyParams, Label: "db.connParam", DataType: resentity.AttrTypeString, Group: "conn", MaxLen: 2000},
			{Key: entity.ExtraKeySid, Label: "db.sid", DataType: resentity.AttrTypeString, Group: "conn", Variants: []string{"oracle"}, MaxLen: 128},
			{Key: entity.ExtraKeyServiceName, Label: "db.serviceName", DataType: resentity.AttrTypeString, Group: "conn", Variants: []string{"oracle"}, MaxLen: 128},
			{
				Key: entity.ExtraKeyTLSMode, Label: "db.tlsMode", DataType: resentity.AttrTypeEnum, Group: "tls",
				Options: []resourceapp.AttrOption{
					{Value: string(tlsx.ModeRequire), Label: "db.tlsModeRequire"},
					{Value: string(tlsx.ModeVerifyCA), Label: "db.tlsModeVerifyCa"},
					{Value: string(tlsx.ModeVerifyFull), Label: "db.tlsModeVerifyFull"},
				},
			},
			{Key: entity.ExtraKeyTLSServerName, Label: "db.tlsServerName", DataType: resentity.AttrTypeString, Group: "tls", MaxLen: 255},
			{Key: entity.ExtraKeyTLSUseSystemCA, Label: "db.tlsUseSystemCA", DataType: resentity.AttrTypeBool, Group: "tls"},
			{Key: entity.ExtraKeyTLSFingerprint, Label: "db.tlsFingerprint", DataType: resentity.AttrTypeString, Group: "tls", MaxLen: 64},
			{
				Key: entity.SecretKeyTLSMaterial, Label: "db.tlsMaterial", DataType: resentity.AttrTypeSecret,
				Group: "tls", Control: "tlsMaterial",
			},
		},
		Capabilities: resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	},
		resourceapp.WithNormalizer(func() resourceapp.SaveNormalizer { return dbSaveNormalizer{} }),
		resourceapp.WithValidator(func() resourceapp.SaveValidator { return dbSaveValidator{} }),
		resourceapp.WithDeleteGuard(func() resourceapp.DeleteGuard { return dbDeleteGuard{} }),
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return dbConnTester{} }),
		resourceapp.WithPoolEvictListener(closeInstanceConns),
		resourceapp.WithTagSubtreeBuilder(func() resourceapp.TagSubtreeBuilder { return dbTagSubtreeBuilder{} }),
		resourceapp.WithResourceDescriber(func() resourceapp.ResourceDescriber { return dbDescriber{} }),
		resourceapp.WithOperationTargetProvider(func() resourceapp.OperationTargetProvider { return dbTargetProvider{} }),
		resourceapp.WithMetricProvider(func() resourceapp.MetricProvider { return dbMetricProvider{} }),
	)
}

// ---------- TLS 材料与运行期配置 ----------

// parseTLSMaterial 解析 secret_attrs.tlsMaterial 的明文 JSON 为证书材料。
// 空串表示未配置材料，返回零值。
func parseTLSMaterial(raw string) (tlsx.Material, error) {
	var m tlsx.Material
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return m, nil
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return m, resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbTlsMaterialInvalid,
			"parse tls material failed: "+err.Error())
	}
	return m, nil
}

// encodeTLSMaterial 把证书材料序列化为可存入 secret_attrs 的明文 JSON。
func encodeTLSMaterial(m tlsx.Material) (string, error) {
	if m.Empty() {
		return "", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbTlsMaterialInvalid,
			"serialize tls material failed: "+err.Error())
	}
	return string(b), nil
}

// resolveTLSFromSecrets 把可读 TLS 配置 + 解密后的 secret 组装成运行期 TLS 配置。
//
// 明文档不读取也不解释材料：mode 为 disable 时残留密文一律忽略，
// 避免「界面显示已关闭、连接却仍按旧证书走」的错位。
func resolveTLSFromSecrets(spec entity.DbInstanceSpec, secrets map[string]string) (*tlsx.Config, error) {
	mode := tlsx.Mode(strings.TrimSpace(spec.TLSMode))
	if !mode.Encrypted() {
		return nil, nil
	}
	material, err := parseTLSMaterial(secrets[entity.SecretKeyTLSMaterial])
	if err != nil {
		return nil, err
	}
	return &tlsx.Config{
		Mode:        mode,
		ServerName:  strings.TrimSpace(spec.TLSServerName),
		UseSystemCA: spec.TLSUseSystemCA,
		Material:    material,
	}, nil
}

// ---------- SaveNormalizer ----------

type dbSaveNormalizer struct{}

// NormalizeSave 归一化连接参数与 TLS 配置：
//   - network 缺省 "tcp"；params/serverName 去空白，空串删键；
//   - 档位为明文时清空证书材料与指纹，避免残留凭据被带走；
//   - 档位要求加密时逐字段合并旧材料（只轮换 CA 不丢客户端证书/私钥），
//     落回 secret_attrs.tlsMaterial 并计算 tlsFingerprint。
func (dbSaveNormalizer) NormalizeSave(_ context.Context, old, nr *resentity.Resource, _ *resourceapp.SaveContext) error {
	network := strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyNetwork]))
	if network == "" {
		network = "tcp"
	}
	nr.Extra[entity.ExtraKeyNetwork] = network
	if params := strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyParams])); params == "" {
		delete(nr.Extra, entity.ExtraKeyParams)
	} else {
		nr.Extra[entity.ExtraKeyParams] = params
	}
	if serverName := strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyTLSServerName])); serverName == "" {
		delete(nr.Extra, entity.ExtraKeyTLSServerName)
	} else {
		nr.Extra[entity.ExtraKeyTLSServerName] = serverName
	}

	secrets, err := resourceapp.SecretsOf(nr)
	if err != nil {
		return err
	}
	origSecrets := maps.Clone(secrets)

	mode := tlsx.Mode(strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyTLSMode])))
	if mode == tlsx.ModeDisable {
		mode = ""
	}
	if mode != "" && !mode.Valid() {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbTlsModeUnsupported,
			"unsupported tls mode: "+string(mode), "mode", string(mode))
	}
	if !mode.Encrypted() {
		delete(nr.Extra, entity.ExtraKeyTLSMode)
		delete(nr.Extra, entity.ExtraKeyTLSFingerprint)
		if _, ok := secrets[entity.SecretKeyTLSMaterial]; ok {
			delete(secrets, entity.SecretKeyTLSMaterial)
			if !maps.Equal(origSecrets, secrets) {
				return resourceapp.WriteSecrets(nr, secrets)
			}
		}
		return nil
	}

	// 留空沿用旧密文：编辑表单从不回显证书内容，用户不重传就代表「没改」。
	// 必须逐字段合并而不是整体替换：三个输入框独立提交，只轮换 CA 时整体替换
	// 会把已存的客户端证书/私钥静默清掉。
	// 用户显式清空（secretsClear）时合并后的密文表里已无该键，此时不得再从旧值回填，
	// 否则清空操作会被静默撤销。
	newRaw, hasNewMaterial := secrets[entity.SecretKeyTLSMaterial]
	newMaterial, err := parseTLSMaterial(newRaw)
	if err != nil {
		return err
	}
	oldMaterial := tlsx.Material{}
	if hasNewMaterial && old != nil {
		oldSecrets, oldErr := resourceapp.SecretsOf(old)
		if oldErr != nil {
			return oldErr
		}
		oldMaterial, err = parseTLSMaterial(oldSecrets[entity.SecretKeyTLSMaterial])
		if err != nil {
			return err
		}
	}
	resolved := newMaterial.MergeMissing(oldMaterial)
	if resolved.Empty() {
		delete(secrets, entity.SecretKeyTLSMaterial)
	} else {
		raw, encErr := encodeTLSMaterial(resolved)
		if encErr != nil {
			return encErr
		}
		secrets[entity.SecretKeyTLSMaterial] = raw
	}
	if !maps.Equal(origSecrets, secrets) {
		if err := resourceapp.WriteSecrets(nr, secrets); err != nil {
			return err
		}
	}

	cfg := &tlsx.Config{
		Mode:        mode,
		ServerName:  strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyTLSServerName])),
		UseSystemCA: cast.ToBool(nr.Extra[entity.ExtraKeyTLSUseSystemCA]),
		Material:    resolved,
	}
	nr.Extra[entity.ExtraKeyTLSMode] = string(mode)
	nr.Extra[entity.ExtraKeyTLSFingerprint] = cfg.Key()
	return nil
}

// ---------- SaveValidator ----------

type dbSaveValidator struct{}

// ValidateSave 在归一化后的最终状态上校验方言能力与 TLS 配置自洽：
// 不支持的档位/材料不齐/证书与私钥不配对都在保存期拒绝，而不是等建连才报错。
func (dbSaveValidator) ValidateSave(_ context.Context, _ *resentity.Resource, nr *resentity.Resource, _ *resourceapp.SaveContext) error {
	mode := tlsx.Mode(strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyTLSMode])))
	if !mode.Encrypted() {
		return nil
	}
	if !mode.Valid() {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbTlsModeUnsupported,
			"unsupported tls mode: "+string(mode), "mode", string(mode))
	}
	backend := dbi.GetBackend(dbi.DbType(nr.Variant))
	if backend == nil {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbTypeUnsupported,
			"unsupported database type: "+nr.Variant, "variant", nr.Variant)
	}
	if !backend.GetCapabilities().SupportsTLSMode(mode) {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbTlsModeNotSupportedByDialect,
			"database type does not support tls mode", "variant", nr.Variant, "mode", string(mode))
	}
	secrets, err := resourceapp.SecretsOf(nr)
	if err != nil {
		return err
	}
	material, err := parseTLSMaterial(secrets[entity.SecretKeyTLSMaterial])
	if err != nil {
		return err
	}
	cfg := &tlsx.Config{
		Mode:        mode,
		ServerName:  strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyTLSServerName])),
		UseSystemCA: cast.ToBool(nr.Extra[entity.ExtraKeyTLSUseSystemCA]),
		Material:    material,
	}
	return cfg.Validate()
}

// ---------- DeleteGuard ----------

type dbDeleteGuard struct{}

// GuardDelete 实例下仍有数据库记录时拒绝删除：库资源以 instance_code 挂在实例上，
// 先删实例会让库记录变成悬空引用（连接配置/标签子树全部失真）。
func (dbDeleteGuard) GuardDelete(ctx context.Context, r *resentity.Resource) error {
	count, err := dbRepo().CountByCondCtx(ctx, &entity.Db{InstanceCode: r.Code})
	if err != nil {
		return err
	}
	if count > 0 {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbInstanceHasDatabases,
			"the db instance still has databases configured")
	}
	return nil
}

// ---------- ConnTester ----------

type dbConnTester struct{}

// TestConn 使用 dry-run 合并后的实例配置与凭证建立临时连接（不入池），
// 连上后立即探测本连接实际协商出的加密状态；读不到时如实标注观测缺口。
func (dbConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	snap := r.ToSnapshot()
	inst, err := entity.NewDbInstance(snap)
	if err != nil {
		return dbConnTestFail(start, r, err), nil
	}
	secrets, err := resourceapp.SecretsOf(r)
	if err != nil {
		return dbConnTestFail(start, r, err), nil
	}
	tlsCfg, err := resolveTLSFromSecrets(inst.Spec, secrets)
	if err != nil {
		return dbConnTestFail(start, r, err), nil
	}
	fp := resourceapp.Fingerprint(snap, ac)
	di := inst.ToDbInfo(ac, "", fp, tlsCfg)
	// 临时连接不入池：DbCode 为空时 GetDbConnId 返回空串，dbi 只建连不缓存
	di.DbCode = ""

	dbConn, err := dbm.Conn(ctx, di)
	if err != nil {
		return dbConnTestFail(start, r, err), nil
	}
	defer dbConn.Close()

	details := []resourceapp.DiagnosticItem{
		{Key: "endpoint", Label: "endpoint", Value: resourceapp.EndpointText(r.Host, r.Port), Status: "ok"},
		{Key: "dialect", Label: "dialect", Value: r.Variant, Status: "ok"},
	}
	status, statusErr := dbConn.Metadata().TLSStatus(ctx)
	if statusErr != nil {
		details = append(details,
			resourceapp.DiagnosticItem{Key: "tlsAvailable", Label: "tlsAvailable", Value: "false", Status: "warn"},
			resourceapp.DiagnosticItem{Key: "tlsNote", Label: "tlsNote", Value: "tls status of the current connection is unavailable: " + statusErr.Error(), Status: "warn"},
		)
	} else {
		details = append(details, resourceapp.DiagnosticItem{Key: "tlsAvailable", Label: "tlsAvailable", Value: "true", Status: "ok"})
		if status.Encrypted {
			details = append(details, resourceapp.DiagnosticItem{
				Key: "tls", Label: "tls", Value: strings.TrimSpace(status.Version + " " + status.Cipher), Status: "ok",
			})
		} else {
			details = append(details, resourceapp.DiagnosticItem{Key: "tls", Label: "tls", Value: "plaintext", Status: "warn"})
		}
	}
	return resourceapp.ConnTestOK(start, details...), nil
}

func dbConnTestFail(start time.Time, r *resentity.Resource, err error) *resourceapp.ConnTestResult {
	if r == nil {
		return resourceapp.ConnTestFail(start, err)
	}
	return resourceapp.ConnTestFail(start, err,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: resourceapp.EndpointText(r.Host, r.Port), Status: "error"},
		resourceapp.DiagnosticItem{Key: "dialect", Label: "dialect", Value: r.Variant, Status: "error"},
	)
}

// ---------- 连接池回收 ----------

// closeInstanceConns 提交后按实例 code 回收名下全部连接池（含旧指纹池与按实例直连产生的池）。
// 保存与删除的回收时机与语义由资源核心的 WithPoolEvictListener 统一保证，
// 本模块只提供本类型的回收函数。
func closeInstanceConns(instanceCode string) {
	dbm.CloseInstanceConns(instanceCode)
}

// ---------- TagSubtreeBuilder ----------

type dbTagSubtreeBuilder struct{}

// BuildChildren 构建 db 实例的业务标签子树：实例 → 凭证 → 库。
//
// 修改凭证或修改标签时都必须按「有效凭证集合 + 当前库列表」重建完整子树，
// 否则 SaveResourceTag 的整树 diff 会误删数据库子节点。
func (dbTagSubtreeBuilder) BuildChildren(ctx context.Context, r *resentity.Resource, certs []*tagentity.ResourceAuthCert) ([]*tagdto.ResourceTag, error) {
	// 凭证节点的口径（code=凭证名、显示名优先用户名）复用资源核心实现，类型之间不各写一份
	out := resourceapp.BuildCertTags(certs)

	dbs, err := dbRepo().SelectByCond(model.NewCond().Eq("instance_code", r.Code))
	if err != nil {
		return nil, err
	}
	certNameToDbTags := make(map[string][]*tagdto.ResourceTag)
	for _, db := range dbs {
		certNameToDbTags[db.AuthCertName] = append(certNameToDbTags[db.AuthCertName], &tagdto.ResourceTag{
			Code: db.Code,
			Name: db.Name,
			Type: tagentity.TagTypeDb,
		})
	}
	for _, certTag := range out {
		certTag.Children = certNameToDbTags[certTag.Code]
	}
	return out, nil
}

// dbRepo 取 db 库仓储（能力回调在请求期执行，IOC 已完成注入）。
func dbRepo() repository.Db {
	return ioc.Get[repository.Db]()
}
