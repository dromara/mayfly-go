//go:build it

package schema

// 基线的真库集成测试。
//
// 覆盖两条只有「真库 + 真落库」才能成立的不变量：
//  1. Save 的显式表范围落成 ScopeAll=false，且 Check 只核对该范围——库内后来新增的表不得算漂移；
//  2. 重复刷新走 upsert，不得因 (db_id, db, table) 唯一约束冲突失败，也不得多出一行。
//
// 结构事实来自真实 MySQL（Snapshot 走真连接），基线仓库用内存 sqlite 并 AutoMigrate 出
// 与生产同构的唯一索引：仓储语义（唯一约束/事务）在 sqlite 上同样成立，且不污染平台元数据库。

import (
	"context"
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/global"
)

// itBaselineRepo 用与生产同构的 RepoImpl 落库（审计列与软删除由基座填充），
// 未覆写的仓储方法交给内嵌接口保证编译（真调用到会 panic，说明用例漏了某个依赖面）。
type itBaselineRepo struct {
	repository.SchemaBaseline
	impl base.RepoImpl[*entity.DbSchemaBaseline]
}

func (r *itBaselineRepo) Save(ctx context.Context, row *entity.DbSchemaBaseline) error {
	return r.impl.Save(ctx, row)
}

func (r *itBaselineRepo) ListByDb(dbCode string, dbName string) ([]*entity.DbSchemaBaseline, error) {
	return r.impl.SelectByCond(context.Background(), &entity.DbSchemaBaseline{DbCode: dbCode, Db: dbName})
}

// UpdateByCond 必须显式转发到真实仓储：内嵌的接口方法为 nil，应用层按条件补写 scope_all 时会落到它上面
func (r *itBaselineRepo) UpdateByCond(ctx context.Context, values any, cond any) (int64, error) {
	return r.impl.UpdateByCond(ctx, values, cond)
}

// itDbGetter 建基线时只用到实例 code
type itDbGetter struct {
	instanceCode string
}

func (g itDbGetter) GetByCode(code string) (*entity.Db, error) {
	return &entity.Db{Code: code, InstanceCode: g.instanceCode}, nil
}

