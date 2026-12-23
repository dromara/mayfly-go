// Package entity 定义 mongo 资源的领域模型（领域投影，不感知 t_resource 持久化细节）。
package entity

import (
	"mayfly-go/internal/mongo/mgm"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// MongoSpec mongo 类型的内置扩展属性（extra 顶层键，本期无）
type MongoSpec struct{}

// Mongo mongo 资源领域投影：稳定语义快照 + 类型化配置。
// 连接串在快照中以 Host 表达（脱敏，不含 userinfo），凭证由授权凭证承载；隧道机器以 code 表达。
type Mongo struct {
	resentity.ResourceSnapshot
	Spec MongoSpec
}

// NewMongo 由稳定快照构造领域投影
func NewMongo(snap *resentity.ResourceSnapshot) (*Mongo, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[MongoSpec](snap)
	if err != nil {
		return nil, err
	}
	return &Mongo{ResourceSnapshot: *snap, Spec: spec}, nil
}

// ToMongoInfo 转换为 mongoInfo 进行连接。
// authCert 必须是已解密出口（GetResourceAuthCert）返回的凭证。
func (m *Mongo) ToMongoInfo(authCert *tagentity.ResourceAuthCert, fingerprint string, tagPath ...string) *mgm.MongoInfo {
	mi := &mgm.MongoInfo{
		Code:                 m.Code,
		Name:                 m.Name,
		Uri:                  m.Host,
		SshTunnelMachineCode: m.SshTunnelMachineCode,
		Fingerprint:          fingerprint,
		CodePath:             tagPath,
	}
	if authCert != nil {
		mi.Username = authCert.Username
		mi.Password = authCert.Ciphertext
	}
	return mi
}
