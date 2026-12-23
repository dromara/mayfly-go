package v1_13

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	"mayfly-go/migration/migrations/migtest"

	"github.com/stretchr/testify/require"
)

// 删旧表前必须导出 (type, 旧id, code) 映射 CSV：外部调用方/webhook 部署方靠它一次性换码
func TestLegacyIdCodeMapExported(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(legacyIdCodeMapDirEnv, dir)

	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	path := filepath.Join(dir, legacyIdCodeMapFile)
	f, err := os.Open(path)
	require.NoError(t, err, "映射 CSV 必须生成")
	defer f.Close()

	rows, err := csv.NewReader(f).ReadAll()
	require.NoError(t, err)
	require.Equal(t, []string{"type", "type_key", "old_id", "code", "is_deleted"}, rows[0])

	byCode := map[string][]string{}
	for _, r := range rows[1:] {
		byCode[r[3]] = r
	}
	// 机器 m1（存活）与 m2（软删）都要导出，旧 id 保持原值
	require.Equal(t, []string{"1", "machine", "1", "m1", "0"}, byCode["m1"])
	require.Equal(t, []string{"1", "machine", "2", "m2", "1"}, byCode["m2"])
	require.Equal(t, []string{"2", "db", "1", "d1", "0"}, byCode["d1"])
	require.Equal(t, []string{"8", "kafka", "1", "k1", "0"}, byCode["k1"])
}

// 重跑（旧表已删）时不得覆盖已有映射文件
func TestLegacyIdCodeMapSkippedWhenLegacyTablesGone(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(legacyIdCodeMapDirEnv, dir)

	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	path := filepath.Join(dir, legacyIdCodeMapFile)
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	// 旧表已删：再次直调删表步骤应直接跳过导出，文件内容不变
	require.NoError(t, migrateDropLegacy(db))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}
