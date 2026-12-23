package migrations

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAllMigrationIDsAreUnique 锁住整条迁移链的 ID 唯一且非空：gormigrate 按 ID 记账，
// 重复 ID 会让全新库安装漏跑后一条迁移，而已升级库看不出差异。
func TestAllMigrationIDsAreUnique(t *testing.T) {
	seen := make(map[string]bool)
	total := 0
	for _, batch := range All() {
		for _, migration := range batch() {
			require.NotEmpty(t, migration.ID)
			require.NotNil(t, migration.Migrate)
			require.False(t, seen[migration.ID], "重复迁移 ID: %s", migration.ID)
			seen[migration.ID] = true
			total++
		}
	}
	require.NotZero(t, total)
}
