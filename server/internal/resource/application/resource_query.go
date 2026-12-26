package application

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/model"
	"time"
)

// 资源查询：访问校验、详情/快照读取、分页列表、计数与可达性（按类型/标签/属性筛选）。

// checkAccess 对象级可达校验（统一资源管理 API 的越权闸门，走全站 access 门面）：
// write=true 要求完整可达（保存/删除/启停/测试连接），write=false 浏览型鉴权（详情/变更史，
// 只被授权到叶子时也能展开父级）。沿用门面约定：ctx 无登录账号视为系统内部调用直接放行
func (s *resourceAppImpl) checkAccess(ctx context.Context, typ int8, code string, write bool) error {
	if s.accessApp == nil {
		return nil
	}
	if write {
		return s.accessApp.CheckByCode(ctx, typ, code)
	}
	return s.accessApp.CheckBranchByCode(ctx, typ, code)
}

// loadLiveResource 读取未删除的资源整行（含密文列，供保存/测试连接等写路径使用）
func (s *resourceAppImpl) loadLiveResource(ctx context.Context, code string) (*entity.Resource, error) {
	res, err := resFullByCode(ctx, s.resourceRepo, code, true)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	if res.IsDeleted == model.ModelDeleted {
		return nil, ErrResourceNotFound
	}
	return res, nil
}

// loadLivePublic 读取未删除的资源公开投影（删除/启停等只需存活与基础字段的写路径使用，不读密文列）
func (s *resourceAppImpl) loadLivePublic(ctx context.Context, code string) (*entity.Resource, error) {
	res, err := resByCodeWithDeleted(ctx, s.resourceRepo, code)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	if res.IsDeleted == model.ModelDeleted {
		return nil, ErrResourceNotFound
	}
	return res, nil
}

func (s *resourceAppImpl) GetByCode(ctx context.Context, code string) (*dto.ResourceVO, error) {
	res, err := resByCode(ctx, s.resourceRepo, code)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	if err := s.checkAccess(ctx, res.Type, res.Code, false); err != nil {
		return nil, err
	}
	rt, err := getRuntime(res.Type)
	if err != nil {
		return nil, err
	}
	state, err := s.getState(ctx, res.Type, rt)
	if err != nil {
		return nil, err
	}
	return s.toVO(ctx, res, rt, state)
}

// GetTypeByCode 按资源 code 读取其类型（公开列投影，不做详情装配与关系查询）：
// 供 API 层按资源类型取功能权限码，避免为取一个 type 触发完整 VO 加载。
func (s *resourceAppImpl) GetTypeByCode(ctx context.Context, code string) (int8, error) {
	res, err := resByCode(ctx, s.resourceRepo, code)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return 0, ErrResourceNotFound
		}
		return 0, err
	}
	return res.Type, nil
}

func (s *resourceAppImpl) GetSnapshotByCode(ctx context.Context, typ int8, code string) (*entity.ResourceSnapshot, error) {
	res, err := s.liveResourceByCodeForSnapshot(ctx, typ, code)
	if err != nil {
		return nil, err
	}
	// 停用闸门对所有资源类型统一生效：业务模块经快照构建连接/取运行态，停用资源不得再被消费
	if res.Status != entity.StatusEnable {
		return nil, ErrResourceDisabled
	}
	return res.ToSnapshot(), nil
}

// GetLiveSnapshotByCode 管理面快照读取：停用资源仍可被管理面列表/编辑/删除，不施加停用闸门。
// 运行态连接构建消费必须走 GetSnapshotByCode（停用即拒绝）。
func (s *resourceAppImpl) GetLiveSnapshotByCode(ctx context.Context, typ int8, code string) (*entity.ResourceSnapshot, error) {
	res, err := s.liveResourceByCodeForSnapshot(ctx, typ, code)
	if err != nil {
		return nil, err
	}
	return res.ToSnapshot(), nil
}

// liveResourceByCodeForSnapshot 快照读取公共前置：整行读取（携带密文列摘要）并校验类型匹配
func (s *resourceAppImpl) liveResourceByCodeForSnapshot(ctx context.Context, typ int8, code string) (*entity.Resource, error) {
	// 整行读取：快照携带密文列摘要（SecretHash，不含密文本体）供连接配置指纹计算，
	// 公开投影拿不到该摘要，改口令后池键会不变
	res, err := resFullByCode(ctx, s.resourceRepo, code, false)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	if typ != 0 && res.Type != typ {
		return nil, ErrResourceNotFound
	}
	return res, nil
}

