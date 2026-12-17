package application

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/docker/application/dto"
	"mayfly-go/internal/docker/dkm"
	"mayfly-go/internal/docker/domain/entity"
	"mayfly-go/internal/docker/domain/repository"
	"mayfly-go/internal/docker/imsg"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/stringx"
)

type Container interface {
	base.App[*entity.Container]

	GetContainerPage(condition *entity.ContainerQuery, orderBy ...string) (*model.PageResult[*entity.Container], error)

	// SaveContainer 保存容器配置信息
	SaveContainer(context.Context, *dto.SaveContainer) error

	// DeleteContainer 删除容器配置信息
	DeleteContainer(context.Context, uint64) error

	// GetContaienrCli 获取容器客户端
	GetContainerCli(context.Context, uint64) (*dkm.Client, error)
}

type containerAppImpl struct {
	base.AppImpl[*entity.Container, repository.Container]

	tagApp    tagapp.TagTreeService `inject:"T"`
	accessApp accessapp.Access      `inject:"T"`
}

var _ Container = (*containerAppImpl)(nil)

func (c *containerAppImpl) GetContainerPage(condition *entity.ContainerQuery, orderBy ...string) (*model.PageResult[*entity.Container], error) {
	return c.Repo.GetContainerPage(condition, orderBy...)
}

func (c *containerAppImpl) SaveContainer(ctx context.Context, saveContainer *dto.SaveContainer) error {
	container := saveContainer.Container
	tagCodePaths := saveContainer.TagCodePaths
	resourceType := tagentity.TagTypeContainer

	oldContainer := &entity.Container{
		Addr: container.Addr,
	}

	err := c.GetByCond(oldContainer)

	if container.Id == 0 {
		if err == nil {
			return errorx.NewBizI(ctx, imsg.ErrContainerConfExist)
		}

		// 生成随机编号
		container.Code = stringx.RandLower(10)

		return c.Tx(ctx, func(ctx context.Context) error {
			if err := c.Insert(ctx, container); err != nil {
				return err
			}

			return c.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
				ResourceTag: &tagdto.ResourceTag{
					Code: container.Code,
					Name: container.Name,
					Type: resourceType,
				},
				ParentTagCodePaths: tagCodePaths,
			})
		})
	}

	if err == nil && container.Id != oldContainer.Id {
		return errorx.NewBizI(ctx, imsg.ErrContainerConfExist)
	}
	if oldContainer.Code == "" {
		loaded, loadErr := c.GetById(container.Id)
		if loadErr != nil {
			return errorx.NewBiz("container not found")
		}
		oldContainer = loaded
	}

	// 校验当前操作者是否有权操作该资源，防止越权修改他人资源信息
	if err := c.accessApp.CheckByCode(ctx, int8(resourceType), oldContainer.Code); err != nil {
		return err
	}

	if err := c.Tx(ctx, func(ctx context.Context) error {
		if err := c.UpdateById(ctx, container); err != nil {
			return err
		}

		if oldContainer.Name != container.Name {
			if err := c.tagApp.UpdateTagName(ctx, tagentity.TagTypeContainer, oldContainer.Code, container.Name); err != nil {
				return err
			}
		}

		return c.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
			ResourceTag: &tagdto.ResourceTag{
				Code: oldContainer.Code,
				Name: container.Name,
				Type: resourceType,
			},
			ParentTagCodePaths: tagCodePaths,
		})
	}); err != nil {
		return err
	}
	// 提交成功后再关闭缓存客户端：连接参数可能已变，事务失败时配置未变，不得拆掉活跃会话
	if closeErr := dkm.CloseCli(container.Id); closeErr != nil {
		logx.Errorf("[docker] close container[%d] cli pool failed: %v", container.Id, closeErr)
	}
	return nil
}

func (c *containerAppImpl) DeleteContainer(ctx context.Context, id uint64) error {
	container, err := c.GetById(id)
	if err != nil {
		return err
	}

	if err := c.Tx(ctx, func(ctx context.Context) error {
		if err := c.DeleteById(ctx, id); err != nil {
			return err
		}

		return c.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
			ResourceTag: &tagdto.ResourceTag{
				Code: container.Code,
				Type: tagentity.TagTypeContainer,
			},
		})
	}); err != nil {
		return err
	}
	// 提交成功后再关闭缓存客户端：事务失败时配置未变，不得拆掉活跃会话
	if closeErr := dkm.CloseCli(id); closeErr != nil {
		logx.Errorf("[docker] close container[%d] cli pool failed: %v", id, closeErr)
	}
	return nil
}

func (c *containerAppImpl) GetContainerCli(ctx context.Context, id uint64) (*dkm.Client, error) {
	// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权
	containerConf, err := c.GetById(id)
	if err != nil {
		return nil, err
	}
	if err := c.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeContainer), containerConf.Code); err != nil {
		return nil, err
	}

	return dkm.GetCli(id, func(u uint64) (*dkm.ContainerServer, error) {
		return &dkm.ContainerServer{
			Id:   id,
			Addr: containerConf.Addr,
		}, nil
	})
}
