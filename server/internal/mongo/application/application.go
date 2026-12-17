package application

import (
	"mayfly-go/pkg/ioc"
)

func InitIoc() {
	// 种类注册与判定点同批：RegisterAccessKinds 只负责注册，接线在 mongoDataAppImpl 各入口
	RegisterAccessKinds()
	ioc.Register(new(mongoAppImpl))
	ioc.Register(new(mongoDataAppImpl))
	ioc.Register(new(collectionAclAppImpl))
}