func (s *resourceAppImpl) ListSnapshotsByCodes(ctx context.Context, typ int8, codes []string) ([]*entity.ResourceSnapshot, error) {
	if len(codes) == 0 {
		return []*entity.ResourceSnapshot{}, nil
	}
	// 与 GetSnapshotByCode 同口径：整行读取以携带密文摘要，保证批量快照的指纹同样有牙
	list, err := resFullListByCodes(ctx, s.resourceRepo, typ, codes)
	if err != nil {
		return nil, err
	}
	out := make([]*entity.ResourceSnapshot, 0, len(list))
	for _, r := range list {
		// 批量快照与单条同口径：跳过停用资源，调用方按返回集处理（不报错中断整批）
		if r.Status != entity.StatusEnable {
			continue
		}
		out = append(out, r.ToSnapshot())
	}
	return out, nil
}

func (s *resourceAppImpl) ListSnapshotsByType(ctx context.Context, typ int8) ([]*entity.ResourceSnapshot, error) {
	list, err := resListByType(ctx, s.resourceRepo, typ)
	if err != nil {
		return nil, err
	}
	out := make([]*entity.ResourceSnapshot, 0, len(list))
	for _, r := range list {
		if r.Status != entity.StatusEnable {
			continue
		}
		out = append(out, r.ToSnapshot())
	}
	return out, nil
}

// LookupNames 按类型 + code 集合读取存活（未删除）资源的展示名，停用行照常返回：
// 存在性校验与名称回显不等于「该资源可被连接消费」，因此不走停用闸门
func (s *resourceAppImpl) LookupNames(ctx context.Context, typ int8, codes []string) (map[string]string, error) {
	return resNamesByCodes(ctx, s.resourceRepo, typ, codes)
}

func (s *resourceAppImpl) CollectMetrics(ctx context.Context, typ int8, code string, metrics []string) (*MetricSnapshot, error) {
	provider, ok := GetMetricProvider(typ)
	if !ok {
		return nil, fmt.Errorf("%w: type %d", ErrMetricProviderNotRegistered, typ)
	}
	// 资源行只用于给 provider 提供 code/name 等上下文；资源已删除时仍以最小标识调用，
	// 让 provider 按自身语义给出存活类结论（如机器离线、DB 不可达），而不是把「删了」当采样失败
	res := &entity.Resource{ResourcePublic: entity.ResourcePublic{Type: typ, Code: code}}
	loaded, err := resByCode(ctx, s.resourceRepo, code)
	if err == nil && loaded != nil && loaded.Type == typ {
		res = loaded
	} else if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	snap, err := provider.CollectMetrics(ctx, res, metrics)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		snap = &MetricSnapshot{}
	}
	if snap.Values == nil {
		snap.Values = map[string]float64{}
	}
	if snap.Unavailable == nil {
		snap.Unavailable = map[string]string{}
	}
	if snap.SampledAt.IsZero() {
		snap.SampledAt = time.Now()
	}
	// provider 未明确给出的指标一律记为不可判定，避免调用方把缺项误读为 0
	for _, metric := range metrics {
		if _, ok := snap.Values[metric]; ok {
			continue
		}
		if _, ok := snap.Unavailable[metric]; ok {
			continue
		}
		snap.Unavailable[metric] = "metric not collected"
	}
	return snap, nil
}

func (s *resourceAppImpl) GetSecrets(ctx context.Context, typ int8, code string) (map[string]string, error) {
	res, err := resFullByCode(ctx, s.resourceRepo, code, false)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	if typ != 0 && res.Type != typ {
		return nil, ErrResourceNotFound
	}
	return SecretsOf(res)
}

func (s *resourceAppImpl) CountTunnelReferences(ctx context.Context, machineCode string) (int64, error) {
	return s.resourceRepo.CountByTunnelMachineCode(ctx, machineCode)
}

func (s *resourceAppImpl) Changes(ctx context.Context, code string, pageNum, pageSize int) (*dto.ChangePage, error) {
	res, err := resByCode(ctx, s.resourceRepo, code)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	// 变更史含属性键名与部分旧值，按浏览型鉴权收敛到可达账号
	if err := s.checkAccess(ctx, res.Type, res.Code, false); err != nil {
		return nil, err
	}
	page, err := changePage(ctx, s.changeRepo, res.Code, pageNum, pageSize)
	if err != nil {
		return nil, err
	}
	vos := make([]*dto.ChangeVO, 0, len(page.List))
	for _, c := range page.List {
		vo := &dto.ChangeVO{
			Id: model.Uint64(c.Id), ResourceCode: c.ResourceCode, ResourceType: c.ResourceType,
			Action: c.Action, Diff: c.Diff, Creator: c.Creator,
		}
		if c.CreateTime != nil {
			vo.CreateTime = *c.CreateTime
		}
		vos = append(vos, vo)
	}
	return &dto.ChangePage{List: vos, Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize}, nil
}

