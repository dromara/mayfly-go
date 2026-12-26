package application

import (
	"context"
	"errors"
	"strconv"
	"time"

	"mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/validatorx"
)

// ---------- 错误定义 ----------

var (
	ErrTypeNotRegistered  = errors.New("resource type not registered")
	ErrResourceNotFound   = errors.New("resource not found")
	ErrResourceExist      = errors.New("resource already exists")
	ErrAttrValueDuplicate = errors.New("attribute value duplicate")
	ErrTypeStateNotReady  = errors.New("resource type is under maintenance, please retry later")
	ErrSchemaOutdated     = errors.New("resource schema has changed, please refresh and retry")
	ErrInvalidAttr        = errors.New("invalid attribute")
	// ErrResourceDisabled 资源已停用：启停对所有类型统一开放，停用即不参与连接构建与运行态消费
	// （列表/详情仍可读，便于重新启用）
	ErrResourceDisabled = errors.New("resource has been disabled")
	// ErrMetricProviderNotRegistered 类型未注册指标提供者（无法批量采样指标）
	ErrMetricProviderNotRegistered = errors.New("metric provider not registered")
)

// ---------- 模型定义 ----------

// AttrOption 枚举项（enum / multiEnum 的候选项）
type AttrOption struct {
	// Value 枚举值（落库到 extra 的值）
	Value any `json:"value"`
	// Label 显示名（i18n key 或用户原文）
	Label string `json:"label"`
	// Raw Label 为原文（技术标识等），前端不做 i18n 翻译
	Raw bool `json:"raw,omitempty"`
}

// AttrRules 校验规则（结构化子集）
//
// 规则声明、定义期自检与取值期校验统一复用 pkg/validatorx.Rules，本模块只负责把违规
// 映射为属性校验文案与消息号。
type AttrRules = validatorx.Rules

// ColumnFieldMeta 列属性（host/port/variant/隧道）的表单展示元信息。
//
// 目前只开放占位：同一列在不同资源下语义可以不同（机器/库的 host 是纯主机名，
// redis/mongo 的 host 是含端口的完整地址串），没有这个声明面就只能靠前端写具体类型分支。
// 新增字段前先确认至少有一个模块真的会用（只声明不消费的表面会静默腐成死代码）。
type ColumnFieldMeta struct {
	// Placeholder 输入框占位文案（i18n key）
	Placeholder string `json:"placeholder,omitempty"`
}

// AttrDef 内置属性声明（写在代码里，随类型注册；用户自定义属性见 entity.ResourceAttrDef）
type AttrDef struct {
	// Key 属性键（落库到 extra 顶层；敏感属性落库到 secret_attrs）
	Key string
	// Label 显示名（i18n key）
	Label string
	// Placeholder 输入提示（i18n key，可空）
	Placeholder string
	// DataType 数据类型
	DataType entity.AttrDataType
	// Group 表单分组（endpoint / conn / tls / ssh / proxy / terminal / custom）
	Group string
	// Required 是否必填
	Required bool
	// Default 默认值（新建时生效）
	Default any
	// Variants 条件属性：仅这些 variant 下存在，切换 variant 时清理其余键
	Variants []string
	// Searchable 是否可检索（进入筛选条）
	Searchable bool
	// Unique 是否唯一（必须同时 Searchable）
	Unique bool
	// ListVisible 是否在统一列表中成列
	ListVisible bool
	// Control 特殊控件名：仅限平台级共享控件（tlsMaterial / machineSelector / password，见 sharedControls）
	Control string
	// Options 枚举项
	Options []AttrOption
	// Rules 校验规则
	Rules *AttrRules
	// MaxLen 字符串最大长度
	MaxLen int
	// Span 表单栅格占宽（24 制，缺省跟随布局列宽）：单开关/短输入等窄字段用它避免整行空转
	Span int
	// Fields 嵌套对象子属性（DataType=object 时必填）：子字段同样支持完整类型与校验，
	// 值存于 extra 中该属性的对象值内（嵌套对象/数组整体替换，不做深层 merge-patch）
	Fields []AttrDef
	// Item 列表元素定义（DataType=array 时必填）：缺省为 string 标量元素；可为 object（配合 Fields）
	Item *AttrDef
	// MinItems 列表最少元素数（DataType=array）
	MinItems int
	// MaxItems 列表最多元素数（DataType=array，0 表示不限）
	MaxItems int
}

// IsSecret 是否为敏感属性（secret 类型）
func (a AttrDef) IsSecret() bool { return a.DataType == entity.AttrTypeSecret }

