package persistence

import (
	"context"
	"errors"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 资源模块仓储实现。
//
// 通用能力全部复用基座 base.RepoImpl（增删改查、按条件读取、存在性、计数、分页；
// 事务内读取用基座的 ctx 版入口）。这里只保留基座表达不了的资源专属写入与查询。

// likeKeywordEscaper 把关键字转义为 SQL LIKE（ESCAPE '!'）字面量，避免 _ % ! 被当作通配/转义符
var likeKeywordEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

type resourceRepoImpl struct {
	base.RepoImpl[*entity.Resource]
}

func (r *resourceRepoImpl) Update(ctx context.Context, res *entity.Resource, secretChanged bool) error {
	cond := model.NewCond().Eq("code", res.Code).Eq(model.DeletedColumn, model.ModelUndeleted)
	// 不按影响行数判错：值未变化的保存（幂等重写）在部分驱动下影响行数为 0，属正常
	_, err := gormx.UpdateByCond(ctx, &entity.Resource{}, resourceUpdateColumns(res, secretChanged), cond)
	return err
}

// resourceUpdateColumns 保存时写入的可编辑列。
//
// status 只走启停接口、alive_token 只在软删时写、密文列仅在变化时落库（避免无谓的密文重写）。
// 新增公开列必须同步这里：漏写不会报错，只会让该列在保存时静默保持旧值，
// update_columns_test.go 按 GORM 命名策略逐字段校验，防止这种漂移。
func resourceUpdateColumns(res *entity.Resource, secretChanged bool) map[string]any {
	values := map[string]any{
		"name":                    res.Name,
		"variant":                 res.Variant,
		"host":                    res.Host,
		"port":                    res.Port,
		"ssh_tunnel_machine_code": res.SshTunnelMachineCode,
		"remark":                  res.Remark,
		"extra":                   res.Extra,
		"identity_key":            res.IdentityKey,
		"secret_keys":             res.SecretKeys,
	}
	if secretChanged {
		values["secret_attrs"] = res.SecretAttrs
	}
	return values
}

func (r *resourceRepoImpl) SoftDelete(ctx context.Context, code string) error {
	values := map[string]any{
		model.DeletedColumn:    model.ModelDeleted,
		model.DeleteTimeColumn: time.Now(),
		// 软删行把 alive_token 置为自身 id：退出 (type, identity_key, alive_token) 唯一索引，
		// 让同身份资源可以重新录入，同时保证软删行之间互不冲突
		"alive_token":  gorm.Expr("id"),
		"secret_attrs": "",
		"secret_keys":  "",
	}
	cond := model.NewCond().Eq("code", code).Eq(model.DeletedColumn, model.ModelUndeleted)
	rows, err := gormx.UpdateByCond(ctx, &entity.Resource{}, values, cond)
	if err != nil {
		return err
	}
	if rows == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *resourceRepoImpl) UpdateStatus(ctx context.Context, code string, status int8) error {
	values := map[string]any{"status": status}
	cond := model.NewCond().Eq("code", code).Eq(model.DeletedColumn, model.ModelUndeleted)
	_, err := gormx.UpdateByCond(ctx, &entity.Resource{}, values, cond)
	return err
}

// PageList 资源专属分页：可达 code 集合 + 属性索引子查询，基座分页表达不了。
// 结果按公开列投影（*entity.ResourcePublic）读取：GORM 按投影结构体字段生成 SELECT，
// 自动排除 secret_attrs 密文列，新增公开字段无需维护列清单。
func (r *resourceRepoImpl) PageList(ctx context.Context, cond *repository.ResourceListCond) ([]*entity.Resource, int64, error) {
	if cond.Codes != nil && len(cond.Codes) == 0 {
		return []*entity.Resource{}, 0, nil
	}
	// 过滤顺序固定：可达 code 集合 → 类型/关键字/variant/属性 → 排序 → 分页
	q := gormx.DB(ctx).Model(&entity.Resource{}).
		Where(model.DeletedColumn+" = ?", model.ModelUndeleted)
	if cond.Type != 0 {
		q = q.Where("type = ?", cond.Type)
	}
	if cond.Codes != nil {
		q = q.Where("code IN ?", cond.Codes)
	}
	if kw := strings.TrimSpace(cond.Keyword); kw != "" {
		like := "%" + likeKeywordEscaper.Replace(kw) + "%"
		q = q.Where("(LOWER(name) LIKE LOWER(?) ESCAPE '!' OR LOWER(code) LIKE LOWER(?) ESCAPE '!' OR LOWER(host) LIKE LOWER(?) ESCAPE '!')", like, like, like)
	}
	if cond.Variant != "" {
		q = q.Where("variant = ?", cond.Variant)
	}
	if cond.AttrKey != "" {
		sub := gormx.DB(ctx).Model(&entity.ResourceAttrIndex{}).
			Select("resource_code").
			Where("resource_type = ? AND attr_key = ? AND str_val = ?", cond.Type, cond.AttrKey, cond.AttrValue)
		q = q.Where("code IN (?)", sub)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []*entity.Resource{}, 0, nil
	}
	pageNum, pageSize := cond.PageNum, cond.PageSize
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	order := model.IdColumn + " ASC"
	if cond.OrderByDesc {
		order = model.IdColumn + " DESC"
	}
	var pubs []*entity.ResourcePublic
	if err := q.Order(order).Offset((pageNum - 1) * pageSize).Limit(pageSize).Find(&pubs).Error; err != nil {
		return nil, 0, err
	}
	list := make([]*entity.Resource, 0, len(pubs))
	for _, p := range pubs {
		list = append(list, p.ToResource())
	}
	return list, total, nil
}

func (r *resourceRepoImpl) CountByTunnelMachineCode(ctx context.Context, machineCode string) (int64, error) {
	return r.CountByCond(ctx, model.NewCond().Eq("ssh_tunnel_machine_code", machineCode))
}

type attrDefRepoImpl struct {
	base.RepoImpl[*entity.ResourceAttrDef]
}

type attrIndexRepoImpl struct {
	base.RepoImpl[*entity.ResourceAttrIndex]
}

type changeRepoImpl struct {
	base.RepoImpl[*entity.ResourceChange]
}

// typeStateRepoImpl 类型状态表没有代理主键（主键即 resource_type），实体不实现 model.ModelI，
// 无法用基座泛型仓储，保留最小实现（读走 gormx ctx 入口 + 基座未找到翻译）。
type typeStateRepoImpl struct{}

func (r *typeStateRepoImpl) Get(ctx context.Context, resourceType int8) (*entity.ResourceTypeState, error) {
	var st entity.ResourceTypeState
	if err := gormx.DB(ctx).Where("resource_type = ?", resourceType).First(&st).Error; err != nil {
		return nil, gormx.TranslateNotFound(err)
	}
	return &st, nil
}

func (r *typeStateRepoImpl) ListAll(ctx context.Context) ([]*entity.ResourceTypeState, error) {
	var list []*entity.ResourceTypeState
	if err := gormx.DB(ctx).Order("resource_type ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *typeStateRepoImpl) Save(ctx context.Context, st *entity.ResourceTypeState) error {
	now := time.Now()
	st.UpdatedAt = &now
	// 主键即 resource_type：Save 走 upsert（不存在则插入，存在则整行更新）
	return gormx.DB(ctx).Save(st).Error
}

// StartRebuild 条件抢占重建状态：仅非 rebuilding 状态可写入；
// 无状态行时插入新行，并发插入冲突则按已存在且被占用处理
func (r *typeStateRepoImpl) StartRebuild(ctx context.Context, st *entity.ResourceTypeState) (bool, error) {
	now := time.Now()
	st.UpdatedAt = &now
	res := gormx.DB(ctx).Model(&entity.ResourceTypeState{}).
		Where("resource_type = ? AND state <> ?", st.ResourceType, entity.TypeStateRebuilding).
		Updates(map[string]any{
			"schema_version": st.SchemaVersion,
			"state":          st.State,
			"task_key":       st.TaskKey,
			"cursor":         st.Cursor,
			"last_error":     st.LastError,
			"started_at":     st.StartedAt,
			"finished_at":    st.FinishedAt,
			"updated_at":     st.UpdatedAt,
		})
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected > 0 {
		return true, nil
	}
	if _, err := r.Get(ctx, st.ResourceType); err == nil {
		return false, nil
	} else if !errors.Is(err, model.ErrNotFound) {
		return false, err
	}
	if err := gormx.DB(ctx).Create(st).Error; err != nil {
		if _, gerr := r.Get(ctx, st.ResourceType); gerr == nil {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

var _ repository.Resource = (*resourceRepoImpl)(nil)
var _ repository.AttrDef = (*attrDefRepoImpl)(nil)
var _ repository.AttrIndex = (*attrIndexRepoImpl)(nil)
var _ repository.Change = (*changeRepoImpl)(nil)
var _ repository.TypeState = (*typeStateRepoImpl)(nil)
