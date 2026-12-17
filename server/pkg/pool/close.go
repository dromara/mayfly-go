package pool

import (
	"errors"
	"fmt"
	"mayfly-go/pkg/gox"
	"time"
)

// 连接池对外部 IO 的有界等待预算，集中在此声明以便一眼看清梯度关系：
//
//	GracefulCloseTimeout(1s) ≤ ConnCloseTimeout(5s) ≤ CloseTimeout(10s，见 group.go)
//
// GracefulClose 的总耗时不超过 ConnCloseTimeout：前 GracefulCloseTimeout 是优雅窗口，
// 窗口走满才打断，打断后只等剩余预算。一次业务关闭若要串联多段 SDK 收尾
// （如先 sftp 再 ssh），用 GracefulCloseWithin 让各段共享同一份预算，
// 别让各段默认预算相加冲破外层 CloseTimeout。
//
// HealthCheckTimeout(5s) 是后台探活的独立预算（与关闭并行发生，不参与上述嵌套）
//
// 都是包级变量而非常量，供单测缩短等待；生产不要在运行期改写，
// 也不要在并行用例里修改（同包用例默认串行执行）
var (
	// ConnCloseTimeout 是关闭单条连接（驱动 Disconnect、ssh/sftp 客户端关闭等）的等待预算。
	//
	// 这些 SDK 的关闭动作常会等在途 IO 上：对端进程假死或链路半开时没有返回上界。
	// 它们又都位于连接池回收路径上，一条挂住的连接会把整个池的关闭、以及正在等该池的
	// 全部请求一起拖住，因此宁可显式放弃等待并留下可观测的错误，也不能无声挂住。
	ConnCloseTimeout = 5 * time.Second

	// GracefulCloseTimeout 是「先让 SDK 自己收尾，卡住再打断」的优雅窗口。
	//
	// 健康链路上的收尾是毫秒级，窗口只在链路半死或 SDK 内部等待卡住时才会走满；
	// 关闭动作跑在池的异步回收路径上，多等 1s 不影响请求路径，却能让对端看到正常结束
	GracefulCloseTimeout = 1 * time.Second

	// HealthCheckTimeout 是后台维护协程探活单条连接的等待预算。
	//
	// 与关闭同属「对端可能假死则不能无限等」这类有界等待，故集中在此作为单一真源；
	// 超时即判定连接不可用并回收
	HealthCheckTimeout = 5 * time.Second
)

// ErrCloseTimeout 表示关闭动作在预算内没有返回；底层资源仍在被那次关闭持有
var ErrCloseTimeout = errors.New("connection close did not finish within the time budget")

// closePanicError 标记关闭/打断钩子中的 panic：强断后普通关闭错误属于预期要吞掉，
// 但 panic 是真实缺陷信号，必须原样（或包装后）上抛，不能被当作预期错误吞掉
type closePanicError struct {
	cause error
}

func (e *closePanicError) Error() string {
	return "close panicked: " + e.cause.Error()
}

func (e *closePanicError) Unwrap() error {
	return e.cause
}

// panicAsError 把 recover 到的值转成 error（与 gox.Recover 的转换口径一致）
func panicAsError(r any) error {
	switch x := r.(type) {
	case error:
		return x
	case string:
		return errors.New(x)
	default:
		return fmt.Errorf("unknown panic value: %v", x)
	}
}

// safeCloseFn 执行用户提供的关闭动作并把 panic 转成 error：
// 连接/回调的关闭缺陷不能让整池回收中断，也不能带走调用方
func safeCloseFn(closeFn func() error) (err error) {
	if closeFn == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = &closePanicError{cause: panicAsError(r)}
		}
	}()
	return closeFn()
}

// callForce 执行强断钩子并把 panic 转成 error：钩子属于用户提供的回调，
// 不能让它把整个关闭流程（或外层池回收协程）打断
func callForce(force func()) error {
	if force == nil {
		return nil
	}
	return safeCloseFn(func() error {
		force()
		return nil
	})
}

// BoundedClose 在 ConnCloseTimeout 预算内执行关闭动作。
//
// 适用于「没有打断手段，只能等」的关闭（如 mongo Disconnect、gRPC Close）：
// 关闭自身失败原样返回；预算内没结束返回 ErrCloseTimeout，
// 此时后台协程仍会跑完并释放资源（关闭动作本身不可取消），调用方据此如实上报
func BoundedClose(closeFn func() error) error {
	return boundedClose(closeFn, ConnCloseTimeout)
}

