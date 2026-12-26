package application

import (
	"context"
	"testing"

	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/mcm"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/netx"

	"github.com/stretchr/testify/require"
)

func newSocks5Machine(name string) *entity.Machine {
	me := &entity.Machine{}
	me.Name = name
	me.Spec.ProxyType = entity.MachineProxyTypeSocks5
	me.Spec.ProxyAddr = " 127.0.0.1:1080 "
	me.Spec.ProxyUsername = "audit"
	return me
}

// TestResolveMachineProxy 机器级代理装配：直连/未知类型/缺地址/正常 socks5（密码来自 secret_attrs 明文）
func TestResolveMachineProxy(t *testing.T) {
	// 1. 默认（空）与显式 none 都直连
	for _, proxyType := range []string{"", entity.MachineProxyTypeNone} {
		me := &entity.Machine{}
		me.Name = "direct"
		me.Spec.ProxyType = proxyType
		dialer, err := resolveMachineProxy(me, nil)
		require.NoError(t, err)
		require.Nil(t, dialer, "proxyType=%q 应直连", proxyType)
	}

	// 2. 未知类型必须报错，不能静默直连
	unknown := &entity.Machine{}
	unknown.Name = "typo"
	unknown.Spec.ProxyType = "Socks5"
	_, err := resolveMachineProxy(unknown, nil)
	require.Error(t, err, "未知 proxyType 应报错")

	// 3. 启用 socks5 但缺地址必须报错
	missingAddr := &entity.Machine{}
	missingAddr.Name = "missing-addr"
	missingAddr.Spec.ProxyType = entity.MachineProxyTypeSocks5
	_, err = resolveMachineProxy(missingAddr, nil)
	require.Error(t, err, "装配时缺地址应报错")

	// 4. 正常 socks5：地址去空白、密码取解密后的 secret 明文
	me := newSocks5Machine("proxy-machine")
	dialer, err := resolveMachineProxy(me, map[string]string{entity.SecretKeyProxyPassword: "secret"})
	require.NoError(t, err)
	cfg, ok := dialer.(netx.Socks5Config)
	require.True(t, ok)
	require.Equal(t, "127.0.0.1:1080", cfg.Addr)
	require.Equal(t, "audit", cfg.Username)
	require.Equal(t, "secret", cfg.Password)
}

func newMachineResource(extra map[string]any) *resentity.Resource {
	r := &resentity.Resource{Type: 1, Code: "machine_1", Name: "m1", Variant: entity.MachineVariantSsh}
	if extra != nil {
		r.Extra = collx.M(extra)
	}
	return r
}

// TestMachineSaveNormalizerProxy 保存归一化：类型白名单、地址校验与去空白、关闭代理清掉密码、丢弃遗留密文键
func TestMachineSaveNormalizerProxy(t *testing.T) {
	ctx := context.Background()

	// 未知类型拒绝
	unknown := newMachineResource(map[string]any{entity.ExtraKeyProxyType: "Socks5"})
	require.Error(t, machineSaveNormalizer{}.NormalizeSave(ctx, nil, unknown, nil))

	// 启用 socks5 但缺地址拒绝
	missingAddr := newMachineResource(map[string]any{entity.ExtraKeyProxyType: entity.MachineProxyTypeSocks5})
	require.Error(t, machineSaveNormalizer{}.NormalizeSave(ctx, nil, missingAddr, nil))

	// 正常保存：地址/用户名去空白，遗留 extra 密文键被删除
	normal := newMachineResource(map[string]any{
		entity.ExtraKeyProxyType:          entity.MachineProxyTypeSocks5,
		entity.ExtraKeyProxyAddr:          " 127.0.0.1:1080 ",
		entity.ExtraKeyProxyUsername:      " audit ",
		entity.ExtraKeyProxyPassword:      "legacy-cipher",
		entity.ExtraKeyProxyPasswordClear: "true",
	})
	require.NoError(t, machineSaveNormalizer{}.NormalizeSave(ctx, nil, normal, nil))
	require.Equal(t, entity.MachineProxyTypeSocks5, normal.Extra[entity.ExtraKeyProxyType])
	require.Equal(t, "127.0.0.1:1080", normal.Extra[entity.ExtraKeyProxyAddr])
	require.Equal(t, "audit", normal.Extra[entity.ExtraKeyProxyUsername])
	_, hasLegacyPwd := normal.Extra[entity.ExtraKeyProxyPassword]
	require.False(t, hasLegacyPwd, "遗留 extra 密码键应被丢弃")
	_, hasLegacyClear := normal.Extra[entity.ExtraKeyProxyPasswordClear]
	require.False(t, hasLegacyClear, "遗留清空旗标应被丢弃")

	// 关闭代理：代理相关 extra 键清空
	disabled := newMachineResource(map[string]any{
		entity.ExtraKeyProxyType:     entity.MachineProxyTypeNone,
		entity.ExtraKeyProxyAddr:     "127.0.0.1:1080",
		entity.ExtraKeyProxyUsername: "audit",
		entity.ExtraKeyProxyPassword: "legacy-cipher",
	})
	require.NoError(t, machineSaveNormalizer{}.NormalizeSave(ctx, nil, disabled, nil))
	for _, key := range []string{entity.ExtraKeyProxyType, entity.ExtraKeyProxyAddr, entity.ExtraKeyProxyUsername, entity.ExtraKeyProxyPassword} {
		_, exists := disabled.Extra[key]
		require.False(t, exists, "直连时不应保留键 %s", key)
	}
}

