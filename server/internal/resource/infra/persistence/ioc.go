package persistence

import (
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/pkg/ioc"
)

// InitIoc 注册资源模块仓储实现（按类型注入到应用层的窄接口）
func InitIoc() {
	ioc.Register(&resourceRepoImpl{})
	ioc.Register(&attrDefRepoImpl{})
	ioc.Register(&attrIndexRepoImpl{})
	ioc.Register(&changeRepoImpl{})
	ioc.Register(&typeStateRepoImpl{})
}

// 以下构造函数供模块内单测直接组装应用服务（生产环境走 IOC 注入）
func NewResourceRepo() repository.Resource   { return &resourceRepoImpl{} }
func NewAttrDefRepo() repository.AttrDef     { return &attrDefRepoImpl{} }
func NewAttrIndexRepo() repository.AttrIndex { return &attrIndexRepoImpl{} }
func NewChangeRepo() repository.Change       { return &changeRepoImpl{} }
func NewTypeStateRepo() repository.TypeState { return &typeStateRepoImpl{} }