func (s *resourceAppImpl) ListTypes(ctx context.Context) ([]*TypeDesc, error) {
	types := RegisteredTypes()
	out := make([]*TypeDesc, 0, len(types))
	for _, typ := range types {
		rt, err := getRuntime(typ)
		if err != nil {
			continue
		}
		defs, err := attrDefsByType(ctx, s.attrDefRepo, typ)
		if err != nil {
			return nil, err
		}
		customDefs := filterCustomDefs(defs, typ)
		key, ok := consts.ResourceTypeKey(typ)
		if !ok {
			continue
		}
		state, err := s.getStateWithDefs(ctx, typ, rt, customDefs)
		if err != nil {
			return nil, err
		}
		out = append(out, &TypeDesc{
			Type:          typ,
			Key:           key,
			Label:         rt.def.Label,
			Icon:          rt.def.Icon,
			Category:      rt.def.Category,
			SchemaVersion: model.Int64(state.SchemaVersion),
			Variants:      rt.def.Variants,
			Capabilities:  rt.def.Capabilities,
			Perm:          rt.def.Perm,
			Schema:        BuildFormSchema(rt, customDefs),
		})
	}
	return out, nil
}

func (s *resourceAppImpl) PageList(ctx context.Context, accountId uint64, req *dto.QueryReq) (*dto.PageResult, error) {
	if req == nil {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrQueryRequired, "query required")
	}
	pageNum, pageSize := normalizePageParams(req.PageNum, req.PageSize)
	// Type=0 表示全部已注册类型（资源-资源树统一列表，跨类型分页）；指定类型时为单类型列表
	types, rt, state, err := s.resolvePageTypes(ctx, req.Type)
	if err != nil {
		return nil, err
	}
	if len(types) == 0 {
		return &dto.PageResult{List: []*dto.ResourceVO{}, Total: 0, PageNum: pageNum, PageSize: pageSize}, nil
	}
	attrKey, attrValue, err := s.normalizeAttrFilter(ctx, req, rt, state)
	if err != nil {
		return nil, err
	}
	codes := req.Codes
	if codes == nil {
		if req.Type != 0 {
			codes = s.reachableCodes(ctx, accountId, req.Type, req.TagPath)
		} else {
			codes = s.reachableCodesMulti(ctx, accountId, types, req.TagPath)
		}
		if codes == nil {
			codes = []string{}
		}
	}
	list, total, err := s.resourceRepo.PageList(ctx, &repository.ResourceListCond{
		Type:      req.Type,
		Codes:     codes,
		Keyword:   req.Keyword,
		Variant:   req.Variant,
		AttrKey:   attrKey,
		AttrValue: attrValue,
		PageNum:   pageNum,
		PageSize:  pageSize,
	})
	if err != nil {
		return nil, err
	}
	vos, err := s.pageVOs(ctx, list, req.Type, rt, state)
	if err != nil {
		return nil, err
	}
	return &dto.PageResult{List: vos, Total: total, PageNum: pageNum, PageSize: pageSize}, nil
}

// normalizePageParams 分页参数归一：页码非法取首页，页大小非法/超上限取默认值
func normalizePageParams(pageNum, pageSize int) (int, int) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 || pageSize > maxPageSize {
		pageSize = defaultPageSize
	}
	return pageNum, pageSize
}

// resolvePageTypes 解析列表类型集合；单类型时同时取运行时与类型状态
func (s *resourceAppImpl) resolvePageTypes(ctx context.Context, typ int8) ([]int8, *typeRuntime, *entity.ResourceTypeState, error) {
	if typ == 0 {
		return RegisteredTypes(), nil, nil, nil
	}
	if !IsManagedType(typ) {
		return nil, nil, nil, ErrTypeNotRegistered
	}
	rt, err := getRuntime(typ)
	if err != nil {
		return nil, nil, nil, err
	}
	state, err := s.getState(ctx, typ, rt)
	if err != nil {
		return nil, nil, nil, err
	}
	return []int8{typ}, rt, state, nil
}

