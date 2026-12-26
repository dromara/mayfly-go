package application

import (
	"context"
	"errors"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
)

// Resource 运维资源统一应用服务
type Resource interface {
	// GetByCode 详情（不含密文与内部列）
	GetByCode(ctx context.Context, code string) (*dto.ResourceVO, error)
	// GetTypeByCode 按 code 仅读取资源类型（权限码解析等轻量场景用，不做关系装配与对象可达校验）
	GetTypeByCode(ctx context.Context, code string) (int8, error)
	// GetSnapshotByCode 业务模块读取稳定语义快照（按类型 + code）：停用资源拒绝被运行态消费
	GetSnapshotByCode(ctx context.Context, typ int8, code string) (*entity.ResourceSnapshot, error)
	// GetLiveSnapshotByCode 管理面读取稳定语义快照（按类型 + code）：只校验存活与类型匹配，不施加停用闸门
	GetLiveSnapshotByCode(ctx context.Context, typ int8, code string) (*entity.ResourceSnapshot, error)
	// ListSnapshotsByCodes 业务模块批量读取快照
	ListSnapshotsByCodes(ctx context.Context, typ int8, codes []string) ([]*entity.ResourceSnapshot, error)
	// ListSnapshotsByType 业务模块读取某类型全部存活资源快照（指标采样/后台任务遍历用）
	ListSnapshotsByType(ctx context.Context, typ int8) ([]*entity.ResourceSnapshot, error)
	// LookupNames 按类型 + code 集合读取未删除资源的展示名（code → name）：只回答「是否存在 +
	// 叫什么」，不受停用闸门影响（停用资源仍是合法规则目标，历史告警事件也必须能还原名称）；
	// 需要连接可消费性请用 GetSnapshotByCode / ListSnapshotsByCodes
	LookupNames(ctx context.Context, typ int8, codes []string) (map[string]string, error)
	// CollectMetrics 按类型 + code 调用该类型注册的 MetricProvider 批量采样（同一时间快照）。
	// 资源行不存在时仍以最小资源标识调用 provider（由 provider 给出存活类结论），
	// 仅当类型未注册指标提供者时返回 ErrMetricProviderNotRegistered。
	CollectMetrics(ctx context.Context, typ int8, code string, metrics []string) (*MetricSnapshot, error)
	// GetSecrets 读取资源明文敏感属性（仅业务模块构建连接使用，禁止直接回显）
	GetSecrets(ctx context.Context, typ int8, code string) (map[string]string, error)
	// Save 新增（code 为空）或修改（按 code 定位）
	Save(ctx context.Context, req *dto.SaveReq) (*dto.ResourceVO, error)
	// Delete 逻辑删除（软删行退出身份唯一索引并清空密文）
	Delete(ctx context.Context, code string) error
	// ChangeStatus 启停（全类型统一；停用后快照入口拒绝该资源被连接构建消费）
	ChangeStatus(ctx context.Context, code string, status int8) error
	// TestConn 连接测试（dry-run 不落库）
	TestConn(ctx context.Context, req *dto.TestConnReq) (*ConnTestResult, error)
	// PageList 分页列表（单类型必填；过滤顺序固定）
	PageList(ctx context.Context, accountId uint64, req *dto.QueryReq) (*dto.PageResult, error)
	// Counts 按类型统计可达资源数；tagPath 非空时仅统计该标签路径下可达的资源（资源树页签计数用）
	Counts(ctx context.Context, accountId uint64, types []int8, tagPath string) (map[string]int64, error)
	// ListAccessibleByType 返回账号按标签树可达的某类型全部资源实体（AI 资源目录等内部消费）
	ListAccessibleByType(ctx context.Context, accountId uint64, typ int8) ([]*entity.Resource, error)
	// ListTypes 返回类型描述与表单 schema
	ListTypes(ctx context.Context) ([]*TypeDesc, error)
	// Changes 变更记录分页
	Changes(ctx context.Context, code string, pageNum, pageSize int) (*dto.ChangePage, error)
	// CountTunnelReferences 统计以指定机器为 SSH 隧道的存活资源数（机器删除守卫用）
	CountTunnelReferences(ctx context.Context, machineCode string) (int64, error)
}

