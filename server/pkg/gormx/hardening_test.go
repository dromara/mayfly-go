package gormx

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/pkg/model"
)

// TestMutatingOpsDoNotWriteBackIntoModelArgument 更新/删除不得把值回写进传入的模型对象。
//
// GORM 的更新路径会把 SET 值写回 Statement.Model：调用方传共享模板（如 base.RepoImpl.GetModel）
// 时模板被就地改写，并发下是数据竞争，模板主键一旦非零还会污染后续所有按条件操作。
func TestMutatingOpsDoNotWriteBackIntoModelArgument(t *testing.T) {
	setupGxDb(t)
	ctx := context.Background()
	tpl := &gxEntity{}

	created := newEntity("origin", 10)
	if err := Insert(ctx, created); err != nil {
		t.Fatalf("insert failed: %v", err)
	}

	if _, err := UpdateByCond(ctx, tpl, map[string]any{"name": "mutated", "age": 3},
		model.NewCond().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if tpl.Id != 0 || tpl.Name != "" || tpl.Age != 0 || tpl.UpdateTime != nil || tpl.Modifier != "" {
		t.Errorf("UpdateByCond wrote back into the model argument: %+v", *tpl)
	}

	if _, err := DeleteByCond(ctx, tpl, model.NewCond().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if tpl.IsDeleted != 0 || tpl.DeleteTime != nil || tpl.Modifier != "" {
		t.Errorf("DeleteByCond wrote back into the model argument: %+v", *tpl)
	}

	if _, err := Restore(ctx, tpl, model.NewCond().IncludeDeleted().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if tpl.IsDeleted != 0 || tpl.Modifier != "" {
		t.Errorf("Restore wrote back into the model argument: %+v", *tpl)
	}
}

// TestCountByCondIgnoresProjection 只统计行数，不把列投影变成 COUNT(列)。
func TestCountByCondIgnoresProjection(t *testing.T) {
	setupGxDb(t)
	ctx := context.Background()

	first := newEntity("null-me", 1)
	second := newEntity("second", 2)
	if err := BatchInsert(ctx, []*gxEntity{first, second}); err != nil {
		t.Fatalf("insert failed: %v", err)
	}
	if _, err := UpdateByCond(ctx, &gxEntity{}, map[string]any{"name": nil},
		model.NewCond().Eq(model.IdColumn, first.Id)); err != nil {
		t.Fatalf("null out name failed: %v", err)
	}

	count, err := CountByCond(ctx, &gxEntity{}, model.NewCond().Columns("name"))
	if err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if count != 2 {
		t.Errorf("CountByCond = %d, want 2: NULL rows were excluded by the projection", count)
	}

	txCtx, tx, err := Begin(ctx)
	if err != nil {
		t.Fatalf("begin failed: %v", err)
	}
	if err := Insert(txCtx, newEntity("uncommitted", 3)); err != nil {
		tx.Rollback()
		t.Fatalf("insert in tx failed: %v", err)
	}
	count, err = CountByCond(txCtx, &gxEntity{}, model.NewCond().Columns("name"))
	if err != nil {
		tx.Rollback()
		t.Fatalf("count in tx failed: %v", err)
	}
	if count != 3 {
		tx.Rollback()
		t.Errorf("CountByCond in tx = %d, want 3: projection or tx visibility broken", count)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
}

// TestUpdateByIdRequiresPrimaryKey 按主键更新必须显式带主键
func TestUpdateByIdRequiresPrimaryKey(t *testing.T) {
	setupGxDb(t)
	if err := UpdateById(context.Background(), &gxEntity{Name: "x"}, "name"); !errors.Is(err, ErrIdsRequired) {
		t.Errorf("error = %v, want ErrIdsRequired", err)
	}
}

// TestNilModelArgumentsRejected 空实体指针不得 panic，更新值为空指针时按形态非法拒绝
func TestNilModelArgumentsRejected(t *testing.T) {
	setupGxDb(t)
	ctx := context.Background()
	var nilEntity *gxEntity

	if err := Insert(ctx, nilEntity); !errors.Is(err, ErrNilModel) {
		t.Errorf("Insert error = %v, want ErrNilModel", err)
	}
	if err := UpdateById(ctx, nilEntity); !errors.Is(err, ErrNilModel) {
		t.Errorf("UpdateById error = %v, want ErrNilModel", err)
	}
	if _, err := UpdateByCond(ctx, &gxEntity{}, nilEntity, model.NewCond().Eq("id", 1)); !errors.Is(err, ErrUpdateValues) {
		t.Errorf("UpdateByCond nil values error = %v, want ErrUpdateValues", err)
	}
}
