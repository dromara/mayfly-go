// Package entity 定义 milvus 资源的领域模型（领域投影，不感知 t_resource 持久化细节）。
package entity

import (
	"mayfly-go/internal/milvus/mvm"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// MilvusSpec milvus 类型的内置扩展属性（extra 顶层键）
type MilvusSpec struct {
	Database string `json:"database"`
}

// Milvus milvus 资源领域投影：稳定语义快照 + 类型化配置。
// Host 为连接地址（host:port），凭证由授权凭证承载，隧道机器以 code 表达。
type Milvus struct {
	resentity.ResourceSnapshot
	Spec MilvusSpec
}

// NewMilvus 由稳定快照构造领域投影
func NewMilvus(snap *resentity.ResourceSnapshot) (*Milvus, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[MilvusSpec](snap)
	if err != nil {
		return nil, err
	}
	return &Milvus{ResourceSnapshot: *snap, Spec: spec}, nil
}

// ToMilvusInfo 转换为 milvusInfo 进行连接。
// authCert 必须是已解密出口（GetResourceAuthCert）返回的凭证。
// db 为空时使用资源内置的 database 属性，仍为空则使用 default。
func (m *Milvus) ToMilvusInfo(authCert *tagentity.ResourceAuthCert, fingerprint, db string) *mvm.MilvusInfo {
	if db == "" {
		db = m.Spec.Database
	}
	if db == "" {
		db = "default"
	}
	mi := &mvm.MilvusInfo{
		Code:                 m.Code,
		Name:                 m.Name,
		Host:                 m.Host,
		Database:             db,
		SshTunnelMachineCode: m.SshTunnelMachineCode,
		Fingerprint:          fingerprint,
	}
	if authCert != nil {
		mi.Username = authCert.Username
		mi.Password = authCert.Ciphertext
	}
	return mi
}
