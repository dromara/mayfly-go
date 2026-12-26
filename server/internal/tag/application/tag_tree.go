package application

import (
	"context"
	"errors"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"strings"
)

type TagTree interface {
	base.App[*entity.TagTree]

	TagTreeReader
	TagTreeChecker
	TagTreeManager

	// ListVisibleByQuery 按当前登录账号的标签可见性过滤查询结果：普通账号仅返回其授权路径链上的节点
	// （授权路径本身及其祖先/后代），管理员与无登录账号(系统内部调用)不裁剪
	ListVisibleByQuery(ctx context.Context, condition *entity.TagTreeQuery) ([]entity.TagTree, error)
}

// TagTreeReader 标签树读侧接口：查询账号可访问标签、资源标签路径等
// 外部模块仅按需注入此接口，避免依赖整个聚合接口（ISP）
type TagTreeReader interface {
	// GetAccountTags 获取指定账号有权限操作的标签列表
	//  -  accountId 账号id
	//  -  query 查询条件
	GetAccountTags(ctx context.Context, accountId uint64, query *entity.TagTreeQuery) dto.SimpleTagTrees

	// ListByQuery 根据条件查询标签
	ListByQuery(ctx context.Context, condition *entity.TagTreeQuery, toEntity any) error

	// ListTagPathByTypeAndCode 根据标签类型和标签code获取对应的标签路径列表（走 ctx 绑定连接）；
	// 缓存未命中时查询失败返回错误（调用方据此失败关闭，不得把读失败当成无标签路径），
	// 事务内不读共享缓存（可能读到未提交前的旧值）
	ListTagPathByTypeAndCode(ctx context.Context, resourceType int8, resourceCode string) ([]string, error)

	// ListTagPathsByResources 批量获取多个资源（资源类型 -> code 集合）的标签路径；查询失败按 fail-closed 返回空分组
	ListTagPathsByResources(ctx context.Context, resources map[int8][]string) map[int8]map[string][]string

	// GetAccountResourceCodes 获取账号可操作的指定类型资源code集合
	//   - tagPath 标签路径过滤条件，可为空
	//   - types 资源类型路径，如 [TagTypeMachine, TagTypeAuthCert]，返回首个类型的资源code
	GetAccountResourceCodes(ctx context.Context, accountId uint64, tagPath string, types ...entity.TagType) []string

	// GetVisibleAuthCertHosts 提取账号可见的授权凭证作用域：凭证编码 -> 宿主资源编码列表（均小写、去重、升序）。
	// resourceTypes 为空时按全类型凭证节点查询；传入时按 [resourceTypes..., AuthCert] 类型链查询，
	// 用于限定某类资源下可达的凭证（资源列表凭证裁剪 / 凭证可见性判定共用同一口径）。
	GetVisibleAuthCertHosts(ctx context.Context, accountId uint64, resourceTypes ...entity.TagType) map[string][]string
}

// TagTreeChecker 标签权限校验接口：资源模块鉴权的最小依赖面
type TagTreeChecker interface {
	// CanAccess 账号是否有权限访问该标签关联的资源信息（任一 tagPath 命中即放行；无登录账号的系统任务放行）
	CanAccess(ctx context.Context, accountId uint64, tagPath ...string) error

	// CanAccessByCode 根据资源类型与资源编号校验当前登录账号是否有权操作该资源
	// 未获取到登录账号(系统内部任务调用)或管理员账号时不校验
	CanAccessByCode(ctx context.Context, resourceType int8, resourceCode string) error

	// CanAccessBranchByCode 浏览型鉴权：账号授权路径与资源路径互为前缀即放行
	// 用于「列出某凭证可达哪些库」这类浏览事实，详见实现处注释
	CanAccessBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error
}

// TagTreeManager 普通标签管理接口：标签管理只能维护普通标签（TypeTag），
// 资源节点及其子树由资源标签投影器独占维护，不经本接口暴露任何写入口
type TagTreeManager interface {
	SaveTag(ctx context.Context, parentCodePath string, tt *entity.TagTree) error

	Delete(ctx context.Context, id uint64) error
}