func TestITSchemaBaselineScopeAndUniqueIndex(t *testing.T) {
	conn := mustConn(t, "mysql", "baseline_scope")
	// 先注册关连接、再注册清表：t.Cleanup 后进先出，清表时连接仍可用（defer 会先于
	// t.Cleanup 执行，把连接关在清表之前会让清理路径 panic）
	t.Cleanup(func() { conn.Close() })
	quote := conn.GetDialect().Quoter().Quote

	const tblA, tblB, tblC = "it_bl_a", "it_bl_b", "it_bl_c"
	for _, tbl := range []string{tblA, tblB, tblC} {
		exec(t, conn, fmt.Sprintf("DROP TABLE IF EXISTS %s", quote(tbl)))
	}
	t.Cleanup(func() {
		for _, tbl := range []string{tblA, tblB, tblC} {
			_, _ = conn.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s", quote(tbl)))
		}
	})
	exec(t, conn, fmt.Sprintf("CREATE TABLE %s (id int primary key, name varchar(32))", quote(tblA)))

	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, gdb.AutoMigrate(&entity.DbSchemaBaseline{}))
	prev := global.Db
	global.Db = gdb
	t.Cleanup(func() { global.Db = prev })

	// 唯一索引必须真实存在：没有它，重复刷新会插出重复行（迁移里那条 ALTER 的等价物）
	var indexSQL string
	require.NoError(t, gdb.Raw("select sql from sqlite_master where type='index' and name='idx_schema_baseline_scope'").Scan(&indexSQL).Error)
	assert.Contains(t, indexSQL, "UNIQUE", "基线唯一索引缺失，重复刷新会产生重复行")

	app := &SchemaBaselineAppImpl{
		dbApp:        itDbGetter{instanceCode: "inst_9"},
		baselineRepo: &itBaselineRepo{},
		schemaDiff: &SchemaDiffAppImpl{
			dbApp:    fakeReader{byKey: map[string]*dbi.DbConn{"db_1/a": conn}},
			tableAcl: allowAllTableAcl{},
		},
	}
	ctx := context.Background()

	// 只覆盖 A：范围必须落到 ScopeAll=false
	saved, err := app.Save(ctx, "db_1", "a", []string{tblA})
	require.NoError(t, err)
	assert.Equal(t, 1, saved.Tables)
	rows, err := app.List(ctx, "db_1", "a")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.False(t, rows[0].ScopeAll, "显式表范围必须落成 ScopeAll=false")
	assert.Equal(t, tblA, rows[0].Table)
	assert.False(t, rows[0].Drifted)
	assert.NotEmpty(t, rows[0].Fingerprint, "真库快照必须产出指纹")

	// 重复刷新：唯一约束下走 upsert，不报错也不新增行
	_, err = app.Save(ctx, "db_1", "a", []string{tblA})
	require.NoError(t, err, "重复刷新不得因唯一约束冲突失败")
	rows, err = app.List(ctx, "db_1", "a")
	require.NoError(t, err)
	assert.Len(t, rows, 1, "重复刷新必须复用同一行，不得产生重复")

	// 库内新增表 B：范围之外的增表不算漂移（Check 用 Save 时的范围）
	exec(t, conn, fmt.Sprintf("CREATE TABLE %s (id int primary key)", quote(tblB)))
	drift, err := app.Check(ctx, "db_1", "a", false)
	require.NoError(t, err)
	assert.Empty(t, drift.DriftedTables, "显式范围之外的新增表不得报成漂移")

	// 整库基线：Save 空表清单 → ScopeAll=true，建基线后新增的表进入漂移
	saved, err = app.Save(ctx, "db_1", "a", nil)
	require.NoError(t, err)
	assert.Equal(t, 2, saved.Tables, "整库基线应覆盖当前全部表")
	rows, err = app.List(ctx, "db_1", "a")
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	assert.True(t, rows[0].ScopeAll, "空表清单必须落成整库范围")

	// 建基线之后再新增的表：整库范围下必须报漂移（上面那次 Save 已把 B 纳入基线）
	exec(t, conn, fmt.Sprintf("CREATE TABLE %s (id int primary key)", quote(tblC)))
	drift, err = app.Check(ctx, "db_1", "a", false)
	require.NoError(t, err)
	require.Len(t, drift.DriftedTables, 1, "整库范围下新增表必须算漂移")
	assert.Equal(t, tblC, drift.DriftedTables[0].Table)

	// 漂移恢复后状态必须清零：加列 → 报漂移且行标记为 true；删列恢复 → 不报漂移且行标记回到 false
	exec(t, conn, fmt.Sprintf("ALTER TABLE %s ADD COLUMN extra int", quote(tblA)))
	drift, err = app.Check(ctx, "db_1", "a", false)
	require.NoError(t, err)
	assert.True(t, hasDriftedTable(drift.DriftedTables, tblA), "加列后必须报 A 漂移")
	rows, err = app.List(ctx, "db_1", "a")
	require.NoError(t, err)
	assert.True(t, findBaselineRow(t, rows, tblA).Drifted, "漂移标记必须落库")

	exec(t, conn, fmt.Sprintf("ALTER TABLE %s DROP COLUMN extra", quote(tblA)))
	drift, err = app.Check(ctx, "db_1", "a", false)
	require.NoError(t, err)
	assert.False(t, hasDriftedTable(drift.DriftedTables, tblA), "结构恢复到基线后不得再报漂移")
	rows, err = app.List(ctx, "db_1", "a")
	require.NoError(t, err)
	restored := findBaselineRow(t, rows, tblA)
	assert.False(t, restored.Drifted, "结构恢复后漂移标记必须清掉（按实体更新会跳过零值）")
	assert.Empty(t, restored.DriftDetail, "恢复后旧的漂移文案必须清空")
}

func hasDriftedTable(tables []DriftedTable, name string) bool {
	for _, table := range tables {
		if table.Table == name {
			return true
		}
	}
	return false
}

func findBaselineRow(t *testing.T, rows []*entity.DbSchemaBaseline, name string) *entity.DbSchemaBaseline {
	t.Helper()
	for _, row := range rows {
		if row.Table == name {
			return row
		}
	}
	t.Fatalf("基线中找不到表 %s", name)
	return nil
}
