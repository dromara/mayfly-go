package dm

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDmCopyIndexName(t *testing.T) {
	// 未超长：保持 newTable_oldIndex 约定
	assert.Equal(t, "new_t_idx_a", dmCopyIndexName("new_t", "idx_a"))

	// 超长：收敛到 128 字节内，且不同原名即使前缀相同也产出不同名字（哈希防碰撞）
	newTable := strings.Repeat("T", 100)
	oldIndex := strings.Repeat("I", 60)
	name := dmCopyIndexName(newTable, oldIndex)
	assert.LessOrEqual(t, len(name), dmIdentifierLimit)
	assert.True(t, strings.HasPrefix(name, "TTTT"), "应保留可读前缀")
	assert.Equal(t, name, dmCopyIndexName(newTable, oldIndex), "确定性")

	other := dmCopyIndexName(newTable, strings.Repeat("I", 59)+"J")
	assert.NotEqual(t, name, other)
}