// ResourceTagWriter 资源标签树投影写入口：全系统唯一调用方是资源标签投影器，
// 其他模块不得直接调用，只能按资源身份经投影器对账。
type ResourceTagWriter interface {
	// SaveResourceTag 按整棵期望子树对账资源标签：补缺量、删多量、同步既有节点名称，
	// 换分组（父标签变更）的节点按相对路径原地改写 code_path 复用既有行
	SaveResourceTag(ctx context.Context, param *dto.SaveResourceTag) error
}

type tagTreeAppImpl struct {
	base.AppImpl[*entity.TagTree, repository.TagTree]

	tagTreeRelateApp TagTreeRelate `inject:"T"`
}

var _ TagTree = (*tagTreeAppImpl)(nil)
var _ ResourceTagWriter = (*tagTreeAppImpl)(nil)

func (p *tagTreeAppImpl) SaveResourceTag(ctx context.Context, param *dto.SaveResourceTag) error {
	if param == nil || param.ResourceTag == nil {
		return errorx.NewBizI(ctx, imsg.ErrResourceTagParamNil)
	}
	code := strings.ToLower(strings.TrimSpace(param.ResourceTag.Code))
	tagType := param.ResourceTag.Type
	parentTagCodePaths := normalizeTagCodePaths(param.ParentTagCodePaths)

	if code == "" {
		return errorx.NewBizI(ctx, imsg.ErrResourceTagCodeEmpty)
	}
	if tagType <= 0 {
		return errorx.NewBizI(ctx, imsg.ErrResourceTagTypeInvalid, "type", tagType)
	}

	return p.Tx(ctx, func(txCtx context.Context) error {
		// 如果tagIds为空数组，则为删除该资源标签
		if len(parentTagCodePaths) == 0 {
			return p.deleteTagByParam(txCtx, &dto.DelResourceTag{
				ResourceType: tagType,
				ResourceCode: code,
			})
		}

		// 既有资源根行：既用于定位旧子树，也用于判断哪些父标签是既有挂载（保留原挂载无需再验归属）
		oldParentTagTree, err := p.GetRepo().SelectByCond(txCtx, &entity.TagTree{Type: tagType, Code: code})
		if err != nil {
			return err
		}

		// 校验当前操作者是否拥有待关联的标签路径，防止越权将资源挂载至他人标签路径下
		if err := p.checkTagPlacementOwner(txCtx, parentTagCodePaths, oldParentTagTree); err != nil {
			return err
		}

		// 获取所有关联的父标签（走 ctx 读：本方法在资源保存等外层事务中执行，必须复用事务连接）
		parentTags, err := p.GetRepo().SelectByCond(txCtx, model.NewCond().In("code_path", parentTagCodePaths).OrderByAsc("code_path"))
		if err != nil {
			return err
		}
		if len(parentTags) == 0 || len(parentTags) != len(parentTagCodePaths) {
			// 存在错误的关联标签
			return errorx.NewBizI(txCtx, imsg.ErrResourceTagParentNotExist)
		}
		// 资源根只能挂在普通标签下：父路径命中资源/凭证等投影节点时拒绝，避免把资源子树嵌到别的资源下
		for _, parentTag := range parentTags {
			if parentTag.Type != entity.TagTypeTag {
				return errorx.NewBizI(txCtx, imsg.ErrResourceTagParentNotPlain, "codePath", parentTag.CodePath)
			}
		}

		newTags := p.toTags(parentTags, param.ResourceTag)

		// 该资源对应的旧资源标签信息（旧根及其全部后代）
		var oldChildrenTags []*entity.TagTree
		if len(oldParentTagTree) > 0 {
			oldChildrenTags, err = p.listTagSubtree(txCtx, collx.ArrayMap(oldParentTagTree, func(val *entity.TagTree) string {
				return val.CodePath
			}))
			if err != nil {
				return err
			}
		}

		// 整树对账：同路径节点原地改名，换分组节点按相对路径原地改写 code_path（复用旧行 id）
		plan := buildResourceTagPlan(newTags, oldChildrenTags, oldParentTagTree, parentTags, tagType, code)
		if plan.isEmpty() {
			return nil
		}
		return p.applyResourceTagPlan(txCtx, plan)
	})
}

