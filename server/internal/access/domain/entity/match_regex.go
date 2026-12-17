package entity

import (
	"regexp"
	"sync"
)

// MatchRegex 正则匹配器键（Go RE2 语法）。
//
// 「匹配」的语义与命令过滤规则时代一致：regexp.MatchString 的部分匹配，
// 需要整串命中时由模式自带 ^...$ 锚点。命令原文在进入判定链前已被归一化
// （续行拼接），这里不再处理文本形态。
const MatchRegex = "regex"

// regexCompileCache 模式编译缓存。判定链上同一条策略会被每条命令反复匹配，
// 而编译是 O(len) 且带分配；终端输入路径对延迟敏感。
// 失败结果同样缓存（nil），避免一条坏模式在每条命令上重复编译。
//
// 缓存必须有上限：试算/保存校验会接收管理员或直连 API 提交的任意模式文本，
// 无界增长的长正则会把编译缓存变成内存泄漏点。超限时整体清空（正常配置的正则
// 只有几十条，清空后下一次命中重新编译即可，不影响判定语义）。
const maxRegexCacheEntries = 4096

// 读路径无锁（Load 命中即返回），写/淘汰路径由 regexCacheMu 串行化：
// 缓存计数与清空必须原子于装入，否则并发清空 + Add 会让计数漂移，
// 表现为上限失效（缓存无界增长）或每次未命中都触发全量清空。
var (
	regexCompileCache sync.Map
	regexCacheMu      sync.Mutex
	regexCacheSize    int
)

func compileRegexCached(pattern string) *regexp.Regexp {
	if cached, ok := regexCompileCache.Load(pattern); ok {
		return cached.(*regexp.Regexp)
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		compiled = nil
	}

	regexCacheMu.Lock()
	defer regexCacheMu.Unlock()
	// 编译不持锁：并发编译同一模式时，后到者复用先写入的结果，不重复占位。
	if cached, ok := regexCompileCache.Load(pattern); ok {
		return cached.(*regexp.Regexp)
	}
	if regexCacheSize >= maxRegexCacheEntries {
		clearRegexCompileCacheLocked()
	}
	regexCompileCache.Store(pattern, compiled)
	regexCacheSize++
	return compiled
}

// clearRegexCompileCacheLocked 清空编译缓存（调用方须持有 regexCacheMu）
func clearRegexCompileCacheLocked() {
	regexCompileCache.Range(func(key, _ any) bool {
		regexCompileCache.Delete(key)
		return true
	})
	regexCacheSize = 0
}

// matchRegex 正则匹配。
//
// 模式编译失败按「不命中」处理：保存侧（PolicyRecord.Validate）与存量数据迁移
// 都对表达式做了编译校验，运行期出现非法模式只剩「绕过应用层直接改库」，
// 此时不能把一条坏 allow 模式当成万能放行（全部命中），也不能让引擎崩溃——
// 按不命中处理，由该命令的其余策略与资源树回退继续裁决。
func matchRegex(pattern, name string) bool {
	compiled := compileRegexCached(pattern)
	if compiled == nil {
		return false
	}
	return compiled.MatchString(name)
}

// ValidateRegexPattern 校验正则表达式可编译，供保存自检与数据迁移共用。
func ValidateRegexPattern(pattern string) error {
	_, err := regexp.Compile(pattern)
	return err
}
