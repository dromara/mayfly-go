package application

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/repository"
	"mayfly-go/pkg/gormx"
)

// policyCacheTtl 策略候选集的缓存时长。
//
// 与 db ACL 快照同口径（10s）：数据面每条语句都要取一次候选策略，直查库会把往返
// 放大到语句级；配置面保存/删除时本实例主动失效，多实例部署的最坏情况就是这个 TTL。
const policyCacheTtl = 10 * time.Second

// PolicySource 对象级策略来源：按对象的作用域与种类取候选策略。
//
// 单独抽成接口而不是让门面直连仓储：判定链只依赖「能拿到策略」，
// 当前实现读数据库，将来换成缓存/双跑对照/外部 PDP 都不用改判定链。
type PolicySource interface {
	// ListByObject 判定路径的候选集：只取可能覆盖该对象作用域的策略（按作用域引用预筛）。
	ListByObject(ctx context.Context, obj entity.Object) ([]entity.Policy, error)
	// ListByKind 该作用域类型 + 种类下的全部策略，不按作用域预筛。
	//
	// 只给诊断面用：预筛会把「作用域不覆盖」的策略直接滤掉，而那正是运维最想看到的
	// 未命中原因。两者都是 scopeCovers 的超集，因此裁决结论完全一致。
	ListByKind(ctx context.Context, scopeType int8, kind string) ([]entity.Policy, error)
}

// PolicyCache 策略缓存的失效能力：配置面写成功后立即失效，避免「刚配好不生效」。
type PolicyCache interface {
	Invalidate()
}

type policySourceImpl struct {
	policyRepo repository.Policy `inject:"T"`

	mu sync.RWMutex
	// generation 每次失效递增：回源期间若发生写入失效，旧查询结果不得再写回缓存。
	generation uint64
	cache      map[string]policyCacheEntry
}

type policyCacheEntry struct {
	policies []entity.Policy
	expires  time.Time
}

var _ PolicySource = (*policySourceImpl)(nil)
var _ PolicyCache = (*policySourceImpl)(nil)

func (s *policySourceImpl) ListByObject(ctx context.Context, obj entity.Object) ([]entity.Policy, error) {
	// 资源本体（Kind 为空）不参与对象级策略：它的授权只由资源树表达，
	// 这里若也查策略，会让「给库配的规则」和「库本身可达」两套语义互相污染
	if obj.Kind == "" {
		return nil, nil
	}
	refs := obj.Scope.CoveringRefs()
	// 事务内不读写共享缓存：缓存可能是事务开始前的快照（看不见本事务写入），
	// 也不能把未提交结果写回缓存供其他请求读到；按 ctx 走事务连接查库。
	if gormx.InTx(ctx) {
		records, err := s.policyRepo.ListCandidates(ctx, obj.Scope.Type, obj.Kind, refs)
		if err != nil {
			return nil, err
		}
		return clonePolicies(activePolicies(records)), nil
	}
	// 候选集已按作用域预筛，缓存键必须带上作用域：共用别的作用域的候选集等于漏判
	key := policyCacheKey(obj.Scope.Type, obj.Kind, refs)

	s.mu.RLock()
	entry, ok := s.cache[key]
	generation := s.generation
	s.mu.RUnlock()
	if ok && time.Now().Before(entry.expires) {
		return clonePolicies(entry.policies), nil
	}

	records, err := s.policyRepo.ListCandidates(ctx, obj.Scope.Type, obj.Kind, refs)
	if err != nil {
		return nil, err
	}
	policies := activePolicies(records)

	s.mu.Lock()
	// 回源期间发生过失效（写库已完成）：本次读到的是失效前快照，不能写回缓存，
	// 否则下一次判定会拿到旧规则，破坏「写后立即生效」；不缓存也不影响本次返回。
	if s.generation == generation {
		if s.cache == nil {
			s.cache = make(map[string]policyCacheEntry)
		}
		// 写前清掉过期条目：预筛后缓存键按作用域变多，不清理会随访问过的作用域无界增长
		now := time.Now()
		for k, v := range s.cache {
			if now.After(v.expires) {
				delete(s.cache, k)
			}
		}
		s.cache[key] = policyCacheEntry{policies: policies, expires: now.Add(policyCacheTtl)}
	}
	s.mu.Unlock()
	return clonePolicies(policies), nil
}

// ListByKind 诊断面取全量候选：不快取，诊断要反映当前配置而不是 TTL 内的旧快照。
func (s *policySourceImpl) ListByKind(ctx context.Context, scopeType int8, kind string) ([]entity.Policy, error) {
	if kind == "" {
		return nil, nil
	}
	records, err := s.policyRepo.ListByKind(ctx, scopeType, kind)
	if err != nil {
		return nil, err
	}
	return toPolicies(records), nil
}

// Invalidate 清空全部候选集。策略是低频配置，清一张全表比按 key 精确剔除更不容易漏。
//
// 递增 generation 同时作废正在进行中的回源写入，避免旧快照在失效后被并发写回。
func (s *policySourceImpl) Invalidate() {
	s.mu.Lock()
	s.generation++
	s.cache = nil
	s.mu.Unlock()
}

// clonePolicies 返回候选策略副本：缓存内部切片不得泄露给调用方，
// 否则任一处就地修改都会污染后续命中缓存的所有判定。
func clonePolicies(policies []entity.Policy) []entity.Policy {
	if policies == nil {
		return nil
	}
	out := make([]entity.Policy, len(policies))
	for i := range policies {
		out[i] = policies[i]
		out[i].Subjects = slices.Clone(policies[i].Subjects)
		out[i].Actions = slices.Clone(policies[i].Actions)
	}
	return out
}

// policyCacheKey 候选集缓存键：作用域类型 + 种类 + 预筛引用集合。
//
// 引用集合由 CoveringRefs 按固定顺序产出，同一作用域必然得到同一个键；
// 不同作用域若恰好算出同一集合，共享候选集也是正确的（查询条件完全相同）。
func policyCacheKey(scopeType int8, kind string, refs []string) string {
	return strconv.Itoa(int(scopeType)) + "|" + kind + "|" + strings.Join(refs, "\x00")
}

func toPolicies(records []*entity.PolicyRecord) []entity.Policy {
	policies := make([]entity.Policy, 0, len(records))
	for _, record := range records {
		policies = append(policies, record.ToPolicy())
	}
	return policies
}

// activePolicies 判定路径的候选集：停用的策略不进来。
//
// 为什么在来源处就剔掉，而不是只靠 Policy.MatchReason 里的同义判据：数据面还有几条集合/存在性
// 路径（baseCandidates、RowFilters、HasPatternRules）是按 ScopeCovers/SubjectCovers 自己筛的，
// 不经 MatchReason；它们一旦看到停用策略，就会出现「单对象判定不命中、集合过滤却当它生效」的
// 分叉。匹配链里的守卫仍保留（两道都要）：诊断面喂进来的是含停用策略的全量候选。
func activePolicies(records []*entity.PolicyRecord) []entity.Policy {
	policies := make([]entity.Policy, 0, len(records))
	for _, record := range records {
		if !record.Enabled() {
			continue
		}
		policies = append(policies, record.ToPolicy())
	}
	return policies
}
