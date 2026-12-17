package application

import "mayfly-go/pkg/ioc"

func InitIoc() {
	ioc.Register(new(accessAppImpl))
	ioc.Register(new(policySourceImpl))
	ioc.Register(new(policyAppImpl))
	ioc.Register(new(policyCacheSync))
}

// GetAccess 获取授权门面。模块内需要判定时优先注入 access.Access，
// 仅在包级初始化等无法注入的场景使用本函数。
func GetAccess() Access {
	return ioc.Get[Access]()
}
