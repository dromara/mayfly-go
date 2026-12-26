package application

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

// 资源生命周期：删除与启停（含 DeleteGuard 与连接池回收）。

func (s *resourceAppImpl) Delete(ctx context.Context, code string) error {
	// 删除只需判断存活与基础字段，按公开列投影读取，不读取密文列
	old, err := s.loadLivePublic(ctx, code)
	if err != nil {
		return err
	}
	if err := s.checkAccess(ctx, old.Type, old.Code, true); err != nil {
		return err
	}
	rt, err := getRuntime(old.Type)
	if err != nil {
		return err
	}
	def := &rt.def
	if g := rt.guard.get(); g != nil {
		if rg, ok := g.(DeleteReleaseGuard); ok {
			release, releaseErr := rg.GuardDeleteWithRelease(ctx, old)
			if releaseErr != nil {
				return releaseErr
			}
			if release != nil {
				defer release()
			}
		} else if err := g.GuardDelete(ctx, old); err != nil {
			return err
		}
	}
	err = base.Tx(ctx, func(txCtx context.Context) error {
		if err := s.resourceRepo.SoftDelete(txCtx, old.Code); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return ErrResourceNotFound
			}
			return err
		}
		// 类型专属从属数据清理与资源删除同事务：清理失败整体回滚，不留半删状态
		if c := rt.cleaner.get(); c != nil {
			if err := c.CleanupDelete(txCtx, old); err != nil {
				return err
			}
		}
		if err := attrIndexDeleteByResource(txCtx, s.indexRepo, old.Type, old.Code); err != nil {
			return err
		}
		if err := s.changeRepo.Insert(txCtx, &entity.ResourceChange{
			ResourceCode: old.Code, ResourceType: old.Type, Action: entity.ChangeActionDelete, Diff: "[]",
		}); err != nil {
			return err
		}
		if def.Capabilities.UsesAuthCert && s.authCertApp != nil {
			// 仅同步凭证事实行（清空），标签树删除由下面的 RemoveResource 统一完成
			if _, err := s.authCertApp.SyncResourceAuthCerts(txCtx, &tagdto.RelateAuthCert{
				ResourceCode: old.Code,
				ResourceType: tagentity.TagType(old.Type),
				AuthCerts:    []*tagentity.ResourceAuthCert{},
			}); err != nil {
				return err
			}
		}
		// 资源标签子树由唯一投影写者按资源身份移除（连同后代与团队关联）
		if err := s.RemoveResource(txCtx, old.Type, old.Code); err != nil {
			return err
		}
		notifyListenerAfterCommit(txCtx, rt.listener.get(), old, func(c context.Context, l ChangeListener, r *entity.Resource) {
			l.AfterDelete(c, r)
		})
		return nil
	})
	return err
}

func (s *resourceAppImpl) ChangeStatus(ctx context.Context, code string, status int8) error {
	if status != entity.StatusEnable && status != entity.StatusDisable {
		return newAttrErr(ErrInvalidAttr, imsg.ErrStatusInvalid, "invalid status")
	}
	// 启停只需判断存活与状态，按公开列投影读取，不读取密文列
	old, err := s.loadLivePublic(ctx, code)
	if err != nil {
		return err
	}
	if err := s.checkAccess(ctx, old.Type, old.Code, true); err != nil {
		return err
	}
	// 同状态重复启停幂等：不写变更记录、不回调监听器
	if old.Status == status {
		return nil
	}
	// 启停是全类型统一能力（t_resource.status 公共列）：不再按类型能力位分支，
	// 停用资源由快照入口（GetSnapshotByCode/ListSnapshots*）拒绝被连接构建消费
	rt, err := getRuntime(old.Type)
	if err != nil {
		return err
	}
	return base.Tx(ctx, func(txCtx context.Context) error {
		if err := s.resourceRepo.UpdateStatus(txCtx, old.Code, status); err != nil {
			return err
		}
		if err := s.changeRepo.Insert(txCtx, &entity.ResourceChange{
			ResourceCode: old.Code, ResourceType: old.Type, Action: entity.ChangeActionStatus,
			Diff: fmt.Sprintf(`[{"key":"status","old":%d,"new":%d}]`, old.Status, status),
		}); err != nil {
			return err
		}
		nr := *old
		nr.Status = status
		notifyListenerAfterCommit(txCtx, rt.listener.get(), &nr, func(c context.Context, l ChangeListener, r *entity.Resource) {
			l.AfterSave(c, r)
		})
		return nil
	})
}
