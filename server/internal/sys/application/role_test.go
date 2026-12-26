package application

import (
	"context"
	"testing"
	"time"

	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// testRoleResourceRepo 借用真实 RepoImpl 的插入/条件删除实现，只把 RoleResource 专属的
// 「读某角色当前持有的资源 id」落到同一张 sqlite 表上。
type testRoleResourceRepo struct {
	*base.RepoImpl[*entity.RoleResource]
}

func (r *testRoleResourceRepo) GetRoleResourceIds(ctx context.Context, roleId uint64) ([]uint64, error) {
	var ids []uint64
	err := gormx.DB(context.Background()).Table("t_sys_role_resource").
		Where("role_id = ? AND is_deleted = 0", roleId).Pluck("resource_id", &ids).Error
	return ids, err
}

func (r *testRoleResourceRepo) GetRoleResources(context.Context, uint64, any) error { return nil }

// TestSaveRoleResourceDeletesOnlyOwnRemovedGrants 给角色缩权只能删该角色自己取消的授权。
//
// 回归的真实故障：保存角色资源时删旧只按 resource_id IN (delIds) 软删、不带 role_id，
// 于是给一个普通角色缩权会顺带把全库所有角色（含 COMMON 公共基线）对同一批资源的授权
// 全部软删，普通账号瞬间丢失全部基线权限。
func TestSaveRoleResourceDeletesOnlyOwnRemovedGrants(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, gdb.AutoMigrate(&entity.RoleResource{}))
	sqlDB, err := gdb.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	prev := global.Db
	global.Db = gdb
	t.Cleanup(func() { global.Db = prev })

	now := time.Now()
	seed := []*entity.RoleResource{
		{RoleId: 2, ResourceId: 10, CreateTime: &now, CreatorId: 1, Creator: "tester"},
		{RoleId: 2, ResourceId: 30, CreateTime: &now, CreatorId: 1, Creator: "tester"},
		// 角色 1 同样持有资源 30：角色 2 缩权取消 30 时不得误删角色 1 的这条授权
		{RoleId: 1, ResourceId: 10, CreateTime: &now, CreatorId: 1, Creator: "tester"},
		{RoleId: 1, ResourceId: 20, CreateTime: &now, CreatorId: 1, Creator: "tester"},
		{RoleId: 1, ResourceId: 30, CreateTime: &now, CreatorId: 1, Creator: "tester"},
	}
	require.NoError(t, gdb.Create(&seed).Error)

	repo := &testRoleResourceRepo{RepoImpl: &base.RepoImpl[*entity.RoleResource]{}}
	app := &roleAppImpl{roleResourceRepo: repo}
	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 1, Username: "tester"})

	// 角色 2 缩权：去掉 30、新增 40
	require.NoError(t, app.SaveRoleResource(ctx, 2, []uint64{10, 40}))

	ids1, err := repo.GetRoleResourceIds(ctx, 1)
	require.NoError(t, err)
	require.ElementsMatch(t, []uint64{10, 20, 30}, ids1, "缩权不得误删其他角色持有的同一资源（含 COMMON 基线）")
	ids2, err := repo.GetRoleResourceIds(ctx, 2)
	require.NoError(t, err)
	require.ElementsMatch(t, []uint64{10, 40}, ids2)
}
