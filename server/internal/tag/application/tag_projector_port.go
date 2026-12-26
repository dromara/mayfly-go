package application

import "context"

// ResourceTagProjector 资源标签投影重算端口：凭证等宿主资源的从属对象变化后，
// 由资源模块的唯一投影写者按资源身份重算整棵标签子树（tag 域不反向依赖资源包）。
type ResourceTagProjector interface {
	// ReconcileResource 按宿主资源当前落库状态重建其标签子树（幂等）
	ReconcileResource(ctx context.Context, resourceType int8, resourceCode string) error
}
