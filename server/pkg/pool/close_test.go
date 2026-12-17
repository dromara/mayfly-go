package pool

import (
	"errors"
	"testing"
	"time"
)

// TestGracefulCloseSemantics 锁定池层关闭策略的三个分支（预算显式传入）：
//   - 优雅窗口内完成：原样返回关闭结果，不打断
//   - 窗口内没完成：打断后关闭动作落地，其错误属于预期，返回 nil
//   - 打断后仍关不完：如实返回 ErrCloseTimeout，让调用方知道资源仍被那次关闭持有
func TestGracefulCloseSemantics(t *testing.T) {
	const (
		grace = 50 * time.Millisecond
		hard  = 100 * time.Millisecond
	)

	t.Run("窗口内完成则不打断", func(t *testing.T) {
		interrupted := false
		sentinel := errors.New("close returned error")
		err := gracefulClose(func() { interrupted = true }, func() error { return sentinel }, grace, hard)
		if !errors.Is(err, sentinel) {
			t.Fatalf("优雅窗口内完成必须原样返回关闭结果，实际: %v", err)
		}
		if interrupted {
			t.Fatal("关闭已成功，不得再打断")
		}
	})

	t.Run("超时后打断并吞掉预期错误", func(t *testing.T) {
		release := make(chan struct{})
		interrupted := make(chan struct{}, 1)
		start := time.Now()

		err := gracefulClose(func() {
			select {
			case interrupted <- struct{}{}:
			default:
			}
			close(release) // 打断后阻塞的关闭动作才能返回
		}, func() error {
			<-release
			return errors.New("use of closed network connection")
		}, grace, hard)

		if err != nil {
			t.Fatalf("打断后带回来的错误属于预期，不应上报: %v", err)
		}
		select {
		case <-interrupted:
		default:
			t.Fatal("超过优雅窗口必须执行打断")
		}
		if elapsed := time.Since(start); elapsed > grace+hard+time.Second {
			t.Fatalf("必须在预算内返回，实际等待 %v", elapsed)
		}
	})

	t.Run("打断后仍关不完则报超时", func(t *testing.T) {
		block := make(chan struct{})
		defer close(block)

		err := gracefulClose(func() {}, func() error {
			<-block
			return nil
		}, grace, hard)
		if !errors.Is(err, ErrCloseTimeout) {
			t.Fatalf("打断后仍未完成必须返回 ErrCloseTimeout，实际: %v", err)
		}
	})

	t.Run("nil 打断钩子也可用", func(t *testing.T) {
		block := make(chan struct{})
		defer close(block)
		err := gracefulClose(nil, func() error {
			<-block
			return nil
		}, grace, hard)
		if !errors.Is(err, ErrCloseTimeout) {
			t.Fatalf("无打断钩子时应在硬预算后报超时，实际: %v", err)
		}
	})
}

// TestGracefulClosePropagatesPanic 关闭动作 panic 必须转成 error，
// 不能退化成一次静默超时（否则调用方无法区分「关不上」与「关的时候崩了」）
func TestGracefulClosePropagatesPanic(t *testing.T) {
	err := gracefulClose(nil, func() error { panic("boom") }, time.Second, time.Second)
	if err == nil {
		t.Fatal("panic 必须转成 error 返回")
	}
	if errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("panic 不应被伪装成超时: %v", err)
	}
}

// TestGracefulCloseSurfacesPanicAfterForce 超过优雅窗口后关闭动作 panic 仍必须上报：
// 强断后的普通关闭错误可以按预期吞掉，但 panic 不能同样当成 nil 吞掉
func TestGracefulCloseSurfacesPanicAfterForce(t *testing.T) {
	release := make(chan struct{})
	err := gracefulClose(func() { close(release) }, func() error {
		<-release
		panic("boom after force")
	}, 20*time.Millisecond, 200*time.Millisecond)
	if err == nil {
		t.Fatal("强断后关闭动作 panic 也必须上报 error")
	}
	if errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("panic 不应被伪装成超时: %v", err)
	}
}

