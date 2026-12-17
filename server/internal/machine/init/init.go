package init

import (
	"mayfly-go/internal/machine/api"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/infra/persistence"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		persistence.InitIoc()
		application.InitIoc()
		api.InitIoc()
	})

	// 对象种类注册在装配期完成：授权策略的保存校验依赖种类声明，
	// 晚于首次请求注册会让「刚启动时的第一批保存」看到未注册种类而拒绝
	starter.AddInitIocFunc(application.RegisterAccessKinds)

	starter.AddInitFunc(application.Init)
}
