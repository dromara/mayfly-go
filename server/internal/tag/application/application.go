package application

import (
	"mayfly-go/pkg/ioc"
)

func InitIoc() {
	ioc.Register(new(tagTreeAppImpl))
	ioc.Register(new(teamAppImpl))
	ioc.Register(new(resourceAuthCertAppImpl))
	ioc.Register(new(resourceOpLogAppImpl))
	ioc.Register(new(tagTreeRelateAppImpl))
}

func GetResourceOpLogApp() ResourceOpLog {
	return ioc.Get[ResourceOpLog]()
}

// GetTagTreeReader 返回标签树只读能力视图，供只需读取标签/资源可达集合的跨模块调用方按窄接口依赖
func GetTagTreeReader() TagTreeReader {
	return ioc.Get[TagTreeReader]()
}
