// Package entity 定义 redis 资源的领域模型（领域投影，不感知 t_resource 持久化细节）。
package entity

import (
	"mayfly-go/internal/redis/rdm"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// RedisSpec redis 类型的内置扩展属性（extra 顶层键）
type RedisSpec struct {
	Db string `json:"db"`
}

// Redis redis 资源领域投影：稳定语义快照 + 类型化配置。
// Mode 在快照中以 Variant 表达（standalone / cluster / sentinel），隧道机器以 code 表达。
type Redis struct {
	resentity.ResourceSnapshot
	Spec RedisSpec
}

// NewRedis 由稳定快照构造领域投影
func NewRedis(snap *resentity.ResourceSnapshot) (*Redis, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[RedisSpec](snap)
	if err != nil {
		return nil, err
	}
	return &Redis{ResourceSnapshot: *snap, Spec: spec}, nil
}

// ToRedisInfo 转换为 redis 连接信息。
// authCert 必须是已解密出口（GetResourceAuthCert）返回的凭证，扩展敏感字段（redisNodePassword）此时为明文。
func (r *Redis) ToRedisInfo(db int, authCert *tagentity.ResourceAuthCert, fingerprint string, tagPath ...string) *rdm.RedisInfo {
	mode := rdm.RedisMode(r.Variant)
	if mode == "" {
		mode = rdm.StandaloneMode
	}
	redisInfo := &rdm.RedisInfo{
		Code:                 r.Code,
		Name:                 r.Name,
		Host:                 r.Host,
		Db:                   db,
		Mode:                 mode,
		Fingerprint:          fingerprint,
		CodePath:             tagPath,
		SshTunnelMachineCode: r.SshTunnelMachineCode,
	}
	if authCert != nil {
		redisInfo.Username = authCert.Username
		redisInfo.Password = authCert.Ciphertext
		if mode == rdm.SentinelMode {
			redisInfo.RedisNodePassword = authCert.GetExtraString(tagentity.ExtraKeyRedisNodePassword)
		}
	}
	return redisInfo
}
