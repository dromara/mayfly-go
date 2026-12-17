package dbi

import (
	"fmt"
	"hash/fnv"
	"unicode/utf8"
)

// ShortIdentifier 将标识符长度收敛到方言允许的最大字节数内。
// 超长时保留可读前缀并追加基于完整原名的 8 位哈希后缀，避免不同长标识符截断到同一名字而冲突；
// 前缀按 UTF-8 字符边界裁剪，不会截断多字节字符。maxBytes 由各调用方言按自身标识符上限传入
// （如 Oracle 11g 为 30、Oracle 12c+/DM 为 128、PostgreSQL 为 63），本函数不内置任何方言常量。
func ShortIdentifier(name string, maxBytes int) string {
	if maxBytes <= 0 || len(name) <= maxBytes {
		return name
	}
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(name))
	suffix := fmt.Sprintf("_%08x", hasher.Sum32())
	if maxBytes <= len(suffix) {
		return suffix[len(suffix)-maxBytes:]
	}
	budget := maxBytes - len(suffix)
	cut := 0
	for cut < len(name) && cut < budget {
		_, size := utf8.DecodeRuneInString(name[cut:])
		if cut+size > budget {
			break
		}
		cut += size
	}
	return name[:cut] + suffix
}