// VariantDef 子类型枚举
type VariantDef struct {
	// Value 子类型值（落库到 Resource.Variant）
	Value string `json:"value"`
	// Label 显示名（i18n key）
	Label string `json:"label"`
	// Default 是否为新建时的默认子类型（一个类型最多一个）
	Default bool `json:"default"`
}

// Perm 资源管理权限码（统一命名 resource:<typeKey>:save/del）。
// 查看不设功能权限码：登录 + 标签可达即可见（由 access 门面判定）。
type Perm struct {
	// Save 保存/启停权限码（必填）
	Save string `json:"save"`
	// Delete 删除权限码（必填）
	Delete string `json:"delete"`
}

// Capabilities 声明式能力位：核心按能力而不是具体类型决定行为
type Capabilities struct {
	// UsesAuthCert 该类型资源挂授权凭证（编辑抽屉出现凭证页签）
	UsesAuthCert bool `json:"usesAuthCert"`
	// RequireAuthCert 至少需要一条凭证（Requires UsesAuthCert）
	RequireAuthCert bool `json:"requireAuthCert"`
	// TunnelProvider 该类型资源可作为其他资源的 SSH 隧道入口（机器类）
	TunnelProvider bool `json:"tunnelProvider"`
	// TunnelVariants 该类型中可作隧道入口的子类型；为空表示该类型全部子类型都可作隧道。
	// 机器只有 ssh 子类型能建 SSH 隧道（rdp/vnc 不能）：由类型自己声明，
	// 核心校验与前端候选过滤都读这份声明，不写死具体子类型值。
	TunnelVariants []string `json:"tunnelVariants,omitempty"`
}

// TypeDef 一类资源的管理模型定义（内置属性只写在代码里，启动时注册）
type TypeDef struct {
	// Type 资源类型数值（必须在 consts 受管类型集合内）
	Type int8
	// ModelVersion 内置模型版本：属性/语义变化时 +1，用于升级映射与 schemaVersion 计算
	ModelVersion uint16
	// Label 类型显示名（i18n key）
	Label string
	// CodePrefix code 生成前缀（^[a-z][a-z0-9]*_$，全局唯一）
	CodePrefix string
	// Icon 类型图标名
	Icon string
	// Category 类型分类（ops 等）
	Category string
	// AttrSets 列属性集（host / port / variant / sshTunnel 的组合）
	AttrSets []string
	// ColumnFieldWhen 列属性（host/port）按 variant 条件显隐：key 为列属性名，值为展示该字段的
	// variant 集合；未声明的列属性在所有 variant 下展示。用于「部分 variant 下端点由结构化属性
	// 拼装（由 SaveNormalizer 写回列）」的场景，如 redis 的集群/哨兵模式
	ColumnFieldWhen map[string][]string
	// ColumnFields 列属性的表单展示元信息（占位/提示）：key 为列属性名。用于同一列在不同资源下
	// 语义不同的场景，如 redis 的 host 列承载 `host:port`（集群/哨兵还要写多个节点），不声明则用通用占位
	ColumnFields map[string]ColumnFieldMeta
	// Variants 子类型枚举
	Variants []VariantDef
	// Attrs 内置属性声明
	Attrs []AttrDef
	// IdentityAttrs 参与去重指纹的属性键
	IdentityAttrs []string
	// IdentityNormalizer 指纹归一化器名（缺省用 resmodel 默认实现）
	IdentityNormalizer string
	// Perm 资源管理权限码
	Perm Perm
	// Capabilities 声明式能力位
	Capabilities Capabilities
}

// SaveContext 一次保存操作里能力接口真正需要的输入。
//
// 只放有消费者的字段：新增字段必须同时出现读取方，否则它会腐成「看起来可用、实际无人读」的
// 第二份状态（保存链路里 diff、版本、标签集合都已在各自单源使用，无需再快照一份）。
type SaveContext struct {
	// AuthCerts 本次保存生效的凭证集合（nil=保留现有，空数组=清空，非空=以列表为准）
	AuthCerts []*tagentity.ResourceAuthCert
}

// ---------- 能力接口 ----------

// SaveNormalizer 保存前归一化（如 db 的连接参数/TLS 字段整理、密文合并）
type SaveNormalizer interface {
	// NormalizeSave 在校验前改写 new；old 为修改前的资源（新建时为 nil）
	NormalizeSave(ctx context.Context, old, new *entity.Resource, sc *SaveContext) error
}

// SaveValidator 类型专属校验（内置声明式校验之外的业务约束）
type SaveValidator interface {
	// ValidateSave 校验不通过返回业务错误
	ValidateSave(ctx context.Context, old, new *entity.Resource, sc *SaveContext) error
}

// DeleteGuard 删除守卫（如机器被隧道引用时拒绝删除）
type DeleteGuard interface {
	// GuardDelete 返回错误即拒绝删除
	GuardDelete(ctx context.Context, r *entity.Resource) error
}

