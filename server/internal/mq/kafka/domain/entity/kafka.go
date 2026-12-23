// Package entity 定义 kafka 资源的领域模型（领域投影，不感知 t_resource 持久化细节）。
package entity

import (
	"mayfly-go/internal/mq/kafka/kfm"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// KafkaSpec kafka 类型的内置扩展属性（extra 顶层键）
type KafkaSpec struct {
	SaslMechanism string `json:"saslMechanism"`
}

// Kafka kafka 资源领域投影：稳定语义快照 + 类型化配置。
// Hosts 在快照中以 Host 表达，账号口令由授权凭证承载，隧道机器以 code 表达。
type Kafka struct {
	resentity.ResourceSnapshot
	Spec KafkaSpec
}

// NewKafka 由稳定快照构造领域投影
func NewKafka(snap *resentity.ResourceSnapshot) (*Kafka, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[KafkaSpec](snap)
	if err != nil {
		return nil, err
	}
	return &Kafka{ResourceSnapshot: *snap, Spec: spec}, nil
}

// ToKafkaInfo 转换为 kafkaInfo 进行连接。
// authCert 必须是已解密出口（GetResourceAuthCert）返回的凭证。
func (k *Kafka) ToKafkaInfo(authCert *tagentity.ResourceAuthCert, fingerprint string) *kfm.KafkaInfo {
	ki := &kfm.KafkaInfo{
		Code:                 k.Code,
		Name:                 k.Name,
		Hosts:                k.Host,
		SshTunnelMachineCode: k.SshTunnelMachineCode,
		Fingerprint:          fingerprint,
		SaslMechanism:        k.Spec.SaslMechanism,
	}
	if authCert != nil {
		ki.Username = authCert.Username
		ki.Password = authCert.Ciphertext
	}
	return ki
}