// listTagSubtree 按 codePath 前缀读取子树（包含根节点自身），走 ctx 事务连接；
// 复用 TagTreeQuery 的字面前缀 OR 查询，避免重复拼装 LIKE 条件
func (p *tagTreeAppImpl) listTagSubtree(ctx context.Context, codePathPrefixes []string) ([]*entity.TagTree, error) {
	prefixes := collx.ArrayRemoveBlank(codePathPrefixes)
	if len(prefixes) == 0 {
		return nil, nil
	}
	var tags []*entity.TagTree
	if err := p.ListByQuery(ctx, &entity.TagTreeQuery{CodePathPrefixes: prefixes}, &tags); err != nil {
		return nil, err
	}
	return tags, nil
}

func (p *tagTreeAppImpl) deleteTagByParam(ctx context.Context, param *dto.DelResourceTag) error {
	return p.Tx(ctx, func(txCtx context.Context) error {
		// 获取资源编号对应的资源标签信息
		resourceCode := strings.ToLower(strings.TrimSpace(param.ResourceCode))
		cond := &entity.TagTree{Type: param.ResourceType, Code: resourceCode}
		cond.Id = param.Id
		resourceTags, err := p.GetRepo().SelectByCond(txCtx, cond)
		if err != nil {
			return err
		}
		if len(resourceTags) == 0 {
			return nil
		}

		// 删除资源标签前校验操作权限；无标签可删时已提前返回，保持整树移除幂等
		if param.ResourceType != 0 && resourceCode != "" {
			if err := p.CanAccessByCode(txCtx, int8(param.ResourceType), resourceCode); err != nil {
				return err
			}
		}

		// 一次前缀 OR 查询拉出全部待删除子树（前缀查询包含自身，通配符按字面匹配）
		rootPrefixes := make([]string, 0, len(resourceTags))
		for _, resourceTag := range resourceTags {
			if resourceTag != nil && resourceTag.CodePath != "" {
				rootPrefixes = append(rootPrefixes, resourceTag.CodePath)
			}
		}
		subtreeTags, err := p.listTagSubtree(txCtx, rootPrefixes)
		if err != nil {
			return err
		}
		deleteIds := make([]uint64, 0, len(subtreeTags))
		for _, item := range subtreeTags {
			if item != nil && item.Id != 0 {
				deleteIds = append(deleteIds, item.Id)
			}
		}
		if len(deleteIds) == 0 {
			return nil
		}
		deleteIds = collx.ArrayDeduplicate(deleteIds)

		// 删除前先在同一事务内反查受影响团队成员（删除后关联即被清理），提交后统一失效缓存
		affectedAccountIds, err := p.tagTreeRelateApp.GetTeamAccountIdsByTagIds(txCtx, deleteIds)
		if err != nil {
			return err
		}
		if err := p.deleteByIds(txCtx, deleteIds); err != nil {
			return err
		}
		deletedTags := append(append([]*entity.TagTree{}, resourceTags...), subtreeTags...)
		return base.AfterCommit(txCtx, func(context.Context) error {
			seen := make(map[tagResourceKey]struct{}, len(deletedTags))
			for _, t := range deletedTags {
				if t == nil {
					continue
				}
				key := tagResourceKey{tagType: t.Type, code: t.Code}
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				delResourceTagPaths(int8(t.Type), t.Code)
			}
			for _, accountId := range affectedAccountIds {
				delAccountTagPaths(accountId)
			}
			return nil
		})
	})
}

func (p *tagTreeAppImpl) ListByQuery(ctx context.Context, condition *entity.TagTreeQuery, toEntity any) error {
	return p.GetRepo().SelectByCondition(ctx, condition, toEntity)
}