// GracefulClose 在 ConnCloseTimeout 总预算内完成「优雅窗口 → 强制打断 → 等收尾」。
//
// 为什么需要两段式：不少 SDK 的 Close 会等内部循环或对端响应，而这个等待本身没有 deadline
// （x/crypto 的 handshakeTransport.Close 先关 socket 再 <-kexLoopDone；pkg/sftp 的 Close 会
// wg.Wait 等接收协程退出）。它们都跑在连接池回收路径上，一条挂住就会让整池回收超时。
// 调用方只需提供「怎么打断」（例如拆掉底层网络连接），预算与错误语义由这里统一约定：
//   - 优雅窗口内结束：原样返回关闭结果
//   - 强断之后结束：错误属于预期（连接已被本端拆掉），返回 nil
//   - 强断后仍然关不完：返回 ErrCloseTimeout
//
// panic 会被转成 error 返回，不会退化成一次静默超时
func GracefulClose(force func(), closeFn func() error) error {
	return GracefulCloseWithin(ConnCloseTimeout, force, closeFn)
}

// GracefulCloseWithin 与 GracefulClose 语义相同，但总预算由调用方传入。
//
// 用于一次业务关闭要串联多段收尾的场景（如机器客户端先关 sftp 再关 ssh）：各段共享
// 同一 deadline，总耗时仍落在单连接预算内，不会因为段数叠出外层整池关闭超时。
// 预算已被前一段耗尽（total<=0）时不再给优雅窗口，直接打断并报超时
func GracefulCloseWithin(total time.Duration, force func(), closeFn func() error) error {
	if total < 0 {
		total = 0
	}
	grace := GracefulCloseTimeout
	if grace > total {
		grace = total
	}
	return gracefulClose(force, closeFn, grace, total)
}

func boundedClose(closeFn func() error, hard time.Duration) error {
	if hard < 0 {
		hard = 0
	}
	done := make(chan error, 1)
	// 关闭动作 panic 也必须交回调用方，否则这里只会退化成一次静默超时
	gox.Go(func() {
		done <- closeFn()
	}, func(panicErr error) {
		done <- &closePanicError{cause: panicErr}
	})

	timer := time.NewTimer(hard)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return ErrCloseTimeout
	}
}

// gracefulClose 是 GracefulCloseWithin 的实现：hard 是含优雅窗口的总预算
func gracefulClose(force func(), closeFn func() error, grace, hard time.Duration) error {
	if grace < 0 {
		grace = 0
	}
	// hard 是含优雅窗口的总预算：hard 小于 grace 时按 grace 截断，避免等完优雅窗口又倒挂预算
	if hard < grace {
		hard = grace
	}
	done := make(chan error, 1)
	gox.Go(func() {
		done <- closeFn()
	}, func(panicErr error) {
		done <- &closePanicError{cause: panicErr}
	})

	graceTimer := time.NewTimer(grace)
	defer graceTimer.Stop()
	select {
	case err := <-done:
		return err
	case <-graceTimer.C:
	}

	if forceErr := callForce(force); forceErr != nil {
		// 打断钩子 panic：若关闭动作已结束则优先上报它的 panic，否则直接上报钩子自身 panic，
		// 不能继续空等剩余预算把缺陷拖成静默超时
		select {
		case err := <-done:
			var panicErr *closePanicError
			if errors.As(err, &panicErr) {
				return err
			}
		default:
		}
		return forceErr
	}

	// hard 是总预算：打断后只等剩余部分，不超过调用方给的总上限
	remaining := hard - grace
	if remaining < 0 {
		remaining = 0
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case err := <-done:
		var panicErr *closePanicError
		if errors.As(err, &panicErr) {
			return err
		}
		// 强断后关闭动作带回来的普通错误是预期的（连接已被本端拆掉），不上报
		return nil
	case <-timer.C:
		// 超时与结果同时就绪时优先取真实结果（尤其是 panic），不把 panic 伪装成超时
		select {
		case err := <-done:
			var panicErr *closePanicError
			if errors.As(err, &panicErr) {
				return err
			}
			return nil
		default:
			return ErrCloseTimeout
		}
	}
}
