package api

import "mayfly-go/pkg/ioc"

func InitIoc() {
	ioc.Register(new(Resource))
	ioc.Register(new(ResourceAttr))
}