// ListVisibleByQuery 按当前登录账号的标签可见性过滤查询结果：普通账号仅返回其授权路径链上的节点
// （授权路径本身及其祖先/后代），管理员与无登录账号(系统内部调用)不裁剪。
func (p *tagTreeAppImpl) ListVisibleByQuery(ctx context.Context, condition *entity.TagTreeQuery) ([]entity.TagTree, error) {
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId {
		var tagTrees []entity.TagTree
		if err := p.ListByQuery(ctx, condition, &tagTrees); err != nil {
			return nil, err
		}
		return tagTrees, nil
	}
	accountPaths, err := p.listTagByAccountId(ctx, la.Id)
	if err != nil {
		return nil, err
	}
	if len(accountPaths) == 0 {
		return []entity.TagTree{}, nil
	}
	// 可见性条件下推到 SQL，避免先拉全量再在内存逐行过滤
	query := entity.TagTreeQuery{}
	if condition != nil {
		query = *condition
	}
	query.VisibleChainPaths = minimalTagCodePaths(accountPaths)
	var visible []entity.TagTree
	if err := p.ListByQuery(ctx, &query, &visible); err != nil {
		return nil, err
	}
	return visible, nil
}

func (p *tagTreeAppImpl) GetAccountTags(ctx context.Context, accountId uint64, query *entity.TagTreeQuery) dto.SimpleTagTrees {
	if query == nil {
		query = &entity.TagTreeQuery{}
	}
	types := query.Types
	tagResourceQuery := &entity.TagTreeQuery{
		Types: types,
	}

	var tagResources []*dto.SimpleTagTree
	var accountTagPaths []string

	if accountId == consts.AdminId {
		// admin账号，获取所有root tag进行查找过滤
		tagTypeTags, err := p.ListByCond(ctx, &entity.TagTree{Type: entity.TagTypeTag}, "code_path")
		if err != nil {
			// 查询失败时按无可操作数据返回(fail-closed)，避免越权数据被展示
			logx.Errorf("GetAccountTags - query admin root tags error: %v", err)
			return tagResources
		}
		accountTagPaths = collx.ArrayFilter(collx.ArrayMap(tagTypeTags, func(item *entity.TagTree) string {
			return item.CodePath
		}), func(path string) bool {
			return entity.CodePath(path).IsRoot()
		})
	} else {
		// 获取账号有权限操作的标签路径列表
		paths, err := p.listTagByAccountId(context.Background(), accountId)
		if err != nil {
			logx.Errorf("GetAccountTags - query account tag paths error: %v", err)
			return tagResources
		}
		accountTagPaths = paths
	}

	if len(accountTagPaths) == 0 {
		return tagResources
	}

	// 去除空字符串标签前缀；CodePathPrefixes 为字面前缀，需要与用户拥有的权限进行过滤，避免越权
	tagPrefixes := collx.ArrayMap(collx.ArrayRemoveBlank(query.CodePathPrefixes), strings.ToLower)
	if len(tagPrefixes) > 0 {
		accountTagPaths = filterCodePaths(accountTagPaths, tagPrefixes)
	}

	codePathPatterns := accountTagPaths
	needFilterAccountTagPaths := make(map[string][]string, 0)
	typePaths := query.TypePaths
	if len(typePaths) > 0 {
		var appendTypes []entity.TagType
		codePathPatterns, needFilterAccountTagPaths, appendTypes = buildTypePathFilter(accountTagPaths, typePaths, query.GetAllChildren)
		if !query.GetAllChildren {
			tagResourceQuery.Types = append(tagResourceQuery.Types, appendTypes...)
		}
	}

	// 账号权限经过处理为空，则说明没有用户可以操作的标签，直接返回即可
	if len(codePathPatterns) == 0 {
		return tagResources
	}

	tagResourceQuery.Codes = query.Codes
	if len(typePaths) > 0 {
		tagResourceQuery.CodePathLikes = codePathPatterns
	} else {
		tagResourceQuery.CodePathPrefixes = accountTagPaths
	}
	if err := p.ListByQuery(ctx, tagResourceQuery, &tagResources); err != nil {
		// 查询失败时按无可操作数据返回(fail-closed)，避免越权数据被展示
		logx.Errorf("GetAccountTags - query resource tags error: %v", err)
		return nil
	}

	// 获取所有子节点，并且存在需要过滤的路径，则进行过滤处理
	if query.GetAllChildren && len(needFilterAccountTagPaths) > 0 {
		tagResources = filterByNeedFilter(tagResources, needFilterAccountTagPaths)
	}

	return tagResources
}

