package repository

import (
	"context"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/base"
)

// ResourceListCond 资源分页查询条件（过滤顺序固定：可达 code 集合 → 类型/关键字/variant/属性 → 排序 → 分页）
type ResourceListCond struct {
	// Type 资源类型数值（0 表示全部已注册类型跨类型分页；指定类型时为单类型列表）
	Type int8
	// Codes 标签树可达的资源 code 集合：nil 表示不限；空切片表示无可达资源（直接返回空页）
	Codes []string
	// Keyword 模糊匹配 name / code / host
	Keyword string
	// Variant 子类型精确筛选（空串表示不限）
	Variant string
	// AttrKey 按可检索属性筛选的键（必须与 AttrValue 同时给出，且属性必须声明 searchable）
	AttrKey string
	// AttrValue 按可检索属性筛选的值
	AttrValue string
	// PageNum 页码（从 1 开始，<=0 归一为 1）
	PageNum int
	// PageSize 每页条数（<=0 归一为 10）
	PageSize int
	// OrderByDesc 是否按 id 倒序（默认正序）
	OrderByDesc bool
}

// Resource 资源主表仓储。
//
// 通用能力（增删改查、按条件读取、存在性、计数、分页）一律复用基座 base.Repo；
// 事务内读取必须用基座的 ctx 版入口（GetByCond / SelectByCond / PageByCond / Exists）。
// 这里只声明基座表达不了的资源专属能力：按 code 的部分列更新（含密文列按需落库）、
// 带可达集合与属性子查询的分页、隧道引用统计。
type Resource interface {
	base.Repo[*entity.Resource]

	// Update 按 code 更新资源可编辑列（name/variant/host/port/tunnel/remark/extra/identity/secretKeys）；
	// secretChanged=true 时一并落 secret_attrs 密文列（密文未变时不重写该列，避免无谓的密文变更）
	Update(ctx context.Context, r *entity.Resource, secretChanged bool) error
	// SoftDelete 逻辑删除：软删行写 alive_token=id 退出身份唯一索引，并清空密文
	SoftDelete(ctx context.Context, code string) error
	// UpdateStatus 启停资源（状态是 t_resource 公共列，全类型统一可启停）
	UpdateStatus(ctx context.Context, code string, status int8) error
	// PageList 分页查询（过滤顺序见 ResourceListCond）；返回当前页与总数
	PageList(ctx context.Context, cond *ResourceListCond) ([]*entity.Resource, int64, error)
	// CountByTunnelMachineCode 统计以指定机器为 SSH 隧道的存活资源数（机器删除守卫用）
	CountByTunnelMachineCode(ctx context.Context, machineCode string) (int64, error)
}

// AttrDef 自定义属性定义仓储（硬删除表）：全部能力由基座提供
type AttrDef interface {
	base.Repo[*entity.ResourceAttrDef]
}

// AttrIndex 可检索/唯一属性索引仓储（派生数据，物理删除）：全部能力由基座提供
type AttrIndex interface {
	base.Repo[*entity.ResourceAttrIndex]
}

// Change 资源变更记录仓储（只追加）：全部能力由基座提供
type Change interface {
	base.Repo[*entity.ResourceChange]
}

// TypeState 类型维护状态仓储（t_resource_type_state）。
//
// 该表主键就是 resource_type、没有代理主键，实体不实现 model.ModelI，无法用基座泛型仓储，
// 因此保留最小自定义接口（实现仍走 gormx 的 ctx 入口）。
type TypeState interface {
	// Get 读取类型维护状态；无记录返回 model.ErrNotFound（应用层按「默认 ready」处理）
	Get(ctx context.Context, resourceType int8) (*entity.ResourceTypeState, error)
	// ListAll 读取全部类型状态（启动期中断自愈遍历用）
	ListAll(ctx context.Context) ([]*entity.ResourceTypeState, error)
	// Save upsert 类型维护状态（重建中/失败/完成都经此落库，多实例据此裁决并发）
	Save(ctx context.Context, st *entity.ResourceTypeState) error
	// StartRebuild 条件抢占重建状态：仅当类型状态非 rebuilding 时写入 st；
	// 返回 false 表示该类型已在重建中（未写入，调用方按 ErrTypeStateNotReady 拒绝）
	StartRebuild(ctx context.Context, st *entity.ResourceTypeState) (bool, error)
}
