package application

import (
	"context"
	"strings"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
)

// 分页列表的整页装配：类型运行时/状态与关系（标签路径、授权凭证）按整页批量取回，
// 查询次数固定，不随页大小线性增长。

// pageVOs 列表行转 VO：单类型复用已取运行时/状态，跨类型一次预载全部类型状态；
// 标签路径与授权凭证按整页资源集合各批量查询一次（按资源类型开放能力位决定是否加载凭证）。
func (s *resourceAppImpl) pageVOs(ctx context.Context, list []*entity.Resource, typ int8, rt *typeRuntime, state *entity.ResourceTypeState) ([]*dto.ResourceVO, error) {
	vos := make([]*dto.ResourceVO, 0, len(list))
	if len(list) == 0 {
		return vos, nil
	}
	rtByType := map[int8]*typeRuntime{}
	stateByType := map[int8]*entity.ResourceTypeState{}
	if typ != 0 {
		rtByType[typ] = rt
		stateByType[typ] = state
	} else {
		states, err := s.preloadTypeStates(ctx)
		if err != nil {
			return nil, err
		}
		stateByType = states
	}
	rowRts := make([]*typeRuntime, len(list))
	rowStates := make([]*entity.ResourceTypeState, len(list))
	tagResources := make(map[int8][]string)
	certResources := make(map[int8][]string)
	for i, r := range list {
		rowRt, rowState, err := s.runtimeForRow(ctx, r.Type, rtByType, stateByType)
		if err != nil {
			return nil, err
		}
		rowRts[i], rowStates[i] = rowRt, rowState
		tagResources[r.Type] = append(tagResources[r.Type], r.Code)
		if rowRt.def.Capabilities.UsesAuthCert {
			certResources[r.Type] = append(certResources[r.Type], r.Code)
		}
	}
	tagPathsByType := s.batchTagPaths(ctx, tagResources)
	certsByType, err := s.batchAuthCerts(ctx, certResources)
	if err != nil {
		return nil, err
	}
	for i, r := range list {
		vos = append(vos, s.toVOWithRelations(r, rowRts[i], rowStates[i], tagPathsByType[r.Type][r.Code], certsByType[r.Type][r.Code]))
	}
	s.filterVisibleAuthCerts(ctx, vos)
	return vos, nil
}

// filterVisibleAuthCerts 按当前登录账号裁剪资源 VO 的授权凭证列表：
// 账号仅被授权到某资源下部分凭证时，资源列表/详情不得回显同实例其它凭证（编码与用户名）。
// 管理员、无登录账号（系统内部调用）不裁剪；按 (宿主资源编码, 凭证编码) 对匹配账号可见凭证。
func (s *resourceAppImpl) filterVisibleAuthCerts(ctx context.Context, vos []*dto.ResourceVO) {
	la := contextx.GetLoginAccount(ctx)
	if s.tagApp == nil || la == nil || la.Id == consts.AdminId || len(vos) == 0 {
		return
	}
	types := make(map[int8]struct{}, 2)
	for _, vo := range vos {
		if vo == nil || len(vo.AuthCerts) == 0 {
			continue
		}
		types[vo.Type] = struct{}{}
	}
	if len(types) == 0 {
		return
	}
	visibleByType := make(map[int8]map[string]struct{}, len(types))
	for typ := range types {
		visibleByType[typ] = s.visibleAuthCertScopes(ctx, la.Id, typ)
	}
	for _, vo := range vos {
		if vo == nil || len(vo.AuthCerts) == 0 {
			continue
		}
		visible, ok := visibleByType[vo.Type]
		if !ok {
			continue
		}
		voCode := strings.ToLower(vo.Code)
		filtered := make([]*tagentity.ResourceAuthCert, 0, len(vo.AuthCerts))
		for _, ac := range vo.AuthCerts {
			if ac == nil {
				continue
			}
			if _, ok := visible[voCode+"\x00"+strings.ToLower(ac.Code)]; ok {
				filtered = append(filtered, ac)
			}
		}
		vo.AuthCerts = filtered
	}
}

// visibleAuthCertScopes 账号在指定资源类型下可达的授权凭证集合（key 为 宿主资源编码 + \x00 + 凭证编码，按 [资源类型, 凭证类型] 类型链查询）
func (s *resourceAppImpl) visibleAuthCertScopes(ctx context.Context, accountId uint64, resourceType int8) map[string]struct{} {
	scopes := s.tagApp.GetVisibleAuthCertHosts(ctx, accountId, tagentity.TagType(resourceType))
	visible := make(map[string]struct{}, len(scopes))
	for code, hosts := range scopes {
		for _, host := range hosts {
			visible[host+"\x00"+code] = struct{}{}
		}
	}
	return visible
}

// runtimeForRow 取单行资源对应的类型运行时与状态（按类型缓存，避免跨类型列表逐行重查）
func (s *resourceAppImpl) runtimeForRow(ctx context.Context, typ int8, rtByType map[int8]*typeRuntime, stateByType map[int8]*entity.ResourceTypeState) (*typeRuntime, *entity.ResourceTypeState, error) {
	rt := rtByType[typ]
	if rt == nil {
		var err error
		rt, err = getRuntime(typ)
		if err != nil {
			return nil, nil, err
		}
		rtByType[typ] = rt
	}
	state := stateByType[typ]
	if state == nil {
		var err error
		state, err = s.getState(ctx, typ, rt)
		if err != nil {
			return nil, nil, err
		}
		stateByType[typ] = state
	}
	return rt, state, nil
}

// batchTagPaths 批量取回整页资源节点的标签路径（按资源类型与 code 分组）。
// 查询失败由标签门面按 fail-closed 返回空分组（与逐条 ListTagPathByTypeAndCode 的兜底口径一致）。
func (s *resourceAppImpl) batchTagPaths(ctx context.Context, resources map[int8][]string) map[int8]map[string][]string {
	if s.tagApp == nil || len(resources) == 0 {
		return map[int8]map[string][]string{}
	}
	return s.tagApp.ListTagPathsByResources(ctx, resources)
}

// batchAuthCerts 批量取回整页资源的授权凭证（按资源类型与 code 分组）。
// 查询失败直接上抛（与逐条 toVO 读取凭证失败返回错误同口径），不得静默返回空凭证集。
func (s *resourceAppImpl) batchAuthCerts(ctx context.Context, resources map[int8][]string) (map[int8]map[string][]*tagentity.ResourceAuthCert, error) {
	if s.authCertApp == nil || len(resources) == 0 {
		return map[int8]map[string][]*tagentity.ResourceAuthCert{}, nil
	}
	certs, err := s.authCertApp.ListResourceAuthCertsByResources(ctx, resources)
	if err != nil {
		return nil, err
	}
	return certs, nil
}

// preloadTypeStates 一次取出全部类型状态，供跨类型列表按类型取用；
// 缺失状态的类型仍由 runtimeForRow 经 getState 走默认状态初始化。
func (s *resourceAppImpl) preloadTypeStates(ctx context.Context) (map[int8]*entity.ResourceTypeState, error) {
	list, err := s.stateRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int8]*entity.ResourceTypeState, len(list))
	for _, st := range list {
		if st != nil {
			out[st.ResourceType] = st
		}
	}
	return out, nil
}
