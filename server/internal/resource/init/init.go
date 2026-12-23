package init

import (
	"context"
	"mayfly-go/internal/resource/api"
	"mayfly-go/internal/resource/application"
	"mayfly-go/internal/resource/infra/persistence"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/starter"
)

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
	// 依赖注入完成后、对外服务前：重置上次进程中断残留的索引重建状态（方案 3.3：
	// 重建中状态落库裁决多实例，但中断残留必须自愈，否则该类型永久 fail-closed 无恢复入口）
	starter.AddInitFunc(func() {
		if err := application.GetResourceAttrDefApp().RecoverInterruptedRebuild(context.Background()); err != nil {
			logx.Warnf("resource interrupted rebuild recovery failed: %v", err)
		}
	})
}
