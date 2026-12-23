package application

import (
	"fmt"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/internal/resource/domain/entity"
	"strconv"
)

// attrValueString 把属性值转为参与身份计算的字符串（不参与身份的属性不会走到这里）
func attrValueString(r *entity.Resource, key string) string {
	switch key {
	case AttrHost:
		return r.Host
	case AttrPort:
		return strconv.Itoa(r.Port)
	case AttrVariant:
		return r.Variant
	case AttrSshTunnelMachineCode:
		return r.SshTunnelMachineCode
	}
	if v, ok := r.Extra[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// computeIdentity 按 TypeDef.IdentityAttrs 顺序计算去重指纹 identity_key。
// 归一化与哈希统一走 internal/pkg/resmodel（与迁移共用同一实现）。
// IdentityAttrs 必须非空：空身份会让同类型多条资源在 (type, identity_key, alive_token) 唯一索引上互撞，
// 该前提由 validateTypeBasic 在注册期拦下（内置类型另有 resmodel 冻结表逐项比对）。
func computeIdentity(def *TypeDef, r *entity.Resource) (string, error) {
	keys := def.IdentityAttrs
	values := make([]string, len(keys))
	for i, k := range keys {
		values[i] = attrValueString(r, k)
	}
	return resmodel.HashIdentity(def.Type, resmodel.CurrentIdentityVersion, def.IdentityNormalizer, keys, values)
}
