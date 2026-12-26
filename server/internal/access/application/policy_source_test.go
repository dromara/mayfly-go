package application

import (
	"context"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/repository"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/base"

	"github.com/stretchr/testify/require"
)

// hookCandidatesRepo 在真实仓储返回结果后注入钩子：用于在「已读到旧快照、尚未写入缓存」
// 的窗口里模拟写库 + 失效，验证缓存回源竞态。
type hookCandidatesRepo struct {
	repository.Policy
	hook func()
}

func (r *hookCandidatesRepo) ListCandidates(ctx context.Context, scopeType int8, kind string, refs []string) ([]*entity.PolicyRecord, error) {
	records, err := r.Policy.ListCandidates(ctx, scopeType, kind, refs)
	if err != nil {
		return nil, err
	}
	if r.hook != nil {
		hook := r.hook
		r.hook = nil
		hook()
	}
	return records, nil
}

// TestPolicySourceDoesNotUseSharedCacheInTx 事务内读取必须走事务连接见到未提交写入，
// 且不读写共享缓存（否则既可能读到事务前快照，也可能把未提交结果暴露给其他请求）。
func TestPolicySourceDoesNotUseSharedCacheInTx(t *testing.T) {
	policyApp := setupRuleApp(t)
	ctx := context.Background()
	source := &policySourceImpl{policyRepo: policyApp.policyRepo}
	policyApp.policyCache = source
	obj := entity.Object{
		Scope: entity.Scope{Type: consts.ResourceTypeMachine, Ref: "default/1|m1/"},
		Kind:  "machine.command",
		Name:  "rm",
	}
	// 预热缓存为空
	prewarmed, err := source.ListByObject(ctx, obj)
	require.NoError(t, err)
	require.Empty(t, prewarmed)

	require.NoError(t, base.Tx(ctx, func(txCtx context.Context) error {
		if err := policyApp.SaveRule(txCtx, newRule("default/1|m1/")); err != nil {
			return err
		}
		hits, err := source.ListByObject(txCtx, obj)
		require.NoError(t, err)
		require.Len(t, hits, 1, "事务内应读到本事务刚写入的策略")
		key := policyCacheKey(obj.Scope.Type, obj.Kind, obj.Scope.CoveringRefs())
		source.mu.RLock()
		cached := len(source.cache[key].policies)
		source.mu.RUnlock()
		require.Zero(t, cached, "事务内读取不得写入共享缓存")
		return nil
	}))

	hits, err := source.ListByObject(ctx, obj)
	require.NoError(t, err)
	require.Len(t, hits, 1)
}

// TestPolicySourceCacheReturnsIsolatedCopies 缓存命中与未命中都返回副本：
// 缓存内的切片不得泄露给调用方，任一处就地修改都会污染后续所有判定。
func TestPolicySourceCacheReturnsIsolatedCopies(t *testing.T) {
	policyApp := setupRuleApp(t)
	source := &policySourceImpl{policyRepo: policyApp.policyRepo}
	ctx := context.Background()
	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/")))

	obj := entity.Object{
		Scope: entity.Scope{Type: consts.ResourceTypeMachine, Ref: "default/1|m1/"},
		Kind:  "machine.command",
		Name:  "rm",
	}
	first, err := source.ListByObject(ctx, obj)
	require.NoError(t, err)
	require.Len(t, first, 1)
	first[0].Pattern = "mutated"
	first[0].Subjects = append(first[0].Subjects, entity.Subject{Type: entity.SubjectRole, Id: 9})

	second, err := source.ListByObject(ctx, obj)
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.Equal(t, "rm", second[0].Pattern, "调用方修改返回值不得污染缓存")
	require.NotContains(t, second[0].Subjects, entity.Subject{Type: entity.SubjectRole, Id: 9})
}

// TestPolicySourceDoesNotCacheStaleSnapshotAfterInvalidate 回源期间发生写入失效时，
// 本次读到的旧快照不得写回缓存（否则写入后最长一个 TTL 内仍按旧规则判定）。
func TestPolicySourceDoesNotCacheStaleSnapshotAfterInvalidate(t *testing.T) {
	policyApp := setupRuleApp(t)
	ctx := context.Background()
	require.NoError(t, policyApp.SaveRule(ctx, newRule("default/1|m1/")))
	head := dumpGroup(t, policyApp)[0]

	source := &policySourceImpl{policyRepo: &hookCandidatesRepo{Policy: policyApp.policyRepo}}
	policyApp.policyCache = source
	// 模拟慢查询：仓储已取到旧记录后，另一个请求完成删除并触发缓存失效
	hookRepo := source.policyRepo.(*hookCandidatesRepo)
	hookRepo.hook = func() {
		require.NoError(t, policyApp.DeleteRule(ctx, head.Id))
	}

	obj := entity.Object{
		Scope: entity.Scope{Type: consts.ResourceTypeMachine, Ref: "default/1|m1/"},
		Kind:  "machine.command",
		Name:  "rm",
	}
	stale, err := source.ListByObject(ctx, obj)
	require.NoError(t, err)
	require.Len(t, stale, 1, "本次调用返回回源时读到的旧记录")

	fresh, err := source.ListByObject(ctx, obj)
	require.NoError(t, err)
	require.Empty(t, fresh, "失效前的旧快照不得写回缓存，否则写入后仍按旧规则判定")
}