// TypeDesc 类型描述（/resources/types 响应项）
type TypeDesc struct {
	Type          int8                `json:"type"`
	Key           string              `json:"key"`
	Label         string              `json:"label"`
	Icon          string              `json:"icon"`
	Category      string              `json:"category"`
	SchemaVersion model.Int64         `json:"schemaVersion"`
	Variants      []VariantDef        `json:"variants"`
	Capabilities  Capabilities        `json:"capabilities"`
	Perm          Perm                `json:"perm"`
	Schema        *ResourceFormSchema `json:"schema"`
}

// resourceAuthCertApp 资源模块依赖的最小授权凭证能力面（避免依赖凭证应用层全部方法）
type resourceAuthCertApp interface {
	SyncResourceAuthCerts(ctx context.Context, param *tagdto.RelateAuthCert) ([]*tagentity.ResourceAuthCert, error)
	ListResourceAuthCerts(ctx context.Context, resourceType tagentity.TagType, resourceCode string) ([]*tagentity.ResourceAuthCert, error)
	ListResourceAuthCertsByResources(ctx context.Context, resources map[int8][]string) (map[int8]map[string][]*tagentity.ResourceAuthCert, error)
	GetCompleteAuthCert(ctx context.Context, authCertCode string) (*tagentity.ResourceAuthCert, error)
	FindResourceAuthCert(ctx context.Context, resourceType tagentity.TagType, resourceCode string) (*tagentity.ResourceAuthCert, error)
	GetPublicAuthCertNames(ctx context.Context, codes []string) (map[string]string, error)
}

type resourceAppImpl struct {
	resourceRepo repository.Resource      `inject:"T"`
	attrDefRepo  repository.AttrDef       `inject:"T"`
	indexRepo    repository.AttrIndex     `inject:"T"`
	changeRepo   repository.Change        `inject:"T"`
	stateRepo    repository.TypeState     `inject:"T"`
	tagApp       tagapp.TagTreeReader     `inject:"T"`
	tagWriter    tagapp.ResourceTagWriter `inject:"T"`
	authCertApp  resourceAuthCertApp      `inject:"T"`
	// accessApp 统一授权门面：对象级可达判定唯一入口（禁止绕门面直连 tag CanAccess*）
	accessApp accessapp.Access `inject:"T"`
}

var _ Resource = (*resourceAppImpl)(nil)

// 凭证窄接口必须与 tag 侧真实接口保持同签名，避免装配期类型不匹配导致启动失败。
var _ resourceAuthCertApp = tagapp.ResourceAuthCert(nil)

func InitIoc() {
	ioc.Register(new(resourceAppImpl))
}

func GetResourceApp() Resource {
	return ioc.Get[Resource]()
}

// GetSnapshotByCode 包级门面：按类型 + code 读取稳定语义快照（业务模块读取入口）
func GetSnapshotByCode(ctx context.Context, typ int8, code string) (*entity.ResourceSnapshot, error) {
	return GetResourceApp().GetSnapshotByCode(ctx, typ, code)
}

// ListSnapshotsByCodes 包级门面：按类型 + code 集合批量读取稳定语义快照
func ListSnapshotsByCodes(ctx context.Context, typ int8, codes []string) ([]*entity.ResourceSnapshot, error) {
	return GetResourceApp().ListSnapshotsByCodes(ctx, typ, codes)
}

// LookupNames 包级门面：按类型 + code 集合读取存活资源展示名（存在性校验与名称回显入口，不判停用）
func LookupNames(ctx context.Context, typ int8, codes []string) (map[string]string, error) {
	return GetResourceApp().LookupNames(ctx, typ, codes)
}

// GetSecrets 包级门面：按类型 + code 读取资源明文密文配置（业务模块连接装配入口）
func GetSecrets(ctx context.Context, typ int8, code string) (map[string]string, error) {
	return GetResourceApp().GetSecrets(ctx, typ, code)
}

// CollectMetrics 包级门面：按类型 + code 批量采样指标快照（告警评估器入口）
func CollectMetrics(ctx context.Context, typ int8, code string, metrics []string) (*MetricSnapshot, error) {
	return GetResourceApp().CollectMetrics(ctx, typ, code, metrics)
}

var errCodeConflict = errors.New("resource code conflict")
