package application

import (
	"context"
	"errors"
	"strings"

	"mayfly-go/internal/resource/domain/entity"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
)

// ResourceTagProjector 资源标签子树的唯一写者：全系统对 t_tag_tree 资源节点的增删改都必须经它按
// 「资源身份 + 期望子树」对账完成。资源保存/删除、凭证增删改、库配置增删改只表达业务事实，
// 不再自行拼接或改动标签树；投影器按类型运行时（内置凭证节点 + TagNodeProvider）重建整树，
// 由 tag 层 SaveResourceTag 做整树对账（补缺量、删多量、同步改名、换分组原地改前缀复用旧行），
// 事务内同步执行保持强一致。
type ResourceTagProjector interface {
	// ReconcileResource 按库中现状（资源行、凭证、既有标签路径与 provider 子节点）重建资源标签子树（幂等）。
	// 资源不存在/已删除时收敛为移除残留子树。
	ReconcileResource(ctx context.Context, resourceType int8, resourceCode string) error

	// RemoveResource 删除资源及其全部后代标签节点（幂等）
	RemoveResource(ctx context.Context, resourceType int8, resourceCode string) error
}

var _ ResourceTagProjector = (*resourceAppImpl)(nil)

// ReconcileResource 外部触发入口：库配置、凭证等从属对象变更后，由宿主资源的投影重算整棵子树。
func (s *resourceAppImpl) ReconcileResource(ctx context.Context, resourceType int8, resourceCode string) error {
	if s.tagWriter == nil {
		return nil
	}
	if resourceCode == "" {
		return errorx.NewBiz("resource code cannot be empty")
	}
	rt, err := getRuntime(resourceType)
	if err != nil {
		return err
	}
	res, err := resFullByCode(ctx, s.resourceRepo, resourceCode, false)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			// 资源已不存在：期望态为无标签节点，幂等清掉可能的残留
			return s.RemoveResource(ctx, resourceType, resourceCode)
		}
		return err
	}
	if res.Type != resourceType {
		return errorx.NewBizf("resource type mismatch: code=%s type=%d, want %d", resourceCode, res.Type, resourceType)
	}
	var certs []*tagentity.ResourceAuthCert
	if rt.def.Capabilities.UsesAuthCert && s.authCertApp != nil {
		certs, err = s.authCertApp.ListResourceAuthCerts(ctx, tagentity.TagType(resourceType), resourceCode)
		if err != nil {
			return err
		}
	}
	tagPaths, err := s.listTagPaths(ctx, resourceType, resourceCode)
	if err != nil {
		return err
	}
	return s.syncResourceTags(ctx, rt, res, certs, tagPaths, false)
}

// RemoveResource 删除资源标签子树（经 tag 层整棵前缀删除，连同团队关联一并清理）
func (s *resourceAppImpl) RemoveResource(ctx context.Context, resourceType int8, resourceCode string) error {
	if s.tagWriter == nil {
		return nil
	}
	return s.tagWriter.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
		ParentTagCodePaths: []string{},
		ResourceTag: &tagdto.ResourceTag{
			Code: resourceCode,
			Type: tagentity.TagType(resourceType),
		},
	})
}

// resolveCertPublicNames 收集凭证中公共引用指向的公共凭证编码，解析其可读显示名供标签树凭证节点命名。
func (s *resourceAppImpl) resolveCertPublicNames(ctx context.Context, certs []*tagentity.ResourceAuthCert) (map[string]string, error) {
	if s.authCertApp == nil || len(certs) == 0 {
		return nil, nil
	}
	codes := make([]string, 0, len(certs))
	for _, ac := range certs {
		if ac == nil || ac.CiphertextType != tagentity.AuthCertCiphertextTypePublic {
			continue
		}
		refCode := strings.TrimSpace(ac.Ciphertext)
		if refCode == "" {
			refCode = strings.TrimSpace(ac.Username)
		}
		if refCode != "" {
			codes = append(codes, refCode)
		}
	}
	if len(codes) == 0 {
		return nil, nil
	}
	return s.authCertApp.GetPublicAuthCertNames(ctx, codes)
}

// syncResourceTags 资源保存/对账共用核心：构建完整标签子树并交给唯一写者落库。
// tagPaths 为当前有效标签路径（完整 codePath 或父标签路径均可），统一收敛为父标签路径后投影；
// 为空表示不挂载任何父标签（资源子树将被移除）。
func (s *resourceAppImpl) syncResourceTags(ctx context.Context, rt *typeRuntime, r *entity.Resource, certs []*tagentity.ResourceAuthCert, tagPaths []string, isCreate bool) error {
	if s.tagWriter == nil {
		return nil
	}
	if isCreate && len(tagPaths) == 0 {
		return nil
	}
	// 统一收敛为父标签路径：调用方（既有标签回填或请求体标签）可能传完整路径，
	// 不收敛会让资源节点被再挂到自己下面，产生重复路径脏数据
	parentPaths := parentTagPaths(tagPaths)
	// 公共引用凭证的节点显示名取被引用公共凭证可读名，不展示内部引用编码
	publicNames, err := s.resolveCertPublicNames(ctx, certs)
	if err != nil {
		return err
	}
	// 先组装并投影守卫（投影失败不产生任何副作用，保存事务整体回滚）
	root, err := buildResourceTagTree(ctx, rt, r, certs, publicNames, parentPaths)
	if err != nil {
		return err
	}
	return s.tagWriter.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
		ParentTagCodePaths: parentPaths,
		ResourceTag:        root,
	})
}