// GetVisibleAuthCertHosts 提取账号可见的授权凭证作用域（凭证编码 -> 宿主资源编码列表），
// 供凭证列表/详情可见性判定与资源 VO 凭证裁剪复用同一口径。
func (p *tagTreeAppImpl) GetVisibleAuthCertHosts(ctx context.Context, accountId uint64, resourceTypes ...entity.TagType) map[string][]string {
	types := make([]entity.TagType, 0, len(resourceTypes)+1)
	types = append(types, resourceTypes...)
	types = append(types, entity.TagTypeAuthCert)
	tags := p.GetAccountTags(ctx, accountId, &entity.TagTreeQuery{
		TypePaths: []entity.TypePath{entity.NewTypePaths(types...)},
	})
	return tags.GetAuthCertHosts()
}

// ListTagPathByTypeAndCode 走 ctx 绑定连接，缓存未命中时保留查询错误；
// 事务内不读共享缓存（可能读到未提交前的旧值），也不在提交前写入缓存
func (p *tagTreeAppImpl) ListTagPathByTypeAndCode(ctx context.Context, resourceType int8, resourceCode string) ([]string, error) {
	resourceCode = strings.ToLower(strings.TrimSpace(resourceCode))
	if !gormx.InTx(ctx) {
		if paths, ok := getResourceTagPaths(resourceType, resourceCode); ok {
			return paths, nil
		}
	}
	trs, err := p.GetRepo().SelectByCond(ctx, &entity.TagTree{Type: entity.TagType(resourceType), Code: resourceCode})
	if err != nil {
		logx.Errorf("ListTagPathByTypeAndCode[%d-%s] error: %v", resourceType, resourceCode, err)
		return nil, err
	}
	paths := collx.ArrayMap(trs, func(tr *entity.TagTree) string {
		return tr.CodePath
	})
	// 事务内查询到的是未提交状态：缓存写入延后到提交成功，避免把随后回滚的数据写进短缓存
	if err := base.AfterCommit(ctx, func(context.Context) error {
		if saveErr := saveResourceTagPaths(resourceType, resourceCode, paths); saveErr != nil {
			logx.Errorf("ListTagPathByTypeAndCode[%d-%s] save cache error: %v", resourceType, resourceCode, saveErr)
		}
		return nil
	}); err != nil {
		logx.Errorf("ListTagPathByTypeAndCode[%d-%s] defer cache write error: %v", resourceType, resourceCode, err)
	}
	return paths, nil
}

// listTagByAccountId 查询账号可访问的标签 codePath：事务内走 ctx 连接且不读写共享缓存，
// 事务外先读短缓存、未命中回源后写缓存；查询失败向上返回错误，由调用方决定失败关闭
func (p *tagTreeAppImpl) listTagByAccountId(ctx context.Context, accountId uint64) ([]string, error) {
	if !gormx.InTx(ctx) {
		if tagPaths, ok := getAccountTagPaths(accountId); ok {
			return tagPaths, nil
		}
	}
	tagPaths, err := p.tagTreeRelateApp.GetTagPathsByAccountId(ctx, accountId)
	if err != nil {
		return nil, err
	}
	if !gormx.InTx(ctx) {
		if err := saveAccountTagPaths(accountId, tagPaths); err != nil {
			logx.Warnf("listTagByAccountId[%d] save cache error: %v", accountId, err)
		}
	}
	return tagPaths, nil
}