// TestGracefulCloseForcePanicIsReported 打断钩子 panic 必须转成 error 返回，不能带走调用方
func TestGracefulCloseForcePanicIsReported(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	err := gracefulClose(func() { panic("force boom") }, func() error {
		<-block
		return nil
	}, 10*time.Millisecond, 50*time.Millisecond)
	if err == nil {
		t.Fatal("打断钩子 panic 必须转成 error 返回")
	}
	if errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("打断钩子 panic 不应被伪装成超时: %v", err)
	}
}

// TestGracefulCloseTotalBudget gracefulClose 的 hard 是含优雅窗口的总预算：
// 打断后只等剩余部分，不能变成 grace+hard 两段相加
func TestGracefulCloseTotalBudget(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	forced := false

	start := time.Now()
	err := gracefulClose(func() { forced = true }, func() error {
		<-block
		return nil
	}, 50*time.Millisecond, 100*time.Millisecond)
	elapsed := time.Since(start)

	if !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("打断后仍未完成必须返回 ErrCloseTimeout，实际: %v", err)
	}
	if !forced {
		t.Fatal("超过优雅窗口必须执行打断")
	}
	if elapsed > 120*time.Millisecond {
		t.Fatalf("总耗时不得超过 hard 总预算（100ms），实际 %v", elapsed)
	}
	if elapsed < 90*time.Millisecond {
		t.Fatalf("不得提前结束，实际 %v", elapsed)
	}
}

// TestGracefulCloseWithinZeroBudget 预算已耗尽时直接打断并报超时，不再给优雅窗口
func TestGracefulCloseWithinZeroBudget(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	forced := false

	start := time.Now()
	err := GracefulCloseWithin(0, func() { forced = true }, func() error {
		<-block
		return nil
	})

	if !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("零预算必须直接报超时，实际: %v", err)
	}
	if !forced {
		t.Fatal("预算耗尽也必须执行打断")
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("零预算必须立即返回，实际 %v", elapsed)
	}
}

// TestConnCloseTimeoutBudgetOrdering 预算梯度必须成立：
// 优雅窗口 ≤ 单连接硬预算 ≤ 整池关闭超时，否则外层会先于内层耗尽，
// 使「有界关闭」退化成整池回收超时并漏下关闭协程
func TestConnCloseTimeoutBudgetOrdering(t *testing.T) {
	if !(GracefulCloseTimeout <= ConnCloseTimeout) {
		t.Fatalf("GracefulCloseTimeout(%v) 不得大于 ConnCloseTimeout(%v)", GracefulCloseTimeout, ConnCloseTimeout)
	}
	if !(ConnCloseTimeout <= CloseTimeout) {
		t.Fatalf("ConnCloseTimeout(%v) 不得大于 CloseTimeout(%v)", ConnCloseTimeout, CloseTimeout)
	}
}

// TestBoundedClosePropagatesPanic boundedClose 的 panic 也必须转成 error，
// 不能退化成静默超时
func TestBoundedClosePropagatesPanic(t *testing.T) {
	err := boundedClose(func() error { panic("boom") }, time.Second)
	if err == nil {
		t.Fatal("panic 必须转成 error 返回")
	}
	if errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("panic 不应被伪装成超时: %v", err)
	}
}

// TestGracefulCloseWithinNegativeAndTinyBudget 预算为负按 0 处理；
// hard 小于 grace 时仍不得超过总预算
func TestGracefulCloseWithinNegativeAndTinyBudget(t *testing.T) {
	block := make(chan struct{})
	defer close(block)

	forced := false
	write := func() error {
		<-block
		return nil
	}
	start := time.Now()
	if err := GracefulCloseWithin(-time.Second, func() { forced = true }, write); !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("负预算必须直接报超时，实际: %v", err)
	}
	if !forced {
		t.Fatal("负预算也必须执行打断")
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("负预算必须立即返回，实际 %v", elapsed)
	}

	start = time.Now()
	err := gracefulClose(func() {}, write, 20*time.Millisecond, 5*time.Millisecond)
	if !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("hard 小于 grace 时仍应报超时，实际: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 80*time.Millisecond {
		t.Fatalf("总耗时不得超过总预算口径，实际 %v", elapsed)
	}
}