// TestMachineSaveNormalizerTags ciphers/keyExchanges 去空项与空白，空列表删键
func TestMachineSaveNormalizerTags(t *testing.T) {
	ctx := context.Background()
	r := newMachineResource(map[string]any{
		entity.ExtraKeyCiphers:      []any{" aes128-ctr ", "", "aes256-ctr"},
		entity.ExtraKeyKeyExchanges: []string{"  ", ""},
	})
	require.NoError(t, machineSaveNormalizer{}.NormalizeSave(ctx, nil, r, nil))
	require.Equal(t, []string{"aes128-ctr", "aes256-ctr"}, r.Extra[entity.ExtraKeyCiphers])
	_, exists := r.Extra[entity.ExtraKeyKeyExchanges]
	require.False(t, exists, "空列表应删键")
}

// TestSanitizeMachineExtraCredential 进 MachineInfo 的 extra 不得携带代理密码与一次性旗标
func TestSanitizeMachineExtraCredential(t *testing.T) {
	extra := map[string]any{
		entity.ExtraKeyProxyPassword:      "ciphertext",
		entity.ExtraKeyProxyPasswordClear: "true",
		entity.ExtraKeyProxyAddr:          " 127.0.0.1:1080 ",
		entity.ExtraKeyCiphers:            []string{"aes128-ctr"},
	}

	clean := sanitizeMachineExtra(extra)
	_, hasPwd := clean[entity.ExtraKeyProxyPassword]
	require.False(t, hasPwd, "MachineInfo extra 不应带代理密码")
	_, hasClear := clean[entity.ExtraKeyProxyPasswordClear]
	require.False(t, hasClear, "MachineInfo extra 不应带清空旗标")
	require.Equal(t, " 127.0.0.1:1080 ", clean[entity.ExtraKeyProxyAddr])
	require.Equal(t, []string{"aes128-ctr"}, clean[entity.ExtraKeyCiphers])
	// 不能改动原 map
	require.Equal(t, "ciphertext", extra[entity.ExtraKeyProxyPassword])
}

// TestBuildMachineInfoWiresProxyAndTunnel 组装连接信息：指纹含凭证、代理取 secret 密码、隧道机递归装配
func TestBuildMachineInfoWiresProxyAndTunnel(t *testing.T) {
	me := newSocks5Machine("proxy-machine")
	me.Code = "machine_proxy"
	me.Host = "10.0.0.1"
	me.Port = 22
	me.Variant = entity.MachineVariantSsh
	me.SshTunnelMachineCode = "machine_tunnel"
	me.Spec.EnableRecorder = true

	ac := &tagentity.ResourceAuthCert{Code: "ac-1", Username: "root", Ciphertext: "cipher"}
	tunnelCalls := 0
	mi, err := buildMachineInfo(context.Background(), me, ac, map[string]string{entity.SecretKeyProxyPassword: "secret"}, machineInfoDeps{
		tunnel: func(_ context.Context, code string) (*mcm.MachineInfo, error) {
			tunnelCalls++
			require.Equal(t, "machine_tunnel", code)
			return &mcm.MachineInfo{Code: code, Ip: "10.0.0.2", Port: 22}, nil
		},
	})
	require.NoError(t, err)
	require.Equal(t, "machine_proxy", mi.Code)
	require.Equal(t, "proxy-machine", mi.Name)
	require.Equal(t, entity.MachineVariantSsh, mi.Variant)
	require.Equal(t, "10.0.0.1", mi.Ip)
	require.Equal(t, 22, mi.Port)
	require.True(t, mi.EnableRecorder)
	require.NotEmpty(t, mi.Fingerprint, "指纹必须按资源快照与凭证计算")
	require.Equal(t, 1, tunnelCalls)
	require.NotNil(t, mi.SshTunnelMachine)
	require.Equal(t, "machine_tunnel", mi.SshTunnelMachine.Code)
	cfg, ok := mi.Proxy.(netx.Socks5Config)
	require.True(t, ok)
	require.Equal(t, "secret", cfg.Password)
	require.NotContains(t, mi.Extra, entity.ExtraKeyProxyPassword)
}

// TestBuildMachineInfoRequiresAuthCert 授权凭证缺失直接报错（机器连接必须绑定凭证）
func TestBuildMachineInfoRequiresAuthCert(t *testing.T) {
	me := newSocks5Machine("no-ac")
	_, err := buildMachineInfo(context.Background(), me, nil, nil, machineInfoDeps{})
	require.Error(t, err)
}