func (p *tagTreeAppImpl) CanAccess(ctx context.Context, accountId uint64, tagPath ...string) error {
	if accountId == consts.AdminId || (accountId == 0 && contextx.GetLoginAccount(ctx) == nil) {
		return nil
	}
	tagPaths, err := p.listTagByAccountId(ctx, accountId)
	if err != nil {
		return err
	}
	// 判断该资源标签是否为该账号拥有的标签或其子标签
	for _, v := range tagPaths {
		accountTagCodePath := entity.CodePath(v)
		for _, tp := range tagPath {
			if accountTagCodePath.CanAccess(tp) {
				return nil
			}
		}
	}

	return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
}

func (p *tagTreeAppImpl) Delete(ctx context.Context, id uint64) error {
	la := contextx.GetLoginAccount(ctx)
	if la == nil {
		return errorx.NewBizI(ctx, imsg.ErrLoginAccountNotFound)
	}
	return p.Tx(ctx, func(txCtx context.Context) error {
		tag, err := p.GetRepo().GetById(txCtx, id)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return errorx.NewBizI(txCtx, imsg.ErrTagNotFound)
			}
			return err
		}
		// 资源节点由投影器维护，标签管理只允许删除普通标签（先于权限判定，避免把受保护节点误报为无权限）
		if tag.Type != entity.TagTypeTag {
			return errorx.NewBizI(txCtx, imsg.ErrResourceTagProtected)
		}
		if err := p.CanAccess(txCtx, la.Id, tag.CodePath); err != nil {
			return mapPermissionError(txCtx, err, imsg.ErrNoPermissionDeleteTag)
		}
		// 存在子节点（普通子标签或资源投影节点）时不允许删除：级联删除会绕开资源投影器清掉资源标签子树，
		// 让资源丢失标签关联；需先清空子树（与标签管理页面的删除菜单约束一致）
		hasChild, err := p.GetRepo().Exists(txCtx, codePathPrefixCond(tag.CodePath).Ne(model.IdColumn, tag.Id))
		if err != nil {
			return err
		}
		if hasChild {
			return errorx.NewBizI(txCtx, imsg.ErrTagHasChildren)
		}

		return p.deleteTagByParam(txCtx, &dto.DelResourceTag{
			Id: id,
		})
	})
}

func (p *tagTreeAppImpl) toTags(parentTags []*entity.TagTree, param *dto.ResourceTag) []*entity.TagTree {
	tags := make([]*entity.TagTree, 0)

	// 递归函数，将标签及其子标签展开为一个扁平数组
	var flattenTags func(parentTag *entity.TagTree, tag *dto.ResourceTag)
	flattenTags = func(parentTag *entity.TagTree, resourceTagParam *dto.ResourceTag) {
		if resourceTagParam == nil {
			return
		}

		tagType := resourceTagParam.Type
		tagCode := strings.ToLower(resourceTagParam.Code)
		tagName := resourceTagParam.Name
		if tagName == "" {
			tagName = tagCode
		}

		codePath := string(entity.CodePath(parentTag.CodePath).AppendResource(tagType, tagCode))
		tag := &entity.TagTree{
			Code: tagCode,
			// 统一走领域方法构建资源段，避免协议格式散落
			CodePath: codePath,
			Type:     tagType,
			Name:     tagName,
		}
		// 将当前标签加入数组
		tags = append(tags, tag)

		// 递归处理子标签
		for _, child := range resourceTagParam.Children {
			flattenTags(tag, child)
		}
	}

	for _, parentTag := range parentTags {
		// 开始展开标签
		flattenTags(parentTag, param)
	}

	return tags
}

func (p *tagTreeAppImpl) deleteByIds(ctx context.Context, tagIds []uint64) error {
	if err := p.DeleteById(ctx, tagIds...); err != nil {
		return err
	}
	// 删除与标签有关联信息的记录(如团队关联的标签等)
	return p.tagTreeRelateApp.DeleteByCond(ctx, model.NewCond().In("tag_id", tagIds))
}

