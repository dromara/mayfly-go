package application

import (
	"context"
	"mayfly-go/internal/sys/consts"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/internal/sys/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"time"
)

type Role interface {
	base.App[*entity.Role]

	GetPageList(ctx context.Context, condition *entity.RoleQuery, orderBy ...string) (*model.PageResult[*entity.Role], error)

	ListByQuery(ctx context.Context, condition *entity.RoleQuery) ([]*entity.Role, error)

	SaveRole(ctx context.Context, role *entity.Role) error

	DeleteRole(ctx context.Context, id uint64) error

	GetRoleResourceIds(ctx context.Context, roleId uint64) ([]uint64, error)

	GetRoleResources(ctx context.Context, roleId uint64, toEntity any) error

	GetResourceRoles(ctx context.Context, resourceId uint64) ([]*entity.RoleResource, error)

	// 保存角色资源关联记录
	SaveRoleResource(ctx context.Context, roleId uint64, resourceIds []uint64) error

	// 关联账号角色
	RelateAccountRole(ctx context.Context, accountId, roleId uint64, relateType consts.AccountRoleRelateType) error

	// 获取账号关联角色
	GetAccountRoles(ctx context.Context, accountId uint64) ([]*entity.AccountRole, error)

	// GetAccountRoleIds 账号关联的角色 id 列表（授权主体的窄能力：
	// 授权门面只需要 id，不依赖角色实体）
	GetAccountRoleIds(ctx context.Context, accountId uint64) ([]uint64, error)

	// 获取角色关联的用户信息
	GetRoleAccountPage(ctx context.Context, condition *entity.RoleAccountQuery, orderBy ...string) (*model.PageResult[*entity.AccountRolePO], error)
}

type roleAppImpl struct {
	base.AppImpl[*entity.Role, repository.Role]

	accountRoleRepo  repository.AccountRole  `inject:"T"`
	roleResourceRepo repository.RoleResource `inject:"T"`
}

var _ Role = (*roleAppImpl)(nil)

func (m *roleAppImpl) GetPageList(ctx context.Context, condition *entity.RoleQuery, orderBy ...string) (*model.PageResult[*entity.Role], error) {
	return m.GetRepo().GetPageList(ctx, condition, orderBy...)
}

func (m *roleAppImpl) ListByQuery(ctx context.Context, condition *entity.RoleQuery) ([]*entity.Role, error) {
	return m.GetRepo().ListByQuery(ctx, condition)
}

func (m *roleAppImpl) SaveRole(ctx context.Context, role *entity.Role) error {
	if role.Id != 0 {
		// code不可更改，防止误传
		role.Code = ""
		return m.UpdateById(ctx, role)
	}

	// 角色编码是权限语义的一部分：以 COMMON 开头的角色，其资源对所有账号生效（见
	// resourceRepoImpl.GetAccountResources 的公共角色分支）。不查重会让两个同码角色各自持有
	// 不同授权而无法区分，也会让「新建一个 COMMON* 编码的角色」成为给全员放权的捷径。
	// 按未删除行精确查重（ListByCond 等值匹配，不像 ListByQuery 那样 LIKE），已删角色的编码可复用
	existed, err := m.ListByCond(ctx, &entity.Role{Code: role.Code})
	if err != nil {
		return err
	}
	if len(existed) > 0 {
		return errorx.NewBizI(ctx, imsg.ErrRoleCodeExist)
	}

	role.Status = 1
	return m.Insert(ctx, role)
}

func (m *roleAppImpl) DeleteRole(ctx context.Context, id uint64) error {
	// 删除角色与资源账号的关联关系
	return m.Tx(ctx, func(ctx context.Context) error {
		return m.DeleteById(ctx, id)
	}, func(ctx context.Context) error {
		return m.roleResourceRepo.DeleteByCond(ctx, &entity.RoleResource{RoleId: id})
	}, func(ctx context.Context) error {
		return m.accountRoleRepo.DeleteByCond(ctx, &entity.AccountRole{RoleId: id})
	})
}

