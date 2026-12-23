package entity

import (
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/pkg/tlsx"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/utils/collx"
)

// 实例 TLS 的可读配置项（证书材料走 secret_attrs.tlsMaterial）。
// disable 以「键不存在」表达：基座 SetExtraValue 对零值即删键，缺键读出来就是空串。
const (
	ExtraKeyTLSMode        = "tlsMode"        // 档位：require / verify-ca / verify-full
	ExtraKeyTLSServerName  = "tlsServerName"  // 覆盖 SNI 与主机名校验（默认取原始 host）
	ExtraKeyTLSUseSystemCA = "tlsUseSystemCA" // 使用系统根证书（pg 的 verify-* 无自签 CA 时）
	ExtraKeyTLSFingerprint = "tlsFingerprint" // 当前材料指纹（展示 + 轮换判定）
	ExtraKeyNetwork        = "network"        // 连接网络协议（缺省 tcp）
	ExtraKeyParams         = "params"         // 其他连接参数
	ExtraKeySid            = "sid"            // oracle SID
	ExtraKeyServiceName    = "serviceName"    // oracle service name
)

// 实例 TLS 证书材料在 secret_attrs 中的键名
const SecretKeyTLSMaterial = "tlsMaterial"

// DbInstanceSpec 数据库实例的内置扩展属性（extra 顶层键）。
type DbInstanceSpec struct {
	Network        string `json:"network,omitempty"`
	Params         string `json:"params,omitempty"`
	TLSMode        string `json:"tlsMode,omitempty"`
	TLSServerName  string `json:"tlsServerName,omitempty"`
	TLSUseSystemCA bool   `json:"tlsUseSystemCA,omitempty"`
	TLSFingerprint string `json:"tlsFingerprint,omitempty"`
	Sid            string `json:"sid,omitempty"`
	ServiceName    string `json:"serviceName,omitempty"`
}

// DbInstance 数据库实例领域投影：稳定语义快照 + 类型化配置。
// Variant 为方言类型（mysql/oracle/...），隧道机器以 code 表达。
type DbInstance struct {
	resentity.ResourceSnapshot
	Spec DbInstanceSpec
}

// NewDbInstance 由稳定快照构造领域投影
func NewDbInstance(snap *resentity.ResourceSnapshot) (*DbInstance, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[DbInstanceSpec](snap)
	if err != nil {
		return nil, err
	}
	return &DbInstance{ResourceSnapshot: *snap, Spec: spec}, nil
}

// DbType 方言类型（快照 Variant）
func (d *DbInstance) DbType() string {
	return d.Variant
}

// ToDbInfo 转换为数据库连接信息。
//
// 这是「实例配置 → 连接参数」的唯一转换点：测试连接、取库名、正式建连三条路径
// 看到的配置必然一致。tlsCfg 为已解密的 TLS 运行期配置（nil 表示未启用加密）。
func (d *DbInstance) ToDbInfo(authCert *tagentity.ResourceAuthCert, database, fingerprint string, tlsCfg *tlsx.Config, tagPath ...string) *dbi.DbInfo {
	di := &dbi.DbInfo{
		InstanceCode:         d.Code,
		Name:                 d.Name,
		Type:                 dbi.DbType(d.Variant),
		Host:                 d.Host,
		Port:                 d.Port,
		Network:              d.Spec.Network,
		Params:               d.Spec.Params,
		Fingerprint:          fingerprint,
		CodePath:             tagPath,
		SshTunnelMachineCode: d.SshTunnelMachineCode,
		TLS:                  tlsCfg,
	}
	// 库位 locator（`库/schema`）在此单点解析为结构化字段：di.Database 收窄为纯库名、schema 进 di.Schema。
	di.Database, di.Schema = dbi.ParseLocator(dbi.DbType(d.Variant), database)

	extra := collx.M{}
	if d.Spec.Sid != "" {
		extra[ExtraKeySid] = d.Spec.Sid
	}
	if d.Spec.ServiceName != "" {
		extra[ExtraKeyServiceName] = d.Spec.ServiceName
	}
	di.Extra = extra

	if authCert != nil {
		di.Username = authCert.Username
		di.Password = authCert.Ciphertext
	}
	return di
}
