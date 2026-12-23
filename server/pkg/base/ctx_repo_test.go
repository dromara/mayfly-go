package base

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
)

// ctx 读入口必须走 ctx 绑定的事务连接：事务内刚写入的行，非 ctx 入口（走连接池）读不到。
// 事务内「先写后读」的存在性判断如果用了非 ctx 入口，会把「刚写完」误判成「不存在」。
func TestRepoCtxReadEntriesUseTxConnection(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	ctx := context.Background()

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin: %v", tx.Error)
	}
	txCtx := gormx.WithTx(ctx, tx)

	e := &ReviewEntity{Name: "in-tx", Age: 1}
	if err := repo.Insert(txCtx, e); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}

	got, err := repo.GetByIdCtx(txCtx, e.Id)
	if err != nil || got.Name != "in-tx" {
		t.Fatalf("GetByIdCtx must see uncommitted row: got=%+v err=%v", got, err)
	}

	var one ReviewEntity
	if err := repo.GetByCondCtx(txCtx, model.NewCond().Eq("name", "in-tx").Dest(&one)); err != nil {
		t.Fatalf("GetByCondCtx: %v", err)
	}

	list, err := repo.SelectByCondCtx(txCtx, model.NewCond().Eq("name", "in-tx"))
	if err != nil || len(list) != 1 {
		t.Fatalf("SelectByCondCtx rows=%d err=%v", len(list), err)
	}

	page, err := repo.PageByCondCtx(txCtx, model.NewCond().Eq("name", "in-tx"), model.PageParam{PageNum: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.List) != 1 {
		t.Fatalf("PageByCondCtx page=%+v err=%v", page, err)
	}

	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback: %v", err)
	}
	// 回滚后 ctx 入口同样读不到：证明上面的读确实走的是事务连接
	if _, err := repo.GetByIdCtx(ctx, e.Id); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("rolled back row must not be visible, err = %v", err)
	}
}

// 与 GetById 同契约：显式列投影必须补上主键列，否则读出的实体 IsCreate() 为真，Save 会插重复行
func TestGetByIdCtxWithColsKeepsPrimaryKey(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	ctx := context.Background()
	created := newLoadedRepo(t, repo)

	loaded, err := repo.GetByIdCtx(ctx, created.Id, "name")
	if err != nil {
		t.Fatalf("GetByIdCtx with cols: %v", err)
	}
	if loaded.Id != created.Id || loaded.IsCreate() {
		t.Fatalf("GetByIdCtx projection dropped primary key: id=%d want=%d", loaded.Id, created.Id)
	}
	if loaded.Age != 0 {
		t.Fatalf("projection not applied: age=%d, want 0", loaded.Age)
	}

	loaded.Name = "renamed"
	if err := repo.Save(ctx, loaded); err != nil {
		t.Fatalf("save after projected ctx read: %v", err)
	}
	if got := countRows(t, db); got != 1 {
		t.Fatalf("rows = %d, want 1 (Save turned into INSERT because primary key was missing)", got)
	}
}
