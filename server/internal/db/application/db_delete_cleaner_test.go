package application

// 删除实例级联清理名下库配置的真实读写回归：
//
// 旧语义以 DeleteGuard 拒绝删除「实例下仍有库」的实例，用户必须先逐个删库；
// 现改为 DeleteCleaner 在删除事务内级联清理库配置及其从属数据，且不得误伤其他实例。
//
// 运行：cd server && go test -count=1 -run TestDbDeleteCleaner ./internal/db/application/

import (
	"context"
	"testing"
	"time"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/db/infra/persistence"
	resentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupDbDeleteCleanerTest 用内存 sqlite + 元数据库表前缀重建 IOC 仓储，返回真实库连接。
func setupDbDeleteCleanerTest(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		NamingStrategy:       gormx.MetaNamingStrategy(),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&entity.Db{},
		&entity.DbSQL{},
		&entity.DbSQLExec{},
		&entity.DbAiTerm{},
		&entity.DbMaskColumn{},
		&entity.DbSchemaBaseline{},
		&entity.DbMetricSample{},
	))
	oldDb := global.Db
	global.Db = db
	oldContainer := ioc.DefaultContainer
	ioc.DefaultContainer = ioc.NewContainer()
	persistence.InitIoc()
	t.Cleanup(func() {
		global.Db = oldDb
		ioc.DefaultContainer = oldContainer
	})
	return db
}

func seedDeleteCleanerFixtures(t *testing.T, instanceCode, dbCode string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, ioc.Get[repository.Db]().Insert(ctx, &entity.Db{
		Code: dbCode, Name: "db-" + dbCode, InstanceCode: instanceCode, AuthCertCode: "cert_" + instanceCode,
	}))
	require.NoError(t, ioc.Get[repository.DbSQL]().Insert(ctx, &entity.DbSQL{
		DbCode: dbCode, Db: "app", Type: 1, Name: "saved-" + dbCode, SQL: "select 1",
	}))
	require.NoError(t, ioc.Get[repository.DbSQLExec]().Insert(ctx, &entity.DbSQLExec{
		DbCode: dbCode, Db: "app", SQL: "select 1",
	}))
	require.NoError(t, ioc.Get[repository.DbAiTerm]().Insert(ctx, &entity.DbAiTerm{
		DbCode: dbCode, Term: "term-" + dbCode, Tables: []string{"t_order"},
	}))
	require.NoError(t, ioc.Get[repository.MaskColumn]().Insert(ctx, &entity.DbMaskColumn{
		InstanceCode: instanceCode, DbCode: dbCode, DbName: "app", ColumnName: "phone", Action: entity.MaskColumnActionExempt,
	}))
	require.NoError(t, ioc.Get[repository.SchemaBaseline]().Insert(ctx, &entity.DbSchemaBaseline{
		DbCode: dbCode, InstanceCode: instanceCode, Db: "app", Table: "t_order", ScopeAll: true,
	}))
	require.NoError(t, ioc.Get[repository.DbMetricSample]().Insert(ctx, &entity.DbMetricSample{
		InstanceCode: instanceCode, Metric: "ping_fail", Value: 1, SampleTime: time.Now(),
	}))
}

func TestDbDeleteCleanerCascadesInstanceDatabases(t *testing.T) {
	setupDbDeleteCleanerTest(t)
	seedDeleteCleanerFixtures(t, "inst_target", "db_target_1")
	seedDeleteCleanerFixtures(t, "inst_target", "db_target_2")
	seedDeleteCleanerFixtures(t, "inst_other", "db_other_1")

	ctx := context.Background()
	resource := &resentity.Resource{ResourcePublic: resentity.ResourcePublic{Code: "inst_target", Name: "target"}}
	require.NoError(t, base.Tx(ctx, func(txCtx context.Context) error {
		return (dbDeleteCleaner{}).CleanupDelete(txCtx, resource)
	}))

	// 目标实例名下库配置与从属数据全部收敛，另一实例原样保留
	remainingDbs, err := ioc.Get[repository.Db]().SelectByCond(ctx, model.NewCond().Eq("instance_code", "inst_target"))
	require.NoError(t, err)
	assert.Empty(t, remainingDbs, "目标实例名下库配置必须随实例删除")

	for name, check := range map[string]func() (int, error){
		"t_db_sql": func() (int, error) {
			return countRows(ioc.Get[repository.DbSQL](), model.NewCond().In("db_code", []string{"db_target_1", "db_target_2"}))
		},
		"t_db_sql_exec": func() (int, error) {
			return countRows(ioc.Get[repository.DbSQLExec](), model.NewCond().In("db_code", []string{"db_target_1", "db_target_2"}))
		},
		"t_db_ai_term": func() (int, error) {
			return countRows(ioc.Get[repository.DbAiTerm](), model.NewCond().In("db_code", []string{"db_target_1", "db_target_2"}))
		},
		"t_db_mask_column": func() (int, error) {
			return countRows(ioc.Get[repository.MaskColumn](), model.NewCond().Eq("instance_code", "inst_target"))
		},
		"t_db_schema_baseline": func() (int, error) {
			return countRows(ioc.Get[repository.SchemaBaseline](), model.NewCond().Eq("instance_code", "inst_target"))
		},
		"t_db_metric_sample": func() (int, error) {
			return countRows(ioc.Get[repository.DbMetricSample](), model.NewCond().Eq("instance_code", "inst_target"))
		},
	} {
		n, countErr := check()
		require.NoError(t, countErr, name)
		assert.Zero(t, n, "%s 中属于目标实例的从属数据必须一并清理", name)
	}

	otherDbs, err := ioc.Get[repository.Db]().SelectByCond(ctx, model.NewCond().Eq("instance_code", "inst_other"))
	require.NoError(t, err)
	require.Len(t, otherDbs, 1, "其他实例的库配置不得被误删")
	for name, check := range map[string]func() (int, error){
		"t_db_sql": func() (int, error) {
			return countRows(ioc.Get[repository.DbSQL](), model.NewCond().Eq("db_code", "db_other_1"))
		},
		"t_db_sql_exec": func() (int, error) {
			return countRows(ioc.Get[repository.DbSQLExec](), model.NewCond().Eq("db_code", "db_other_1"))
		},
		"t_db_ai_term": func() (int, error) {
			return countRows(ioc.Get[repository.DbAiTerm](), model.NewCond().Eq("db_code", "db_other_1"))
		},
		"t_db_mask_column": func() (int, error) {
			return countRows(ioc.Get[repository.MaskColumn](), model.NewCond().Eq("instance_code", "inst_other"))
		},
		"t_db_schema_baseline": func() (int, error) {
			return countRows(ioc.Get[repository.SchemaBaseline](), model.NewCond().Eq("instance_code", "inst_other"))
		},
		"t_db_metric_sample": func() (int, error) {
			return countRows(ioc.Get[repository.DbMetricSample](), model.NewCond().Eq("instance_code", "inst_other"))
		},
	} {
		n, countErr := check()
		require.NoError(t, countErr, name)
		assert.Equal(t, 1, n, "%s 中其他实例的数据必须保留", name)
	}

	// 幂等：无名下库的实例再次执行清理不报错
	require.NoError(t, base.Tx(ctx, func(txCtx context.Context) error {
		return (dbDeleteCleaner{}).CleanupDelete(txCtx, resource)
	}))
}

func countRows[T model.ModelI](repo base.Repo[T], cond *model.QueryCond) (int, error) {
	rows, err := repo.SelectByCond(context.Background(), cond)
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}
