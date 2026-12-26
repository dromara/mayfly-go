package init

import (
	"context"
	"mayfly-go/internal/resource/api"
	"mayfly-go/internal/resource/application"
	"mayfly-go/internal/resource/infra/persistence"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/starter"
	"time"
)

// rebuildRecoveryInterval 索引重建状态周期自愈间隔：重建中状态落库裁决多实例，
// 中断残留的 rebuilding 行会让对应类型永久 fail-closed 且无恢复入口，需要运行期持续收敛
const rebuildRecoveryInterval = 3 * time.Minute

// init 注册资源模块的 IOC 组件。
//
// server/main.go 引入本包；并在启动时调用 application.ValidateStartup()
// 做「可统一管理类型全部已注册」的启动自检。
func init() {
	starter.AddInitIocFunc(func() {
		persistence.InitIoc()
		application.InitIoc()
		application.InitAttrDefIoc()
		api.InitIoc()
	})
	// 依赖注入完成后：启动时先自愈一次上次中断残留的索引重建状态，随后周期巡检，
	// 使其它实例中断残留的 rebuilding 行在本进程运行期间也能被收敛
	starter.AddInitFunc(func() {
		recoverOnce := func() {
			ctx := contextx.WithTraceId(context.Background())
			if err := application.GetResourceAttrDefApp().RecoverInterruptedRebuild(ctx); err != nil {
				logx.WarnfContext(ctx, "resource interrupted rebuild recovery failed: %v", err)
			}
		}
		recoverOnce()
		ticker := time.NewTicker(rebuildRecoveryInterval)
		defer ticker.Stop()
		for range ticker.C {
			recoverOnce()
		}
	})
}
