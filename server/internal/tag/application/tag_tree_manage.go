package application

import (
	"context"
	"errors"
	"strings"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/i18n"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/stringx"
)

// 标签管理写侧（普通标签新建/编辑/删除）与标签路径查询工具：
// tag_tree.go 保留读侧、权限判定与资源标签对账；这里集中普通标签管理边界与挂载归属校验。

// codePathPrefixCond 构建 codePath 前缀子树查询条件（通配符按字面匹配）
func codePathPrefixCond(codePath string) *model.QueryCond {
	return model.NewCond().And(entity.CodePathPrefixLikeExpr, entity.CodePathPrefixPattern(codePath))
}

// normalizeTagCodePaths 去空白/空项、归一为小写并按首次出现序去重：
// 重复父路径会让后续「父标签命中数 == 请求路径数」的精确校验误报不一致
func normalizeTagCodePaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		path = strings.ToLower(strings.TrimSpace(path))
		if path == "" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	return out
}

// mapPermissionError 将标签权限校验的拒绝结果映射为指定业务错误；
// 数据库查询等非业务错误原样透传，避免把存储故障伪装成无权限
func mapPermissionError(ctx context.Context, err error, msgId i18n.MsgId) error {
	var be *errorx.BizError
	if errors.As(err, &be) {
		return errorx.NewBizI(ctx, msgId)
	}
	return err
}

func (p *tagTreeAppImpl) SaveTag(ctx context.Context, parentCodePath string, tag *entity.TagTree) error {
	parentCodePath = strings.ToLower(strings.TrimSpace(parentCodePath))
	// 名称必填不能只靠前端 required：直连接口传空 body 会在资源树上落出一个无名的标签树/团队，
	// 既污染所有人的树，又因为没名字而无法判定它属于谁
	if strings.TrimSpace(tag.Name) == "" {
		return errorx.NewBizI(ctx, imsg.ErrTagNameEmpty)
	}
	// 新建资源树节点信息
	if tag.Id == 0 {
		tag.Code = stringx.RandLower(12)
		account := contextx.GetLoginAccount(ctx)
		if account == nil {
			return errorx.NewBizI(ctx, imsg.ErrLoginAccountNotFound)
		}
		if parentCodePath != "" {
			// 层级只由 codePath 表达：按父路径定位父标签（不维护 pid 双真源）
			parentTags, err := p.GetRepo().SelectByCond(ctx, model.NewCond().Eq("code_path", parentCodePath).OrderByAsc("id"))
			if err != nil {
				return err
			}
			if len(parentTags) == 0 {
				return errorx.NewBizI(ctx, imsg.ErrParentTagNotFound)
			}
			parentTag := parentTags[0]
			// 资源节点以下的子树归资源投影独占：普通标签挂进去会被整树对账当作多量删除
			if parentTag.Type != entity.TagTypeTag {
				return errorx.NewBizI(ctx, imsg.ErrResourceTagProtected)
			}

			tag.CodePath = string(entity.CodePath(parentTag.CodePath).AppendTag(tag.Code))

			if err := p.CanAccess(ctx, account.Id, tag.CodePath); err != nil {
				return mapPermissionError(ctx, err, imsg.ErrNoPermissionCreateTag)
			}
		} else {
			// 根标签是整个授权树的一级分组（无父级可约束归属）：仅管理员可创建，防止普通账号自建孤儿根节点
			if account.Id != consts.AdminId {
				return errorx.NewBizI(ctx, imsg.ErrNoAdminCreateTag)
			}
			tag.CodePath = string(entity.CodePath("").AppendTag(tag.Code))
		}

		// 普通标签类型；codePath 长度上限由 API 表单父路径 binding 保证（父路径 + 12 位 code + "/" ≤ 700）
		tag.Type = entity.TagTypeTag
		return p.Insert(ctx, tag)
	}

	// 资源节点由投影器维护：标签管理仅允许修改普通标签
	existing, err := p.GetRepo().GetById(ctx, tag.Id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return errorx.NewBizI(ctx, imsg.ErrTagNotFound)
		}
		return err
	}
	if existing.Type != entity.TagTypeTag {
		return errorx.NewBizI(ctx, imsg.ErrResourceTagProtected)
	}
	// 更新同样按既有标签路径校验操作者归属（与新建/删除同一口径，防止越权改他人标签）
	account := contextx.GetLoginAccount(ctx)
	if account == nil {
		return errorx.NewBizI(ctx, imsg.ErrLoginAccountNotFound)
	}
	if err := p.CanAccess(ctx, account.Id, existing.CodePath); err != nil {
		return mapPermissionError(ctx, err, imsg.ErrNoPermissionUpdateTag)
	}

	// 标签管理只允许修改普通标签的展示信息：类型固定、编码/路径不可变；
	// 用显式补丁写 name/remark，支持清空备注，也避免请求体夹带的其它字段进入 UPDATE
	return p.UpdateColsByCond(ctx,
		base.NewPatch().Set("name", tag.Name).Set("remark", tag.Remark),
		model.NewCond().Eq(model.IdColumn, tag.Id))
}

// checkTagPlacementOwner 校验当前操作者是否有权变更资源的父标签挂载。
// 未获取到登录账号(系统内部任务调用)或管理员账号时不校验。
// 既有资源根行对应的父标签前缀（GetTag 截断到首个资源段前）已是原挂载，保留原挂载不重复校验：
// 资源写权限已由上层可达校验把关，账号只被授权到更深资源节点时不应因保留挂载被拒；
// 本次新增的父标签路径与本次摘除的旧挂载路径都要求操作者自身拥有其权限，防止借写资源越权挂载或摘除他人分组。
func (p *tagTreeAppImpl) checkTagPlacementOwner(ctx context.Context, parentTagCodePaths []string, oldRoots []*entity.TagTree) error {
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId {
		return nil
	}
	newParentSet := make(map[string]struct{}, len(parentTagCodePaths))
	for _, path := range parentTagCodePaths {
		newParentSet[path] = struct{}{}
	}
	existingParents := make(map[string]struct{}, len(oldRoots))
	removedParents := make([]string, 0, len(oldRoots))
	for _, root := range oldRoots {
		if root == nil || root.CodePath == "" {
			continue
		}
		parentPath := string(entity.CodePath(root.CodePath).GetTag())
		if parentPath == "" {
			continue
		}
		existingParents[parentPath] = struct{}{}
		if _, ok := newParentSet[parentPath]; !ok {
			removedParents = append(removedParents, parentPath)
		}
	}
	requireCheck := make([]string, 0, len(parentTagCodePaths)+len(removedParents))
	for _, path := range parentTagCodePaths {
		if _, ok := existingParents[path]; ok {
			continue
		}
		requireCheck = append(requireCheck, path)
	}
	requireCheck = append(requireCheck, removedParents...)
	if len(requireCheck) == 0 {
		return nil
	}
	// 逐个校验：操作者必须拥有每一个待挂载/待摘除父标签路径。
	// 账号路径只取一次（避免每条路径都读一次缓存），CanAccess 对可变参数是「任一命中即放行」语义，
	// 不能直接传多路径，否则「有权 A + 无权 B」的组合会通过校验越权挂载到 B。
	accountPaths, err := p.listTagByAccountId(ctx, la.Id)
	if err != nil {
		return err
	}
	for _, path := range requireCheck {
		allowed := false
		for _, accountPath := range accountPaths {
			if entity.CodePath(accountPath).CanAccess(path) {
				allowed = true
				break
			}
		}
		if !allowed {
			return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
		}
	}
	return nil
}
