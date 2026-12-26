package application

import (
	"fmt"
	"sort"
	"strings"
)

// tagNodeProviderReg 标签节点提供者的静态元数据 + 懒实例化工厂。
// key/order 在声明期给出，注册期即可校验而无需实例化 factory（避免 init 期触发 IOC 依赖）。
type tagNodeProviderReg struct {
	key      string
	order    int
	provider lazy[TagNodeProvider]
}

// WithTagNodeProvider 声明资源标签子树的节点提供者：同一类型可注册多个，按 (order, key) 升序聚合。
// 注册期校验与运行期排序见 validateTagNodeProviders / sortTagNodeProviders。
func WithTagNodeProvider(key string, order int, f func() TagNodeProvider) TypeOption {
	return func(rt *typeRuntime) {
		rt.tagNodeProviders = append(rt.tagNodeProviders, &tagNodeProviderReg{
			key:      strings.TrimSpace(key),
			order:    order,
			provider: lazy[TagNodeProvider]{factory: f},
		})
	}
}

// sortTagNodeProviders 按 (order, key) 升序排序 provider 注册项：
// 注册期写表与每次投影都走同一比较规则，避免排序口径分叉
func sortTagNodeProviders(regs []*tagNodeProviderReg) {
	sort.Slice(regs, func(i, j int) bool {
		if regs[i].order != regs[j].order {
			return regs[i].order < regs[j].order
		}
		return regs[i].key < regs[j].key
	})
}

// validateTagNodeProviders 校验标签节点提供者的静态元数据（注册期不判断/不实例化 factory）：
// key 去空白后非空、order > 0、同类型下 key 唯一且 order 唯一、factory 非 nil。无 provider 的类型跳过。
func validateTagNodeProviders(rt *typeRuntime) error {
	if len(rt.tagNodeProviders) == 0 {
		return nil
	}
	seenKey := map[string]bool{}
	seenOrder := map[int]bool{}
	for _, reg := range rt.tagNodeProviders {
		if reg.key == "" {
			return fmt.Errorf("type %d tag node provider key cannot be empty", rt.def.Type)
		}
		if reg.order <= 0 {
			return fmt.Errorf("type %d tag node provider %q order must be > 0", rt.def.Type, reg.key)
		}
		if reg.provider.factory == nil {
			return fmt.Errorf("type %d tag node provider %q factory cannot be nil", rt.def.Type, reg.key)
		}
		if seenKey[reg.key] {
			return fmt.Errorf("type %d duplicate tag node provider key %q", rt.def.Type, reg.key)
		}
		seenKey[reg.key] = true
		if seenOrder[reg.order] {
			return fmt.Errorf("type %d duplicate tag node provider order %d", rt.def.Type, reg.order)
		}
		seenOrder[reg.order] = true
	}
	return nil
}
