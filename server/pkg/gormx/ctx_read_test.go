package gormx

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/pkg/model"
)

// 读入口必须走 ctx 绑定的事务连接：事务内刚写入的行，非事务 ctx 读不到
func TestReadEntriesUseTxConnection(t *testing.T) {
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
	if err := GetByCond(txCtx, &gxEntity{}, model.NewCond().Eq("name", "in-tx").Dest(&got)); err != nil {
		t.Fatalf("GetByCond must see uncommitted row: %v", err)
	}
	if got.Name != "in-tx" {
		t.Fatalf("got %q", got.Name)
	}

	var list []gxEntity
	if err := SelectByCond(txCtx, &gxEntity{}, model.NewCond().Eq("name", "in-tx").Dest(&list)); err != nil {
		t.Fatalf("SelectByCond: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("SelectByCond rows = %d, want 1", len(list))
	}

	// 回滚后：任何 ctx 都读不到（证明上面的读确实走的是事务连接）
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback: %v", err)
	}
	var outside gxEntity
	err := GetByCond(context.Background(), &gxEntity{}, model.NewCond().Eq("name", "in-tx").Dest(&outside))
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
	err := GetByCond(context.Background(), &gxEntity{}, model.NewCond().Eq("name", "missing").Dest(&got))
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want model.ErrNotFound, got %v", err)
	}
}
