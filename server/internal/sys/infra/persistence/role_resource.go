package persistence

import (
	"context"

	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/pkg/base"
)

type roleResourceRepoImpl struct {
	base.RepoImpl[*entity.RoleResource]
}

var _ repository.RoleResource = (*roleResourceRepoImpl)(nil)

func newRoleResourceRepo() repository.RoleResource {
	return &roleResourceRepoImpl{}
}

// 获取角色拥有的资源id数组
func (m *roleResourceRepoImpl) GetRoleResourceIds(ctx context.Context, roleId uint64) ([]uint64, error) {
	rrs, err := m.SelectByCond(ctx, &entity.RoleResource{RoleId: roleId}, "ResourceId")
	if err != nil {
		return nil, err
	}

	rids := make([]uint64, 0, len(rrs))
	for _, v := range rrs {
		rids = append(rids, v.ResourceId)
	}
	return rids, nil
}

func (m *roleResourceRepoImpl) GetRoleResources(ctx context.Context, roleId uint64, toEntity any) error {
	sql := "SELECT rr.creator AS creator, rr.create_time AS create_time, rr.resource_id AS id, r.pid AS pid, " +
		"r.name AS name, r.code AS code, r.type AS type, r.status AS status, r.meta " +
		"FROM t_sys_role_resource rr JOIN t_sys_resource r ON rr.resource_id = r.id " +
		"WHERE rr.role_id = ? AND rr.is_deleted = 0 AND r.is_deleted = 0 " +
		"ORDER BY r.pid ASC, r.weight ASC"
	return m.SelectBySQL(ctx, sql, toEntity, roleId)
}