// DeleteReleaseGuard 删除守卫扩展（可选）：校验通过后返回释放闭包，
// 守卫可在删除期间持有并发互斥（如生命周期/运行锁），资源核心在删除事务结束后释放。
// 实现该接口的守卫同时满足 DeleteGuard，资源核心优先调用 GuardDeleteWithRelease。
type DeleteReleaseGuard interface {
	DeleteGuard
	// GuardDeleteWithRelease 校验并持有删除期互斥；release 非空时由资源核心 defer 调用
	GuardDeleteWithRelease(ctx context.Context, r *entity.Resource) (release func(), err error)
}

// DeleteCleaner 删除清理（类型专属从属数据清理）：在资源核心删除事务内、软删之后执行，
// 返回错误整体回滚，保证资源与从属数据清理的原子一致
type DeleteCleaner interface {
	// CleanupDelete 清理资源名下的从属数据
	CleanupDelete(ctx context.Context, r *entity.Resource) error
}

// ChangeListener 变更监听（连接池失效、缓存清理等副作用）
type ChangeListener interface {
	// AfterSave 保存成功后回调（事务提交后执行）
	AfterSave(ctx context.Context, r *entity.Resource)
	// AfterDelete 删除成功后回调
	AfterDelete(ctx context.Context, r *entity.Resource)
}

// TreeNodeDescriptor 资源下挂的标签节点描述（与 tag dto 解耦；投影层统一转 ResourceTag）。
// 层级不设固定上限，Children 递归组织任意层子资源（如 实例→凭证→库→表）。
type TreeNodeDescriptor struct {
	// Type consts 资源类型（必须是 manifest 已登记类型；普通标签不使用、不可为 <=0）
	Type int8
	Code string
	Name string
	// Children 下级节点（投影层统一校验结构：同级唯一、防环与共享节点、递归安全上限、codePath 长度）
	Children []*TreeNodeDescriptor
}

// FindChild 在直接子节点中按 (tagType, code) 命中（零命中返回 nil，不递归）。
func (n *TreeNodeDescriptor) FindChild(tagType int8, code string) *TreeNodeDescriptor {
	if n == nil {
		return nil
	}
	for _, child := range n.Children {
		if child != nil && child.Type == tagType && child.Code == code {
			return child
		}
	}
	return nil
}

// FindDescendant 在子树中按 (tagType, code) 深度优先命中第一个节点（不含自身，零命中返回 nil）。
// 供 provider 往任意层挂载下级时定位目标父节点（如把表挂到 实例→凭证→库 的库节点下）。
func (n *TreeNodeDescriptor) FindDescendant(tagType int8, code string) *TreeNodeDescriptor {
	return n.findDescendant(tagType, code, make(map[*TreeNodeDescriptor]struct{}))
}

func (n *TreeNodeDescriptor) findDescendant(tagType int8, code string, seen map[*TreeNodeDescriptor]struct{}) *TreeNodeDescriptor {
	if n == nil {
		return nil
	}
	seen[n] = struct{}{}
	for _, child := range n.Children {
		if child == nil {
			continue
		}
		if _, dup := seen[child]; dup {
			// 环由投影守卫统一报错，这里只防遍历时自身无限递归
			continue
		}
		if child.Type == tagType && child.Code == code {
			return child
		}
		if got := child.findDescendant(tagType, code, seen); got != nil {
			return got
		}
	}
	return nil
}

// TagNodeHost provider 可用的宿主上下文（只保留 Root 单一可变真源）。
// Root.Children 已由核心预填内置的授权凭证节点（BuildCertNodeDescriptors，按 UsesAuthCert 能力位与有效凭证生成）；
// provider 可向 Root 下追加节点，或用 Root.FindChild/Root.FindDescendant 定位任意层节点后组织下级
// （如 db 把库挂到对应凭证下，库下再挂表）。
// 不再冗余传入 Certs 原始实体：凭证名/显示名已以 Code/Name 在树中，避免第二份真源与过滤口径漂移。
type TagNodeHost struct {
	Root *TreeNodeDescriptor
}

// FindChild 在 host.Root 直接子节点中按 (tagType, code) 命中（零命中返回 nil）。
func (h *TagNodeHost) FindChild(tagType int8, code string) *TreeNodeDescriptor {
	if h == nil {
		return nil
	}
	return h.Root.FindChild(tagType, code)
}

