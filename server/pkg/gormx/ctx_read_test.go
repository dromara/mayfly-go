package gormx

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/pkg/model"
)

// ctx 读入口必须走 ctx 绑定的事务连接：事务内刚写入的行，非 ctx 读入口看不到
func TestCtxReadEntriesUseTxConnection(t *testing.T) {
	db := setupGxDb(t)

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin: %v", tx.Error)
	}
	txCtx := WithTx(context.Background(), tx)

	if err := Insert(txCtx, newEntity("in-tx", 1)); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}

	var got gxEntity
	if err := GetByCondCtx(txCtx, &gxEntity{}, model.NewCond().Eq("name", "in-tx").Dest(&got)); err != nil {
		t.Fatalf("GetByCondCtx must see uncommitted row: %v", err)
	}
	if got.Name != "in-tx" {
		t.Fatalf("got %q", got.Name)
	}

	var list []gxEntity
	if err := SelectByCondCtx(txCtx, &gxEntity{}, model.NewCond().Eq("name", "in-tx").Dest(&list)); err != nil {
		t.Fatalf("SelectByCondCtx: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("SelectByCondCtx rows = %d, want 1", len(list))
	}

	// 回滚后：ctx 与非 ctx 入口都读不到（证明上面的读确实走的是事务连接）
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback: %v", err)
	}
	var outside gxEntity
	err := GetByCond(&gxEntity{}, model.NewCond().Eq("name", "in-tx").Dest(&outside))
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("rolled back row must not be visible, err = %v", err)
	}
}

func TestTranslateNotFoundExported(t *testing.T) {
	if err := TranslateNotFound(nil); err != nil {
		t.Fatalf("nil must stay nil, got %v", err)
	}
	setupGxDb(t)
	var got gxEntity
	err := GetByCondCtx(context.Background(), &gxEntity{}, model.NewCond().Eq("name", "missing").Dest(&got))
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want model.ErrNotFound, got %v", err)
	}
}
