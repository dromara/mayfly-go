package repository

import (
	"context"

	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type Role interface {
	base.Repo[*entity.Role]

	GetPageList(ctx context.Context, condition *entity.RoleQuery, orderBy ...string) (*model.PageResult[*entity.Role], error)

	ListByQuery(ctx context.Context, condition *entity.RoleQuery) ([]*entity.Role, error)
}

type AccountRole interface {
	base.Repo[*entity.AccountRole]

	GetPageList(ctx context.Context, condition *entity.RoleAccountQuery, orderBy ...string) (*model.PageResult[*entity.AccountRolePO], error)
}

type RoleResource interface {
	base.Repo[*entity.RoleResource]

	// 获取角色拥有的资源id数组，从role_resource表获取
	GetRoleResourceIds(ctx context.Context, roleId uint64) ([]uint64, error)

	GetRoleResources(ctx context.Context, roleId uint64, toEntity any) error
}
