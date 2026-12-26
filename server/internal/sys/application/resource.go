package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/sys/application/dto"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/sys/domain/repository"
	"mayfly-go/internal/sys/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"strings"
	"time"
)

type Resource interface {
	base.App[*entity.Resource]

	Save(ctx context.Context, entity *entity.Resource) error

	Delete(ctx context.Context, id uint64) error

	ChangeStatus(ctx context.Context, resourceId uint64, status int8) error

	Sort(ctx context.Context, re *entity.Resource) error

	GetAccountResources(ctx context.Context, accountId uint64, toEntity any) error

	GetResourceRoles(ctx context.Context, resourceId uint64) ([]*dto.ResourceRole, error)
}

type resourceAppImpl struct {
	base.AppImpl[*entity.Resource, repository.Resource]

	roleResourceRepo repository.RoleResource `inject:"T"`
	roleApp          Role                    `inject:"T"`
}

var _ Resource = (*resourceAppImpl)(nil)

func (r *resourceAppImpl) Save(ctx context.Context, resource *entity.Resource) error {
	// 更新操作
	if resource.Id != 0 {
		if resource.Code != "" {
			oldRes, err := r.GetById(ctx, resource.Id, "Code")
			if err != nil {
				return errorx.NewBiz("Resource does not exist")
			}
			// 如果修改了code，则校验新code是否存在
			if oldRes.Code != resource.Code {
				if err := r.checkCode(ctx, resource.Code); err != nil {
					return err
				}
			}
		}
		return r.UpdateById(ctx, resource)
	}

	// 生成随机八位唯一标识符
	ui := stringx.Rand(8)
	if pid := resource.Pid; pid != 0 {
		pResource, err := r.GetById(ctx, uint64(pid))
		if err != nil {
			return errorx.NewBiz("pid does not exist")
		}
		resource.UiPath = pResource.UiPath + ui + entity.ResourceUiPathSp
	} else {
		resource.UiPath = ui + entity.ResourceUiPathSp
	}
	// 默认启用状态
	if resource.Status == 0 {
		resource.Status = entity.ResourceStatusEnable
	}
	if err := r.checkCode(ctx, resource.Code); err != nil {
		return err
	}
	resource.Weight = int(time.Now().Unix())
	return r.Insert(ctx, resource)
}

func (r *resourceAppImpl) ChangeStatus(ctx context.Context, resourceId uint64, status int8) error {
	resource, err := r.GetById(ctx, resourceId)
	if err != nil {
		return errorx.NewBiz("Resource does not exist")
	}
	resource.Status = status
	return r.GetRepo().UpdateByUiPathLike(ctx, resource)
}

func (r *resourceAppImpl) Sort(ctx context.Context, sortResource *entity.Resource) error {
	resource, err := r.GetById(ctx, sortResource.Id)
	if err != nil {
		return errorx.NewBiz("Resource does not exist")
	}

	// 未改变父节点，则更新排序值即可
	if sortResource.Pid == resource.Pid {
		saveE := &entity.Resource{Weight: sortResource.Weight}
		saveE.Id = sortResource.Id
		return r.Save(ctx, saveE)
	}

	// 若资源原本唯一标识路径为：xxxx/yyyy/zzzz/，则获取其父节点路径标识 xxxx/yyyy/ 与自身节点标识 zzzz/
	splitStr := strings.Split(resource.UiPath, entity.ResourceUiPathSp)
	// 获取 zzzz/
	resourceUi := splitStr[len(splitStr)-2] + entity.ResourceUiPathSp
	// 获取父资源路径 xxxx/yyyy/
	var parentResourceUiPath string
	if len(splitStr) > 2 {
		parentResourceUiPath = strings.Split(resource.UiPath, resourceUi)[0]
	} else {
		parentResourceUiPath = resourceUi
	}

	newParentResourceUiPath := ""
	if sortResource.Pid != 0 {
		newParentResource, err := r.GetById(ctx, uint64(sortResource.Pid))
		if err != nil {
			return errorx.NewBiz("pid does not exist")
		}
		newParentResourceUiPath = newParentResource.UiPath
	}

	children, err := r.GetRepo().GetChildren(ctx, resource.UiPath)
	if err != nil {
		return err
	}
	for _, v := range children {
		if v.Id == sortResource.Id {
			continue
		}
		updateUiPath := &entity.Resource{}
		updateUiPath.Id = v.Id
		if parentResourceUiPath == resourceUi {
			updateUiPath.UiPath = newParentResourceUiPath + v.UiPath
		} else {
			updateUiPath.UiPath = strings.ReplaceAll(v.UiPath, parentResourceUiPath, newParentResourceUiPath)
		}
		// 子节点路径必须逐个成功：中途失败就返回，否则剩下的子节点仍指向旧父路径，
		// 菜单树会出现同一节点在旧位置仍可见、权限判定按旧路径失配
		if err := r.Save(ctx, updateUiPath); err != nil {
			return err
		}
	}

	// 更新零值使用map，因为pid=0表示根节点
	updateMap := collx.M{
		"pid":     sortResource.Pid,
		"weight":  sortResource.Weight,
		"ui_path": newParentResourceUiPath + resourceUi,
	}
	condition := new(entity.Resource)
	condition.Id = sortResource.Id
	return r.UpdateByCond(ctx, updateMap, condition)
}

