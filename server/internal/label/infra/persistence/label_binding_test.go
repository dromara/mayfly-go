package persistence

import (
	"context"
	"testing"

	"mayfly-go/internal/label/domain/entity"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupLabelBindingDb(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&entity.LabelBinding{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	sqlDb, err := db.DB()
	if err != nil {
		t.Fatalf("underlying db failed: %v", err)
	}
	sqlDb.SetMaxOpenConns(1)
	sqlDb.SetMaxIdleConns(1)

	previous := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = previous })
	return db
}

// 表结构与 v1_13 迁移产物一致：只有 target_code，没有旧 target_id，唯一索引名为 idx_lb_unique_code
func TestLabelBindingTableShapeMatchesMigration(t *testing.T) {
	db := setupLabelBindingDb(t)
	m := db.Migrator()
	if m.HasColumn(&entity.LabelBinding{}, "target_id") {
		t.Fatal("t_label_binding still has legacy target_id column")
	}
	if !m.HasColumn(&entity.LabelBinding{}, "target_code") {
		t.Fatal("t_label_binding missing target_code column")
	}
	if !m.HasIndex(&entity.LabelBinding{}, "idx_lb_unique_code") {
		t.Fatal("t_label_binding missing unique index idx_lb_unique_code")
	}
}

// 运行期读写全部按 target_code 落库/定位（资源 code 与非资源十进制 id 字符串共存）
func TestLabelBindingRepoQueriesByTargetCode(t *testing.T) {
	setupLabelBindingDb(t)
	ctx := context.Background()
	repo := newLabelBindingRepo()

	seed := []*entity.LabelBinding{
		{LabelId: 1, TargetType: entity.LabelTargetResource, TargetCode: "machine_abc"},
		{LabelId: 3, TargetType: entity.LabelTargetResource, TargetCode: "machine_abc"},
		{LabelId: 2, TargetType: entity.LabelTargetResource, TargetCode: "db_xyz"},
		{LabelId: 1, TargetType: entity.LabelTargetAlertRule, TargetCode: "7"},
	}
	for _, b := range seed {
		if err := repo.Insert(ctx, b); err != nil {
			t.Fatalf("insert failed: %v", err)
		}
	}

	byTarget, err := repo.ListByTarget(ctx, entity.LabelTargetResource, "machine_abc")
	if err != nil {
		t.Fatalf("ListByTarget failed: %v", err)
	}
	if len(byTarget) != 2 {
		t.Fatalf("ListByTarget(resource, machine_abc) rows = %d, want 2", len(byTarget))
	}
	for _, b := range byTarget {
		if b.TargetCode != "machine_abc" {
			t.Errorf("row targetCode = %q, want machine_abc", b.TargetCode)
		}
	}

	batch, err := repo.ListByTargetCodes(ctx, entity.LabelTargetResource, []string{"machine_abc", "db_xyz"})
	if err != nil {
		t.Fatalf("ListByTargetCodes failed: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("ListByTargetCodes rows = %d, want 3", len(batch))
	}

	labelIds, err := repo.ListLabelIdsByTarget(ctx, entity.LabelTargetAlertRule, "7")
	if err != nil {
		t.Fatalf("ListLabelIdsByTarget failed: %v", err)
	}
	if len(labelIds) != 1 || labelIds[0] != 1 {
		t.Fatalf("ListLabelIdsByTarget(alert_rule, 7) = %v, want [1]", labelIds)
	}

	count, err := repo.CountByLabelId(ctx, 1)
	if err != nil {
		t.Fatalf("CountByLabelId failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("CountByLabelId(1) = %d, want 2", count)
	}

	if err := repo.DeleteByLabelId(ctx, 2); err != nil {
		t.Fatalf("DeleteByLabelId failed: %v", err)
	}
	remaining, err := repo.ListByTarget(ctx, entity.LabelTargetResource, "db_xyz")
	if err != nil {
		t.Fatalf("ListByTarget after delete failed: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining rows for db_xyz = %d, want 0", len(remaining))
	}
}

// 墓碑绑定仍占唯一键：ListDeletedLabelIds 只返回该目标下已软删的标签 id
func TestLabelBindingListDeletedLabelIds(t *testing.T) {
	setupLabelBindingDb(t)
	ctx := context.Background()
	repo := newLabelBindingRepo()

	active := &entity.LabelBinding{LabelId: 1, TargetType: entity.LabelTargetResource, TargetCode: "redis_1"}
	tomb := &entity.LabelBinding{LabelId: 2, TargetType: entity.LabelTargetResource, TargetCode: "redis_1"}
	for _, b := range []*entity.LabelBinding{active, tomb} {
		if err := repo.Insert(ctx, b); err != nil {
			t.Fatalf("insert failed: %v", err)
		}
	}
	if err := repo.DeleteByCond(ctx, model.NewCond().Eq("label_id", 2).Eq("target_type", entity.LabelTargetResource).Eq("target_code", "redis_1")); err != nil {
		t.Fatalf("soft delete failed: %v", err)
	}

	deleted, err := repo.ListDeletedLabelIds(ctx, entity.LabelTargetResource, "redis_1", []uint64{1, 2})
	if err != nil {
		t.Fatalf("ListDeletedLabelIds failed: %v", err)
	}
	if len(deleted) != 1 || deleted[0] != 2 {
		t.Fatalf("ListDeletedLabelIds = %v, want [2]", deleted)
	}

	// 解绑后再绑同一标签：恢复墓碑后按未删除口径可查到，且不会触发唯一键冲突
	if _, err := repo.RestoreByCond(ctx, model.NewCond().IncludeDeleted().
		Eq("target_type", entity.LabelTargetResource).
		Eq("target_code", "redis_1").
		In("label_id", []uint64{2})); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	restored, err := repo.ListByTarget(ctx, entity.LabelTargetResource, "redis_1")
	if err != nil {
		t.Fatalf("ListByTarget after restore failed: %v", err)
	}
	if len(restored) != 2 {
		t.Fatalf("rows after restore = %d, want 2", len(restored))
	}
}
