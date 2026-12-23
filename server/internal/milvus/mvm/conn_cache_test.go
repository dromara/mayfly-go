package mvm

import (
	"context"
	"testing"
	"time"
)

// TestCloseResourceConnsByCode 资源级回收必须按 code 前缀关闭该资源的全部指纹/库连接池，
// 且不影响其它资源；无连接池时为空操作。
func TestCloseResourceConnsByCode(t *testing.T) {
	key1 := connPoolKey("m1", "fp1", "default")
	key2 := connPoolKey("m1", "fp2", "db2")
	other := connPoolKey("m2", "fp1", "default")
	for _, k := range []string{key1, key2, other} {
		k := k
		p, err := poolGroup.GetCachePool(k, func(context.Context) (*MilvusConn, error) {
			return &MilvusConn{Code: "c"}, nil
		})
		if err != nil {
			t.Fatalf("get cache pool %s: %v", k, err)
		}
		if _, err := p.Get(context.Background()); err != nil {
			t.Fatalf("get conn %s: %v", k, err)
		}
	}

	if n := CloseResourceConns("m1"); n != 2 {
		t.Fatalf("CloseResourceConns(m1) = %d, want 2", n)
	}
	if err := poolGroup.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("wait close: %v", err)
	}
	if _, ok := poolGroup.Get(key1); ok {
		t.Fatal("key1 should be closed")
	}
	if _, ok := poolGroup.Get(key2); ok {
		t.Fatal("key2 should be closed")
	}
	if _, ok := poolGroup.Get(other); !ok {
		t.Fatal("other resource pool should stay")
	}
	// 清理并验证空操作安全
	if n := CloseResourceConns("not_exist"); n != 0 {
		t.Fatalf("CloseResourceConns(not_exist) = %d, want 0", n)
	}
	_ = poolGroup.Close(other)
}

// TestCloseDatabaseConns 删除库后按 code+库名关闭该库的全部指纹连接池，且不影响同资源其它库与其它资源。
func TestCloseDatabaseConns(t *testing.T) {
	defKey := connPoolKey("m1", "fp1", "default")
	dbKey1 := connPoolKey("m1", "fp1", "db2")
	dbKey2 := connPoolKey("m1", "fp2", "db2")
	otherRes := connPoolKey("m2", "fp1", "db2")
	keys := []string{defKey, dbKey1, dbKey2, otherRes}
	for _, k := range keys {
		k := k
		p, err := poolGroup.GetCachePool(k, func(context.Context) (*MilvusConn, error) {
			return &MilvusConn{Code: "c"}, nil
		})
		if err != nil {
			t.Fatalf("get cache pool %s: %v", k, err)
		}
		if _, err := p.Get(context.Background()); err != nil {
			t.Fatalf("get conn %s: %v", k, err)
		}
	}
	defer func() {
		for _, k := range keys {
			_ = poolGroup.Close(k)
		}
	}()

	if n := CloseDatabaseConns("m1", "db2"); n != 2 {
		t.Fatalf("CloseDatabaseConns(m1, db2) = %d, want 2", n)
	}
	if err := poolGroup.WaitForClose(2 * time.Second); err != nil {
		t.Fatalf("wait close: %v", err)
	}
	for _, k := range []string{dbKey1, dbKey2} {
		if _, ok := poolGroup.Get(k); ok {
			t.Fatalf("%s should be closed", k)
		}
	}
	for _, k := range []string{defKey, otherRes} {
		if _, ok := poolGroup.Get(k); !ok {
			t.Fatalf("%s should stay", k)
		}
	}
	if n := CloseDatabaseConns("", "db2"); n != 0 {
		t.Fatalf("CloseDatabaseConns(empty code) = %d, want 0", n)
	}
	if n := CloseDatabaseConns("m1", ""); n != 0 {
		t.Fatalf("CloseDatabaseConns(empty db) = %d, want 0", n)
	}
}
