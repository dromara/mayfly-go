package application

// GetDbTypesByDbCodes 回归测试：同步/迁移列表的方言图标依赖「库 code -> 所属实例类型」的批量映射，
// 需锁定同实例多库去重、空输入不查库、以及库/实例已被删除时不产出脏元数据这三条语义。
//
// 运行：cd server && go test -count=1 -run TestGetDbTypesByDbCodes ./internal/db/application/

import (
	"context"
	"testing"

	"mayfly-go/internal/db/domain/entity"
	resentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// stub 仓储：只借用 RepoImpl 的通用查询，仓储自有的分页方法在本测试中无用例
type stubDbRepo struct {
	*base.RepoImpl[*entity.Db]
}

func (s *stubDbRepo) GetPageList(context.Context, *entity.DbQuery, ...string) (*model.PageResult[*entity.DbListPO], error) {
	return nil, nil
}

func (s *stubDbRepo) GetByCode(ctx context.Context, code string) (*entity.Db, error) {
	dbs, err := s.SelectByCond(context.Background(), model.NewCond().Eq("code", code))
	if err != nil || len(dbs) == 0 {
		return nil, err
	}
	return dbs[0], nil
}

type stubDbInstanceApp struct {
	Instance
	byCode map[string]*entity.DbInstance
	calls  int
}

func (s *stubDbInstanceApp) ListByCode(_ context.Context, codes []string) ([]*entity.DbInstance, error) {
	s.calls++
	out := make([]*entity.DbInstance, 0, len(codes))
	for _, code := range codes {
		if inst, ok := s.byCode[code]; ok {
			out = append(out, inst)
		}
	}
	return out, nil
}

// setupDbTypeTest 内存 sqlite 建表并接管全局 db（gormx 默认使用 global.Db），返回仅接好仓储的库应用
func setupDbTypeTest(t *testing.T) (*dbAppImpl, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&entity.Db{}))

	prev := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = prev })

	app := &dbAppImpl{}
	app.Repo = &stubDbRepo{RepoImpl: &base.RepoImpl[*entity.Db]{}}
	return app, db
}

func newTestInstance(code, dbType string) *entity.DbInstance {
	return &entity.DbInstance{ResourceSnapshot: resentity.ResourceSnapshot{Code: code, Variant: dbType}}
}

func newTestDb(t *testing.T, db *gorm.DB, name string, instanceCode string) string {
	t.Helper()
	d := &entity.Db{Name: name, Code: name, InstanceCode: instanceCode}
	d.FillBaseInfo(nil)
	require.NoError(t, db.Create(d).Error)
	return d.Code
}

func TestGetDbTypesByDbCodes(t *testing.T) {
	app, db := setupDbTypeTest(t)
	instApp := &stubDbInstanceApp{byCode: map[string]*entity.DbInstance{
		"inst_mysql": newTestInstance("inst_mysql", "mysql"),
		"inst_pg":    newTestInstance("inst_pg", "pgsql"),
	}}
	app.dbInstanceApp = instApp

	pgDb := newTestDb(t, db, "pg_db", "inst_pg")
	// 同一实例下的两个库，用于验证按实例去重后仍能各自命中类型
	mysqlDb1 := newTestDb(t, db, "mysql_db1", "inst_mysql")
	mysqlDb2 := newTestDb(t, db, "mysql_db2", "inst_mysql")
	// 悬空引用：库还在但实例已被删除，不能凭空补一个类型
	danglingDb := newTestDb(t, db, "dangling", "inst_missing")

	got, err := app.GetDbTypesByDbCodes(context.Background(), []string{pgDb, mysqlDb1, mysqlDb2, mysqlDb1, danglingDb, "not-exist"})
	require.NoError(t, err)

	assert.Equal(t, "pgsql", got[pgDb])
	assert.Equal(t, "mysql", got[mysqlDb1])
	assert.Equal(t, "mysql", got[mysqlDb2])
	assert.NotContains(t, got, danglingDb, "实例已删除时不应返回类型")
	assert.Len(t, got, 3, "不存在的库不应出现在结果里")

	callsBefore := instApp.calls
	empty, err := app.GetDbTypesByDbCodes(context.Background(), nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
	assert.Equal(t, callsBefore, instApp.calls, "空输入不应查询实例")
}
