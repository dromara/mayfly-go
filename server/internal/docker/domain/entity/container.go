// Package entity 定义容器资源的领域模型（领域投影，不感知 t_resource 持久化细节）。
package entity

import resentity "mayfly-go/internal/resource/domain/entity"

// ContainerSpec 容器类型的内置扩展属性。
//
// 当前容器没有内置 extra 属性；保留类型化配置结构体，便于后续按「只加字段不改核心」的方式扩展。
type ContainerSpec struct{}

// Container 容器资源的领域投影：只持有稳定语义快照（Host 即 Docker 守护进程地址）与类型化配置。
type Container struct {
	resentity.ResourceSnapshot
	Spec ContainerSpec
}

// NewContainer 由稳定快照构造领域投影
func NewContainer(snap *resentity.ResourceSnapshot) *Container {
	if snap == nil {
		return nil
	}
	return &Container{ResourceSnapshot: *snap}
}
