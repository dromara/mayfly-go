package entity

import (
	"mayfly-go/internal/redis/rdm"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"testing"
)

func TestNewRedisDecodesSpecAndBuildsInfo(t *testing.T) {
	snap := &resentity.ResourceSnapshot{
		Type:                 3,
		Code:                 "redis_abc",
		Name:                 "cache",
		Variant:              string(rdm.SentinelMode),
		Host:                 "mymaster=10.0.0.1:26379,10.0.0.2:26379",
		SshTunnelMachineCode: "machine_x",
		Extra:                map[string]any{"db": "0,1", "custom": map[string]any{"env": "prod"}},
	}
	re, err := NewRedis(snap)
	if err != nil {
		t.Fatalf("new redis: %v", err)
	}
	if re.Spec.Db != "0,1" {
		t.Fatalf("spec db = %q", re.Spec.Db)
	}
	ac := &tagentity.ResourceAuthCert{
		Username:   "u",
		Ciphertext: "plain-password",
		ExtraData:  tagentity.ResourceAuthCert{}.ExtraData,
	}
	ac.SetExtraValue(tagentity.ExtraKeyRedisNodePassword, "node-pwd")
	info := re.ToRedisInfo(2, ac, "fp", "tag/a/")
	if info.Code != "redis_abc" || info.Name != "cache" || info.Mode != rdm.SentinelMode {
		t.Fatalf("info = %+v", info)
	}
	if info.Host != snap.Host || info.SshTunnelMachineCode != "machine_x" || info.Db != 2 || info.Fingerprint != "fp" {
		t.Fatalf("info fields = %+v", info)
	}
	if info.Username != "u" || info.Password != "plain-password" || info.RedisNodePassword != "node-pwd" {
		t.Fatalf("credential fields = %+v", info)
	}
	if len(info.CodePath) != 1 || info.CodePath[0] != "tag/a/" {
		t.Fatalf("code path = %v", info.CodePath)
	}
}

func TestToRedisInfoDefaultsToStandaloneAndNilCert(t *testing.T) {
	re := &Redis{ResourceSnapshot: resentity.ResourceSnapshot{Code: "redis_1", Host: "127.0.0.1:6379"}}
	info := re.ToRedisInfo(0, nil, "fp")
	if info.Mode != rdm.StandaloneMode {
		t.Fatalf("default mode = %q", info.Mode)
	}
	if info.Username != "" || info.Password != "" || info.RedisNodePassword != "" {
		t.Fatalf("nil cert must yield empty credential: %+v", info)
	}
}
