package application

import (
	"context"
	"strings"

	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/pkg/model"
)

// lowerCodes 将资源编码集合归一为规范小写（资源 code 统一小写存储与索引）。
func lowerCodes(codes []string) []string {
	out := make([]string, len(codes))
	for i, code := range codes {
		out[i] = strings.ToLower(code)
	}
	return out
}

// 仓储调用统一收敛到基座 base.Repo 的通用入口（ctx 版），本文件只把「资源模块常用的条件」
// 封装成薄函数，避免在业务代码里到处手写条件、也避免各仓储重复造 GetByXxx 轮子。

// resByCode 按 code 读取存活资源（公开列投影，不含密文列）：列表/详情/校验等只读场景用。
//
// 查询结果类型直接用 entity.ResourcePublic：GORM 按投影结构体字段生成 SELECT，
// 自动排除 secret_attrs，且新增公开字段无需维护列清单。
func resByCode(ctx context.Context, repo repository.Resource, code string) (*entity.Resource, error) {
	var pub entity.ResourcePublic
	if err := repo.GetByCond(ctx, model.NewCond().Eq("code", strings.ToLower(code)).Dest(&pub)); err != nil {
		return nil, err
	}
	return pub.ToResource(), nil
}

// resByCodeWithDeleted 按 code 读取资源（公开列投影，含软删行）：删除/启停等只需判断存活与
// 基础字段、不涉及密文的场景用，避免无谓读取密文列。
func resByCodeWithDeleted(ctx context.Context, repo repository.Resource, code string) (*entity.Resource, error) {
	var pub entity.ResourcePublic
	if err := repo.GetByCond(ctx, model.NewCond().Eq("code", strings.ToLower(code)).IncludeDeleted().Dest(&pub)); err != nil {
		return nil, err
	}
	return pub.ToResource(), nil
}

// resFullByCode 按 code 读取整行（含密文列）：密文合并、清空与读取明文敏感属性的场景必须用它，
// includeDeleted=true 时含软删行（保存/删除前的旧行可能已被软删）
func resFullByCode(ctx context.Context, repo repository.Resource, code string, includeDeleted bool) (*entity.Resource, error) {
	var res entity.Resource
	cond := model.NewCond().Eq("code", strings.ToLower(code))
	if includeDeleted {
		cond = cond.IncludeDeleted()
	}
	if err := repo.GetByCond(ctx, cond.Dest(&res)); err != nil {
		return nil, err
	}
	return &res, nil
}

// resFullListByCodes 按 code 集合批量读取整行（含密文列）：业务模块批量取快照计算连接指纹，
// 公开投影拿不到密文摘要会导致改口令后池键不变（复用旧连接）
func resFullListByCodes(ctx context.Context, repo repository.Resource, typ int8, codes []string) ([]*entity.Resource, error) {
	if len(codes) == 0 {
		return []*entity.Resource{}, nil
	}
	cond := model.NewCond().In("code", lowerCodes(codes)).OrderByAsc(model.IdColumn)
	if typ != 0 {
		cond = cond.Eq("type", typ)
	}
	return repo.SelectByCond(ctx, cond)
}

