package dbi

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestShortIdentifier(t *testing.T) {
	assert.Equal(t, "short_idx", ShortIdentifier("short_idx", 30), "未超长原样返回")
	assert.Equal(t, "short_idx", ShortIdentifier("short_idx", 9), "恰好等于上限原样返回")

	long := "very_long_table_name_copy_20261216120000_idx_user_name"
	shortened := ShortIdentifier(long, 30)
	assert.LessOrEqual(t, len(shortened), 30)
	assert.True(t, strings.HasPrefix(shortened, "very_long_table_name"), "应保留可读前缀")
	assert.True(t, utf8.ValidString(shortened))

	// 相同原名确定性输出一致；不同原名即使前缀相同也必须走不同后缀（防截断碰撞）
	assert.Equal(t, shortened, ShortIdentifier(long, 30))
	other := ShortIdentifier("very_long_table_name_copy_20261216120000_idx_user_other", 30)
	assert.NotEqual(t, shortened, other)

	// 多字节字符不可被截半
	cn := "用户表_副本_" + strings.Repeat("索", 20) + "_idx"
	cnShort := ShortIdentifier(cn, 30)
	assert.LessOrEqual(t, len(cnShort), 30)
	assert.True(t, utf8.ValidString(cnShort))

	// 极端上限不大于哈希后缀长度时仍不超过上限
	extreme := ShortIdentifier(long, 5)
	assert.LessOrEqual(t, len(extreme), 5)
}
