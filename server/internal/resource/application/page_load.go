package application

import (
	"context"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/logx"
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
	certsByType := s.batchAuthCerts(ctx, certResources)
	for i, r := range list {
		vos = append(vos, s.toVOWithRelations(r, rowRts[i], rowStates[i], tagPathsByType[r.Type][r.Code], certsByType[r.Type][r.Code]))
	}
	return vos, nil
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
// 查询失败按 fail-soft 记警告并返回空分组（与逐条 listAuthCerts 的兜底口径一致）。
func (s *resourceAppImpl) batchAuthCerts(ctx context.Context, resources map[int8][]string) map[int8]map[string][]*tagentity.ResourceAuthCert {
	if s.authCertApp == nil || len(resources) == 0 {
		return map[int8]map[string][]*tagentity.ResourceAuthCert{}
	}
	certs, err := s.authCertApp.ListResourceAuthCertsByResources(ctx, resources)
	if err != nil {
		logx.Warnf("batch load resource auth certs failed: %v", err)
		return map[int8]map[string][]*tagentity.ResourceAuthCert{}
	}
	return certs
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
