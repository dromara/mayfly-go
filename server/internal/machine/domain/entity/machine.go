package entity

import (
	resentity "mayfly-go/internal/resource/domain/entity"
)

const (
	MachineStatusEnable int8 = 1 // 启用状态

	// 机器子类型（统一资源模型 variant，取代旧 protocol 1/2/3 枚举）
	MachineVariantSsh = "ssh"
	MachineVariantRdp = "rdp"
	MachineVariantVnc = "vnc"

	// 机器内置扩展属性（extra 顶层键）
	ExtraKeyCiphers       = "ciphers"
	ExtraKeyKeyExchanges  = "keyExchanges"
	ExtraKeyProxyType     = "proxyType"
	ExtraKeyProxyAddr     = "proxyAddr"
	ExtraKeyProxyUsername = "proxyUsername"

	// SecretKeyProxyPassword 代理密码在 secret_attrs 中的键名
	SecretKeyProxyPassword = "proxyPassword"

	// 代理密文与一次性清空旗标不得进 extra（密文只落 secret_attrs）：这两个键名可能出现在
	// 客户端提交的属性里，保存归一化按它们从 extra 删除，构建 MachineInfo 时也按它们剔除，
	// 避免密文随运行态对象泄入连接层
	ExtraKeyProxyPassword      = "proxyPassword"
	ExtraKeyProxyPasswordClear = "proxyPasswordClear"

	// MachineProxyTypeNone proxyType 取值：显式直连
	MachineProxyTypeNone = "none"
	// MachineProxyTypeSocks5 proxyType 取值：SOCKS5 代理
	MachineProxyTypeSocks5 = "socks5"
)

// MachineSpec 机器的内置扩展属性（extra 顶层键）。
// ciphers / keyExchanges 为自由多值标签（旧库为逗号分隔字符串，迁移已转 JSON 数组）。
type MachineSpec struct {
	Ciphers        []string `json:"ciphers,omitempty"`
	KeyExchanges   []string `json:"keyExchanges,omitempty"`
	ProxyType      string   `json:"proxyType,omitempty"`
	ProxyAddr      string   `json:"proxyAddr,omitempty"`
	ProxyUsername  string   `json:"proxyUsername,omitempty"`
	EnableRecorder bool     `json:"enableRecorder,omitempty"`
}

// Machine 机器领域投影：稳定语义快照 + 类型化配置。
//
// 不再是 GORM 实体（没有 TableName、没有仓储），持久化由统一资源模型（t_resource）承接；
// Variant 为连接协议（ssh/rdp/vnc），隧道机器以 code 表达。
type Machine struct {
	resentity.ResourceSnapshot
	Spec MachineSpec
}

// NewMachine 由稳定快照构造领域投影
func NewMachine(snap *resentity.ResourceSnapshot) (*Machine, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[MachineSpec](snap)
	if err != nil {
		return nil, err
	}
	return &Machine{ResourceSnapshot: *snap, Spec: spec}, nil
}

// IsEnabled 机器是否启用
func (m *Machine) IsEnabled() bool {
	return m.Status == MachineStatusEnable
}

// IsSsh 是否为 SSH 协议机器
func (m *Machine) IsSsh() bool {
	return m.Variant == MachineVariantSsh
}
