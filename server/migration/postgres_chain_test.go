package migration

import (
	"os"
	"testing"

	sysentity "mayfly-go/internal/sys/domain/entity"
	"mayfly-go/migration/migrations/migtest"

	"github.com/stretchr/testify/require"
)

// TestPostgresRunMigrationsAndSequenceAlignment 在真实 PostgreSQL 上跑生产同款入口
// RunMigrations：全链迁移 + 升级门禁 + serial 序列对齐都必须成功，且二次启动幂等。
//
// 序列对齐是 PostgreSQL 特有要求：种子数据（含角色/菜单资源）大量显式指定 id 插入，
// 而 PostgreSQL 的 serial 序列不会随显式 id 前移，不对齐则后续普通 INSERT 直接撞主键。
func TestPostgresRunMigrationsAndSequenceAlignment(t *testing.T) {
	adminDSN := os.Getenv(migtest.ItPostgresDSNEnv)
	if adminDSN == "" {
		t.Skipf("set %s to run RunMigrations against a real postgres", migtest.ItPostgresDSNEnv)
	}
	db, drop := migtest.OpenPostgresTempDB(t, adminDSN)
	defer drop()

	require.NoError(t, RunMigrations(db))
	require.NoError(t, RunMigrations(db), "第二次启动：已记账迁移跳过、序列对齐幂等")

	// t_sys_role 的种子行显式占用了 id=1；不指定 id 的新角色必须能落库拿到下一个序号
	role := &sysentity.Role{Name: "seq-probe", Code: "SEQ_PROBE", Status: 1, Type: 2}
	role.FillBaseInfo(nil)
	require.NoError(t, db.Create(role).Error, "序列对齐后不指定 id 的插入不得撞主键")
	require.Greater(t, role.Id, uint64(1))

	// v1.12.2 只对 MySQL 扩了 t_ai_turn_item.extra（varchar(2000) -> mediumtext），
	// PG 侧由 v1.13.0 批次补到 text，避免超长中断事件快照被 varchar 长度拦截
	var extraType string
	require.NoError(t, db.Raw("SELECT data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?",
		"t_ai_turn_item", "extra").Row().Scan(&extraType))
	require.Equal(t, "text", extraType)
}