func (r *resourceAppImpl) checkCode(ctx context.Context, code string) error {
	if strings.Contains(code, ",") {
		return errorx.NewBizI(ctx, imsg.ErrResourceCodeInvalid)
	}
	exists, err := r.Exists(ctx, &entity.Resource{Code: code})
	if err != nil {
		return err
	}
	if exists {
		return errorx.NewBizI(ctx, imsg.ErrResourceCodeExist)
	}
	return nil
}

func (r *resourceAppImpl) Delete(ctx context.Context, id uint64) error {
	resource, err := r.GetById(ctx, id)
	if err != nil {
		return errorx.NewBiz("Resource does not exist")
	}

	// 删除当前节点及其所有子节点。GetChildren 的 LIKE 前缀同时命中节点自身与整棵子树，
	// 因此这里必须遍历全部子节点：早先版本在循环体里直接 return，导致只删掉第一个子节点、
	// 其余子节点与节点自身都残留，菜单看似「删了但还在」
	children, err := r.GetRepo().GetChildren(ctx, resource.UiPath)
	if err != nil {
		return err
	}
	for _, v := range children {
		if err := r.GetRepo().DeleteById(ctx, v.Id); err != nil {
			return err
		}
		// 删除角色关联的资源信息
		if err := r.roleResourceRepo.DeleteByCond(ctx, &entity.RoleResource{ResourceId: v.Id}); err != nil {
			return err
		}
	}
	return nil
}

func (r *resourceAppImpl) GetAccountResources(ctx context.Context, accountId uint64, toEntity any) error {
	// 超级管理员返回所有
	if accountId == consts.AdminId {
		cond := &entity.Resource{
			Status: entity.ResourceStatusEnable,
		}
		return r.ListByCondToAny(ctx, model.NewModelCond(cond).OrderByAsc("pid").OrderByAsc("weight"), toEntity)
	}

	return r.GetRepo().GetAccountResources(ctx, accountId, toEntity)
}

func (r *resourceAppImpl) GetResourceRoles(ctx context.Context, resourceId uint64) ([]*dto.ResourceRole, error) {
	rr, err := r.roleApp.GetResourceRoles(ctx, resourceId)
	if err != nil {
		return nil, err
	}
	roleId2Rr := collx.ArrayToMap[*entity.RoleResource, uint64](rr, func(val *entity.RoleResource) uint64 { return val.RoleId })

	roleIds := collx.MapKeys(roleId2Rr)
	roles, err := r.roleApp.GetByIds(ctx, roleIds)
	if err != nil {
		return nil, err
	}

	return collx.ArrayMap[*entity.Role, *dto.ResourceRole](roles, func(val *entity.Role) *dto.ResourceRole {
		role := roleId2Rr[val.Id]
		return &dto.ResourceRole{
			RoleId:       val.Id,
			RoleName:     val.Name,
			RoleCode:     val.Code,
			RoleStatus:   val.Status,
			AllocateTime: role.CreateTime,
			Assigner:     role.Creator,
		}
	}), nil
}
