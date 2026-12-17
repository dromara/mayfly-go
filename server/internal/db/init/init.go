package init

import (
	"mayfly-go/internal/db/api"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/infra/persistence"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		// 子资源种类先于组件装配注册：授权配置面与数据面判定都按种类键取契约，
		// 缺注册时的表现是「策略存不进去」或「策略存了不生效」，必须在启动期完成
		application.RegisterAccessKinds()
		persistence.InitIoc()
		application.InitIoc()
		api.InitIoc()
	})

	starter.AddInitFunc(application.Init)
	starter.AddTerminateFunc(Terminate)
}