// TagNodeProvider 资源标签子树的节点提供者：同一资源类型可注册多个，按 (order, key) 升序依次执行。
// 契约：只允许在 host.Root 下追加/组织节点，不得修改 Root 自身；实现只做读库取数与纯描述符组装，不得写库。
// 任一 provider 报错整体回滚，错误会包装 provider key。
type TagNodeProvider interface {
	// BuildNodes 组装资源节点下的标签节点；失败整体回滚
	BuildNodes(ctx context.Context, r *entity.Resource, host *TagNodeHost) error
}

// DiagnosticItem 连接测试诊断项
type DiagnosticItem struct {
	// Key 诊断项标识
	Key string `json:"key"`
	// Label 诊断项显示名
	Label string `json:"label"`
	// Value 诊断结果值
	Value string `json:"value"`
	// Status 结论：ok / warn / error
	Status string `json:"status"`
}

// ConnTestResult 连接测试结果（统一契约，各类型的差异放在 Details 里）
type ConnTestResult struct {
	// DurationMs 耗时（毫秒）
	DurationMs int64 `json:"durationMs"`
	// Message 结论消息
	Message string `json:"message"`
	// Details 结构化诊断项
	Details []DiagnosticItem `json:"details,omitempty"`
}

// ConnTestOK 构造连接测试成功结果：耗时由 start 计算，Message 固定 "ok"
func ConnTestOK(start time.Time, details ...DiagnosticItem) *ConnTestResult {
	return &ConnTestResult{DurationMs: time.Since(start).Milliseconds(), Message: "ok", Details: details}
}

// ConnTestFail 构造连接测试失败结果：Message 为错误文案，Details 末尾追加统一 error 诊断项
func ConnTestFail(start time.Time, err error, details ...DiagnosticItem) *ConnTestResult {
	out := make([]DiagnosticItem, 0, len(details)+1)
	out = append(out, details...)
	out = append(out, DiagnosticItem{Key: "error", Label: "error", Value: err.Error(), Status: "error"})
	return &ConnTestResult{DurationMs: time.Since(start).Milliseconds(), Message: err.Error(), Details: out}
}

// ConnTestAuthCertMissing 构造「缺少授权凭证」的连接测试结果（RequireAuthCert 类型统一口径）
func ConnTestAuthCertMissing(start time.Time) *ConnTestResult {
	return &ConnTestResult{
		DurationMs: time.Since(start).Milliseconds(),
		Message:    "auth cert is required",
		Details:    []DiagnosticItem{{Key: "authCert", Label: "authCert", Value: "missing", Status: "error"}},
	}
}

// EndpointText 连接地址展示：host:port（port <= 0 时仅 host）
func EndpointText(host string, port int) string {
	if port <= 0 {
		return host
	}
	return host + ":" + strconv.Itoa(port)
}

// ConnTester 连接测试器（dry-run，不落库）
type ConnTester interface {
	// TestConn 返回结构化诊断结果；ac 为空表示用表单内凭证
	TestConn(ctx context.Context, r *entity.Resource, ac *tagentity.ResourceAuthCert) (*ConnTestResult, error)
}

// ResourceDescriber 资源描述器（AI 资源目录展示用）
type ResourceDescriber interface {
	// Describe 返回标题与明细键值（值会被转成字符串）
	Describe(r *entity.Resource) (title string, detail map[string]any)
}

// FormHydrator 表单回显预处理（只读回显用）：把持久化列还原为结构化表单字段。
//
// 与 SaveNormalizer 互为逆操作：SaveNormalizer 在写入前把结构化字段拼装回持久化列
// （如 redis 把节点列表拼成 host），FormHydrator 在读取回显时把列拆回结构化字段。
// 仅在组装 VO 时调用，入参 extra 为可写的回显副本，不得修改实体本身。
type FormHydrator interface {
	HydrateForm(r *entity.Resource, extra map[string]any)
}

type OperationTarget struct {
	Id          string
	Code        string
	Name        string
	Description string
	Extra       map[string]string
	Detail      map[string]string
}

// OperationTargetProvider 可操作目标展开器（一条资源展开为多个可操作目标，如机器按凭证展开）
type OperationTargetProvider interface {
	// ListTargets 按账号可达性展开目标；无目标返回空切片（不产出错误目标）
	ListTargets(ctx context.Context, r *entity.Resource, accountId uint64) ([]*OperationTarget, error)
}

type MetricSnapshot struct {
	Values      map[string]float64
	Unavailable map[string]string
	SampledAt   time.Time
}

// MetricProvider 指标提供者（告警评估与列表实时列）
type MetricProvider interface {
	// ResourceName 指标展示用的资源名
	ResourceName(r *entity.Resource) string
	// CollectMetrics 同一时间快照批量采样；未返回的指标由调用方标记为不可判定
	CollectMetrics(ctx context.Context, r *entity.Resource, metrics []string) (*MetricSnapshot, error)
}
