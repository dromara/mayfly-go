package init

import (
	accessapi "mayfly-go/internal/access/api"
	accessapp "mayfly-go/internal/access/application"
	accesspersistence "mayfly-go/internal/access/infra/persistence"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		// 本模块只注册自己的组件；它依赖的资源可达性判定（ScopeChecker）由标签树模块提供，
		// 注入统一在装配期完成，故不在此处关心标签树的注册顺序
		accesspersistence.InitIoc()
		accessapp.InitIoc()
		accessapi.InitIoc()
	})

	// 多实例策略缓存失效订阅：未配置 Redis 时为空操作（回退 TTL 生效）
	starter.AddInitFunc(accessapp.StartPolicyCacheSync)
}