// normalizeAttrFilter 属性筛选入口校验（方案 3.4）：只接受该类型声明为可检索的属性；
// 类型处于 rebuilding/failed 时索引不可信，筛选 fail-closed 直接拒绝。
func (s *resourceAppImpl) normalizeAttrFilter(ctx context.Context, req *dto.QueryReq, rt *typeRuntime, state *entity.ResourceTypeState) (string, string, error) {
	attrKey, attrValue := req.AttrKey, req.AttrValue
	if attrKey == "" {
		return "", "", nil
	}
	if req.Type == 0 {
		return "", "", newAttrErr(ErrInvalidAttr, imsg.ErrAttrFilterNeedsType, "attr filter requires a single type")
	}
	customDefs, err := s.customDefs(ctx, req.Type)
	if err != nil {
		return "", "", err
	}
	dataType, ok := searchableAttrDataType(rt, customDefs, attrKey)
	if !ok {
		return "", "", newAttrErr(ErrInvalidAttr, imsg.ErrAttrNotSearchableFilter, fmt.Sprintf("attr %q is not searchable", attrKey), "key", attrKey)
	}
	if state.State != entity.TypeStateReady {
		return "", "", newAttrErr(ErrTypeStateNotReady, imsg.ErrTypeStateNotReady, "resource type is under maintenance, please retry later")
	}
	// 筛选值与索引行的归一化口径保持一致（按 caps 声明的索引归一策略，与写索引同一实现）
	caps, _ := entity.CapsOf(dataType)
	return attrKey, normalizeIndexValue(caps, attrValue), nil
}

// searchableAttrDataType 校验属性 key 是否为该类型声明为可检索的内置/自定义属性，并返回其数据类型。
// 非可检索属性（含 secret、复合类型、未声明 key）不得用于列表筛选。
func searchableAttrDataType(rt *typeRuntime, customDefs []*entity.ResourceAttrDef, key string) (entity.AttrDataType, bool) {
	for _, a := range rt.def.Attrs {
		if a.Key == key && a.Searchable && !a.IsSecret() {
			return a.DataType, true
		}
	}
	for _, d := range customDefs {
		if d.AttrKey == key && d.Searchable && d.DataType != entity.AttrTypeSecret {
			return d.DataType, true
		}
	}
	return "", false
}

func (s *resourceAppImpl) Counts(ctx context.Context, accountId uint64, types []int8, tagPath string) (map[string]int64, error) {
	if len(types) == 0 {
		types = RegisteredTypes()
	}
	managed := make([]int8, 0, len(types))
	for _, typ := range types {
		if IsManagedType(typ) {
			managed = append(managed, typ)
		}
	}
	managed = distinctInt8(managed)
	var codesByType map[int8][]string
	if s.tagApp != nil {
		codesByType = s.reachableCodesByTypes(ctx, accountId, managed, tagPath)
	}
	out := make(map[string]int64, len(managed))
	for _, typ := range managed {
		key, ok := consts.ResourceTypeKey(typ)
		if !ok {
			continue
		}
		// codesByType 非 nil 表示标签门面已受理：该类型缺失时必须按空集合统计（fail-closed），
		// 不能以 nil 进入 resCountByType 被当成不限定 code 的全量统计
		codes := codesByType[typ]
		if codesByType != nil && codes == nil {
			codes = []string{}
		}
		count, err := resCountByType(ctx, s.resourceRepo, typ, codes)
		if err != nil {
			return nil, err
		}
		out[key] = count
	}
	return out, nil
}

// ListAccessibleByType 返回账号按标签树可达的某类型全部资源实体。
// 过滤顺序：标签可达 code 集合 → 类型 → 排序分页拉全量；无可达资源直接返回空切片（fail-closed）。
func (s *resourceAppImpl) ListAccessibleByType(ctx context.Context, accountId uint64, typ int8) ([]*entity.Resource, error) {
	if !IsManagedType(typ) {
		return nil, ErrTypeNotRegistered
	}
	if _, err := getRuntime(typ); err != nil {
		return nil, err
	}
	codes := s.reachableCodes(ctx, accountId, typ, "")
	if codes != nil && len(codes) == 0 {
		return []*entity.Resource{}, nil
	}
	all := make([]*entity.Resource, 0)
	for pageNum := 1; ; pageNum++ {
		list, total, err := s.resourceRepo.PageList(ctx, &repository.ResourceListCond{
			Type:     typ,
			Codes:    codes,
			PageNum:  pageNum,
			PageSize: maxPageSize,
		})
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
		// 只按空页或已取满终止：服务端若压缩单页大小，按 len(list) < pageSize 提前终止会静默丢页
		if len(list) == 0 || int64(len(all)) >= total {
			break
		}
	}
	return all, nil
}