func (m *roleAppImpl) GetRoleResourceIds(ctx context.Context, roleId uint64) ([]uint64, error) {
	return m.roleResourceRepo.GetRoleResourceIds(ctx, roleId)
}

func (m *roleAppImpl) GetRoleResources(ctx context.Context, roleId uint64, toEntity any) error {
	return m.roleResourceRepo.GetRoleResources(ctx, roleId, toEntity)
}

func (m *roleAppImpl) GetResourceRoles(ctx context.Context, resourceId uint64) ([]*entity.RoleResource, error) {
	return m.roleResourceRepo.SelectByCond(ctx, &entity.RoleResource{ResourceId: resourceId})
}

func (m *roleAppImpl) SaveRoleResource(ctx context.Context, roleId uint64, resourceIds []uint64) error {
	oIds, err := m.GetRoleResourceIds(ctx, roleId)
	if err != nil {
		return err
	}

	addIds, delIds, _ := collx.ArrayCompare(resourceIds, oIds)

	la := contextx.GetLoginAccount(ctx)
	createTime := time.Now()
	creator := la.Username
	creatorId := la.Id
	undeleted := model.ModelUndeleted

	addVals := make([]*entity.RoleResource, 0)
	for _, v := range addIds {
		rr := &entity.RoleResource{RoleId: roleId, ResourceId: v, CreateTime: &createTime, CreatorId: creatorId, Creator: creator}
		rr.IsDeleted = undeleted
		addVals = append(addVals, rr)
	}

	return m.Tx(ctx, func(ctx context.Context) error {
		if len(addVals) > 0 {
			return m.roleResourceRepo.BatchInsert(ctx, addVals)
		}
		return nil
	}, func(ctx context.Context) error {
		if len(delIds) > 0 {
			// 删旧必须限定 role_id：只按 resource_id 删会顺带软删其他角色（含 COMMON 公共基线）
			// 对同一批资源的授权，给一个角色缩权就会让其他角色集体丢权限
			return m.roleResourceRepo.DeleteByCond(ctx, model.NewCond().Eq("role_id", roleId).In("resource_id", delIds))
		}
		return nil
	})
}

func (m *roleAppImpl) RelateAccountRole(ctx context.Context, accountId, roleId uint64, relateType consts.AccountRoleRelateType) error {
	accountRole := &entity.AccountRole{AccountId: accountId, RoleId: roleId}
	if relateType == consts.AccountRoleUnbind {
		return m.accountRoleRepo.DeleteByCond(ctx, accountRole)
	}

	err := m.accountRoleRepo.GetByCond(ctx, accountRole)
	if err == nil {
		return errorx.NewBiz("The user already owns the role")
	}

	la := contextx.GetLoginAccount(ctx)
	createTime := time.Now()
	accountRole.Creator = la.Username
	accountRole.CreatorId = la.Id
	accountRole.CreateTime = &createTime
	return m.accountRoleRepo.Insert(ctx, accountRole)
}

func (m *roleAppImpl) GetAccountRoles(ctx context.Context, accountId uint64) ([]*entity.AccountRole, error) {
	return m.accountRoleRepo.SelectByCond(ctx, &entity.AccountRole{AccountId: accountId})
}

// GetAccountRoleIds 账号关联的角色 id（授权主体的唯一取数入口，避免调用方各写一份展开）
func (m *roleAppImpl) GetAccountRoleIds(ctx context.Context, accountId uint64) ([]uint64, error) {
	roles, err := m.GetAccountRoles(ctx, accountId)
	if err != nil {
		return nil, err
	}
	roleIds := make([]uint64, 0, len(roles))
	for _, role := range roles {
		roleIds = append(roleIds, role.RoleId)
	}
	return roleIds, nil
}

func (m *roleAppImpl) GetRoleAccountPage(ctx context.Context, condition *entity.RoleAccountQuery, orderBy ...string) (*model.PageResult[*entity.AccountRolePO], error) {
	return m.accountRoleRepo.GetPageList(ctx, condition, orderBy...)
}