// resNamesByCodes 按 code 集合批量读取存活资源的 code → name：走公开列投影（不读密文列），
// 供规则校验与历史事件还原名称等只关心「是否存在 + 叫什么」的场景使用；
// 软删行由基座条件统一排除，停用行保留（停用不等于不存在）
func resNamesByCodes(ctx context.Context, repo repository.Resource, typ int8, codes []string) (map[string]string, error) {
	if len(codes) == 0 {
		return map[string]string{}, nil
	}
	var rows []entity.ResourcePublic
	cond := model.NewCond().In("code", lowerCodes(codes))
	if typ != 0 {
		// 资源 code 全局唯一（uniq_resource_code），类型只用于收窄：传 0 表示不限类型
		cond = cond.Eq("type", typ)
	}
	if err := repo.SelectByCondToAny(ctx, cond, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for i := range rows {
		out[rows[i].Code] = rows[i].Name
	}
	return out, nil
}

// resExistsIdentity 同类型下是否存在相同身份指纹的存活资源（excludeCode 用于修改时排除自身）
func resExistsIdentity(ctx context.Context, repo repository.Resource, typ int8, identityKey, excludeCode string) (bool, error) {
	if identityKey == "" {
		return false, nil
	}
	// 仅存活行参与身份查重：软删行靠 alive_token 退出唯一索引
	cond := model.NewCond().Eq("type", typ).Eq("identity_key", identityKey).Eq("alive_token", 0)
	if excludeCode != "" {
		cond = cond.Ne("code", strings.ToLower(excludeCode))
	}
	return repo.Exists(ctx, cond)
}

// resCountByType 按类型统计可达资源数（codes 为 nil 表示不限，空切片表示无可达资源）
func resCountByType(ctx context.Context, repo repository.Resource, typ int8, codes []string) (int64, error) {
	if codes != nil && len(codes) == 0 {
		return 0, nil
	}
	cond := model.NewCond().Eq("type", typ)
	if codes != nil {
		cond = cond.In("code", codes)
	}
	return repo.CountByCond(ctx, cond)
}

// resListByType 读取某类型全部存活资源（指标采样、索引重建等遍历用）
func resListByType(ctx context.Context, repo repository.Resource, typ int8) ([]*entity.Resource, error) {
	return repo.SelectByCond(ctx, model.NewCond().Eq("type", typ).OrderByAsc(model.IdColumn))
}

// attrDefsByType 读取某类型可见的属性定义：全局（resource_type=0）+ 该类型专属
func attrDefsByType(ctx context.Context, repo repository.AttrDef, typ int8) ([]*entity.ResourceAttrDef, error) {
	return repo.SelectByCond(ctx, model.NewCond().
		In("resource_type", []int8{0, typ}).
		OrderByAsc("sort").OrderByAsc(model.IdColumn))
}

// attrDefsAll 读取全部属性定义
func attrDefsAll(ctx context.Context, repo repository.AttrDef) ([]*entity.ResourceAttrDef, error) {
	return repo.SelectByCond(ctx, model.NewCond().
		OrderByAsc("resource_type").OrderByAsc("sort").OrderByAsc(model.IdColumn))
}

// attrDefById 按主键读取属性定义
func attrDefById(ctx context.Context, repo repository.AttrDef, id uint64) (*entity.ResourceAttrDef, error) {
	return repo.GetById(ctx, id)
}

// attrDefUpdate 修改属性定义；attr_key / data_type 创建后不可改（更新列白名单不含它们）
func attrDefUpdate(ctx context.Context, repo repository.AttrDef, d *entity.ResourceAttrDef) error {
	values := map[string]any{
		"label":         d.Label,
		"required":      d.Required,
		"unique_attr":   d.UniqueAttr,
		"searchable":    d.Searchable,
		"list_visible":  d.ListVisible,
		"group_key":     d.GroupKey,
		"sort":          d.Sort,
		"options":       d.Options,
		"rules":         d.Rules,
		"default_value": d.DefaultValue,
		"description":   d.Description,
	}
	_, err := repo.UpdateByCond(ctx, values, model.NewCond().Eq(model.IdColumn, d.Id))
	return err
}

// attrDefDelete 物理删除属性定义（硬删除表：删除后同名属性可立即重建）
func attrDefDelete(ctx context.Context, repo repository.AttrDef, id uint64) error {
	return repo.DeleteByCond(ctx, model.NewCond().Eq(model.IdColumn, id))
}

// attrIndexDeleteByResource 删除某资源上的全部索引行
func attrIndexDeleteByResource(ctx context.Context, repo repository.AttrIndex, typ int8, code string) error {
	return repo.DeleteByCond(ctx, model.NewCond().Eq("resource_type", typ).Eq("resource_code", code))
}

// attrIndexDeleteByTypeAttr 删除某类型某属性的全部索引行
func attrIndexDeleteByTypeAttr(ctx context.Context, repo repository.AttrIndex, typ int8, attrKey string) error {
	return repo.DeleteByCond(ctx, model.NewCond().Eq("resource_type", typ).Eq("attr_key", attrKey))
}

// attrIndexExistsDuplicate 唯一属性值是否已被其他资源占用（excludeCode 用于修改时排除自身）
func attrIndexExistsDuplicate(ctx context.Context, repo repository.AttrIndex, typ int8, attrKey, uniqHash, excludeCode string) (bool, error) {
	if uniqHash == "" {
		return false, nil
	}
	cond := model.NewCond().Eq("resource_type", typ).Eq("attr_key", attrKey).Eq("uniq_hash", uniqHash)
	if excludeCode != "" {
		cond = cond.Ne("resource_code", excludeCode)
	}
	return repo.Exists(ctx, cond)
}

// changePage 按资源 code 分页读取变更记录（倒序），返回值携带本次实际生效的页码/页大小
func changePage(ctx context.Context, repo repository.Change, code string, pageNum, pageSize int) (*model.PageResult[*entity.ResourceChange], error) {
	return repo.PageByCond(ctx,
		model.NewCond().Eq("resource_code", code).OrderByDesc(model.IdColumn),
		model.PageParam{PageNum: pageNum, PageSize: pageSize})
}
