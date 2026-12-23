package dkm

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetCliPoolKeyedByCodeAndFingerprint(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	factory := func() (*ContainerServer, error) {
		calls.Add(1)
		return &ContainerServer{Code: "c1", Addr: "tcp://127.0.0.1:2375"}, nil
	}

	if _, err := GetCli(ctx, "c1", "fp1", factory); err != nil {
		t.Fatalf("get cli fp1: %v", err)
	}
	// 同 code + 同指纹命中缓存，不重建连接
	if _, err := GetCli(ctx, "c1", "fp1", factory); err != nil {
		t.Fatalf("get cli fp1 again: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("same code+fingerprint must reuse pool, factory calls=%d", calls.Load())
	}
	// 连接配置变化（新指纹）必须建新池，不复用旧配置
	if _, err := GetCli(ctx, "c1", "fp2", factory); err != nil {
		t.Fatalf("get cli fp2: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("changed fingerprint must create new pool, factory calls=%d", calls.Load())
	}
	// 不同 code 互不影响
	if _, err := GetCli(ctx, "c2", "fp1", factory); err != nil {
		t.Fatalf("get cli c2: %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("different code must create own pool, factory calls=%d", calls.Load())
	}

	// 回收资源全部指纹池：c1 两个池都被摘除，c2 保留
	if n := CloseResource("c1"); n != 2 {
		t.Fatalf("CloseResource(c1) closed=%d, want 2", n)
	}
	if _, ok := poolGroup.Get(PoolKey("c1", "fp1")); ok {
		t.Fatal("c1 fp1 pool should be closed")
	}
	if _, ok := poolGroup.Get(PoolKey("c1", "fp2")); ok {
		t.Fatal("c1 fp2 pool should be closed")
	}
	if _, ok := poolGroup.Get(PoolKey("c2", "fp1")); !ok {
		t.Fatal("c2 pool must not be closed by CloseResource(c1)")
	}
	CloseResource("c2")
	_ = poolGroup.WaitForClose(2 * time.Second)
}
