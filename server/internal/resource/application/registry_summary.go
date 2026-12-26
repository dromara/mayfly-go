package application

import (
	"fmt"
	"sort"
	"strings"

	"mayfly-go/pkg/logx"
)

// TypeRuntimeSummary 单个已注册类型的装配摘要。
//
// 资源类型是「各模块 init 里 RegisterType + 若干 With* 选项」隐式装配的，光看代码很难一眼
// 看清某个类型到底挂了哪些能力钩子；启动时把这些事实打出来，让装配可观测而不是靠记忆。
type TypeRuntimeSummary struct {
	Type     int8
	Label    string
	Variants int
	Attrs    int
	Hooks    []string
}

// hooksOf 该类型挂上的能力钩子（固定顺序，便于两次启动间比对日志）
func hooksOf(rt *typeRuntime) []string {
	candidates := []struct {
		name    string
		enabled bool
	}{
		{"normalizer", rt.normalizer.factory != nil},
		{"validator", rt.validator.factory != nil},
		{"deleteGuard", rt.guard.factory != nil},
		{"deleteCleaner", rt.cleaner.factory != nil},
		{"connTester", rt.tester.factory != nil},
		{"changeListener", rt.listener.factory != nil},
		{"describer", rt.describer.factory != nil},
		{"hydrator", rt.hydrator.factory != nil},
		{"targets", rt.targets.factory != nil},
		{"metrics", rt.metrics.factory != nil},
	}
	hooks := make([]string, 0, len(candidates)+1)
	for _, c := range candidates {
		if c.enabled {
			hooks = append(hooks, c.name)
		}
		// tagNodes 固定排在 changeListener 之后、describer 之前
		if c.name == "changeListener" {
			hooks = append(hooks, tagNodesHook(rt)...)
		}
	}
	return hooks
}

// tagNodesHook 渲染标签节点 provider 摘要：tagNodes(key@order,...)（按 (order, key) 升序）；
// 无 provider 返回 nil（不列入 hooks）。
func tagNodesHook(rt *typeRuntime) []string {
	if len(rt.tagNodeProviders) == 0 {
		return nil
	}
	regs := make([]*tagNodeProviderReg, 0, len(rt.tagNodeProviders))
	regs = append(regs, rt.tagNodeProviders...)
	sort.Slice(regs, func(i, j int) bool {
		if regs[i].order != regs[j].order {
			return regs[i].order < regs[j].order
		}
		return regs[i].key < regs[j].key
	})
	parts := make([]string, 0, len(regs))
	for _, reg := range regs {
		parts = append(parts, fmt.Sprintf("%s@%d", reg.key, reg.order))
	}
	return []string{"tagNodes(" + strings.Join(parts, ",") + ")"}
}

// RegistrySummary 汇总全部已注册类型的装配情况（按类型值升序）。
func RegistrySummary() []TypeRuntimeSummary {
	registryMu.RLock()
	defer registryMu.RUnlock()
	types := make([]int8, 0, len(registry))
	for t := range registry {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	out := make([]TypeRuntimeSummary, 0, len(types))
	for _, t := range types {
		rt := registry[t]
		out = append(out, TypeRuntimeSummary{
			Type:     t,
			Label:    rt.def.Label,
			Variants: len(rt.def.Variants),
			Attrs:    len(rt.def.Attrs),
			Hooks:    hooksOf(rt),
		})
	}
	return out
}

// LogRegistrySummary 启动时打印一次类型装配清单（每个类型一行）。
func LogRegistrySummary() {
	for _, s := range RegistrySummary() {
		hooks := "none"
		if len(s.Hooks) > 0 {
			hooks = strings.Join(s.Hooks, ",")
		}
		logx.Infof("[resource] type registered: type=%d label=%s variants=%d attrs=%d hooks=%s", s.Type, s.Label, s.Variants, s.Attrs, hooks)
	}
}