// CanAccessByCode 根据资源类型与资源编号校验当前登录账号是否有权操作该资源
// 未获取到登录账号(系统内部任务调用)或管理员账号时不校验
func (p *tagTreeAppImpl) CanAccessByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId {
		return nil
	}
	// 走 ctx 事务连接且保留错误：事务内要看到未提交的标签变更，查询失败必须失败关闭而非当作无路径
	resourcePaths, err := p.ListTagPathByTypeAndCode(ctx, resourceType, resourceCode)
	if err != nil {
		return err
	}
	if len(resourcePaths) == 0 {
		return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
	}
	return p.CanAccess(ctx, la.Id, resourcePaths...)
}

// CanAccessBranchByCode 浏览型鉴权：账号拥有的授权路径与该资源路径**互为前缀**即放行。
//
// 两个方向各自表达一种真实授权形态：
//   - 授权路径是资源路径的祖先（勾了标签/实例/凭证）：覆盖其下全部资源，与 CanAccessByCode 同义；
//   - 授权路径是资源路径的后代（只勾了该实例下某个库记录）：这个人本来就在操作这条分支，
//     让他知道「该凭证能连到哪些库」不会扩大其可操作面——真正碰哪个库仍由库级
//     CanAccessByCode(TagTypeDb, db.Code) 逐个把关。
//
// 只判祖先会让「只授权到库」的账号连库列表都展不开（资源树展开库记录节点就要列一次库名），
// 表现为「资源分配了却用不了」；而完全不做判定又会退化成「任何登录账号可枚举任意实例的库名」。
// 写操作与凭证回显一律仍走 CanAccessByCode，不得改用本方法放宽。
// 未获取到登录账号(系统内部任务调用)或管理员账号时不校验；资源无标签路径时拒绝（fail-closed）。
func (p *tagTreeAppImpl) CanAccessBranchByCode(ctx context.Context, resourceType int8, resourceCode string) error {
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId {
		return nil
	}
	resourcePaths, err := p.ListTagPathByTypeAndCode(ctx, resourceType, resourceCode)
	if err != nil {
		return err
	}
	if len(resourcePaths) == 0 {
		return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
	}
	accountPaths, err := p.listTagByAccountId(ctx, la.Id)
	if err != nil {
		return err
	}
	if !codePathBranchMatched(accountPaths, resourcePaths) {
		return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
	}
	return nil
}

// codePathBranchMatched 账号授权路径与资源路径是否互为前缀（任一方向命中即算同一条分支）。
//
// 两个方向都不能省：只判「授权覆盖资源」会把只授权到库的人挡在浏览入口外；
// 只判反向则任何拿到一个库授权的人都能向上枚举整个实例。相似前缀（tag1/ 与 tag12/）
// 不会误命中，因为路径段以 / 结尾
func codePathBranchMatched(accountPaths, resourcePaths []string) bool {
	for _, resourcePath := range resourcePaths {
		if codePathVisibleToAccount(accountPaths, resourcePath) {
			return true
		}
	}
	return false
}

// codePathVisibleToAccount 单个标签路径是否位于账号授权路径链上：授权路径本身、其祖先或后代
func codePathVisibleToAccount(accountPaths []string, codePath string) bool {
	for _, accountPath := range accountPaths {
		if entity.CodePath(accountPath).CanAccess(codePath) || entity.CodePath(codePath).CanAccess(accountPath) {
			return true
		}
	}
	return false
}

// GetAccountResourceCodes 获取账号可操作的指定类型资源code集合
//   - tagPath 标签路径过滤条件，可为空
//   - types 资源类型路径，如 [TagTypeMachine, TagTypeAuthCert]，返回首个类型的资源code
func (p *tagTreeAppImpl) GetAccountResourceCodes(ctx context.Context, accountId uint64, tagPath string, types ...entity.TagType) []string {
	if len(types) == 0 {
		return nil
	}
	tags := p.GetAccountTags(ctx, accountId, &entity.TagTreeQuery{
		TypePaths:        collx.AsArray(entity.NewTypePaths(types...)),
		CodePathPrefixes: collx.AsArray(tagPath),
	})
	if len(tags) == 0 {
		return nil
	}
	return entity.GetCodesByCodePaths(types[0], tags.GetCodePaths()...)
}
