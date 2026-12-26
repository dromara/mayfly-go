package application

// 批量判定入口的性能回归：只看硬约束——对象级判定的放大面是「向库发了几次候选查询」，
// 它必须与对象数无关、只与不同作用域数成正比。内存耗时随机器波动，仅记录不断言；
// 真正有牙的护栏是这里的查询次数字断言。
//
// 生产形态说明：一次 SQL 执行只涉及一个库作用域，Candidate 查询经 10s TTL 缓存后
// 摊薄到语句级；DeniedNames/RowFilters 是对单个作用域做的集合判定。因此这里锁定的
// 不变量是：同作用域批量 = 1 次查询（冷）/ 0 次（热）；N 个作用域 = N 次，绝不 N×M。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/repository"
	"mayfly-go/internal/access/infra/persistence"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/ioc"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// countingRepo 包一层仓储，统计候选查询次数（放大面只看这个）。
type countingRepo struct {
	repository.Policy
	mu       sync.Mutex
	calls    int
	rowsRead int
}

func (c *countingRepo) ListCandidates(ctx context.Context, scopeType int8, kind string, refs []string) ([]*entity.PolicyRecord, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	rows, err := c.Policy.ListCandidates(ctx, scopeType, kind, refs)
	c.mu.Lock()
	c.rowsRead += len(rows)
	c.mu.Unlock()
	return rows, err
}

func (c *countingRepo) reset() (calls, rows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	calls, rows = c.calls, c.rowsRead
	c.calls, c.rowsRead = 0, 0
	return calls, rows
}

// registerPerfKinds 测试专用种类声明（perf.* 前缀，避免与生产 db.* 声明漂移冲突）。
func registerPerfKinds() {
	entity.EnsureKind(&entity.ObjectKind{
		Key:           "perf.table",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchGlob,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
	})
	entity.EnsureKind(&entity.ObjectKind{
		Key:           "perf.column",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchGlob,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
		QualifierSep:  ".",
	})
	entity.EnsureKind(&entity.ObjectKind{
		Key:           "perf.row",
		Parent:        []int8{consts.ResourceTypeDbName},
		Actions:       []entity.Action{entity.ActionAccess},
		DefaultEffect: entity.DefaultDefer,
		Matcher:       entity.MatchGlob,
		Normalize:     strings.ToLower,
		NormalizeKey:  "lower",
		FilterMode:    entity.FilterRequired,
	})
}

// setupPerfApp 打开 sqlite 内存库并灌入 policies 条混合策略（表/列/行三类，挂在 10 个库路径上）。
func setupPerfApp(t testing.TB, policies int) (*accessAppImpl, *countingRepo) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger:               logger.Default.LogMode(logger.Silent),
		NamingStrategy:       gormx.MetaNamingStrategy(),
		DisableAutomaticPing: true,
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	require.NoError(t, db.AutoMigrate(&entity.PolicyRecord{}))
	prev := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = prev })

	registerPerfKinds()
	registerAccessPolicyRepoOnce.Do(persistence.InitIoc)
	repo := &countingRepo{Policy: ioc.Get[repository.Policy]()}

	ctx := context.Background()
	for i := 0; i < policies; i++ {
		record := &entity.PolicyRecord{
			ScopeType:   consts.ResourceTypeDbName,
			ScopeRef:    fmt.Sprintf("default/1|tag/2|inst/22|db%d/", i%10),
			ScopeGroup:  fmt.Sprintf("g%d", i),
			ScopeHead:   1,
			ObjectKind:  "perf.table",
			Pattern:     entity.PatternFields{entity.PatternValueKey: fmt.Sprintf("t_%d*", i)},
			Matcher:     entity.MatchGlob,
			SubjectType: string(entity.SubjectAll),
			Actions:     []entity.Action{entity.ActionAccess},
			Effect:      entity.EffectDeny,
		}
		switch i % 4 {
		case 1:
			record.ObjectKind = "perf.column"
			record.Pattern = entity.PatternFields{entity.PatternValueKey: fmt.Sprintf("t_%d.c*", i)}
		case 2:
			record.ObjectKind = "perf.row"
			record.Pattern = entity.PatternFields{entity.PatternValueKey: fmt.Sprintf("t_%d", i)}
			record.Filter, record.Effect = "tenant_id = 1", entity.EffectAllow
		}
		require.NoError(t, repo.Insert(ctx, record))
	}
	src := &policySourceImpl{policyRepo: repo}
	return &accessAppImpl{scopeChecker: &fakeScopeChecker{}, policySource: src}, repo
}

func perfScope(dbIdx int) entity.Scope {
	return entity.Scope{Type: int8(consts.ResourceTypeDbName), Ref: fmt.Sprintf("default/1|tag/2|inst/22|db%d/", dbIdx)}
}

func perfTables(scope entity.Scope, n int) []entity.Object {
	objs := make([]entity.Object, 0, n)
	for i := 0; i < n; i++ {
		objs = append(objs, entity.Object{Scope: scope, Kind: "perf.table", Name: fmt.Sprintf("t_%d", i), Action: entity.ActionAccess})
	}
	return objs
}

// TestPerfBatchQueriesScaleWithScopesOnly 批量判定的库查询 = 作用域数，与对象数无关。
// 这条不变式一断（哪怕只多出 N 次），数据面每条语句都会变成一次全量扫描。
func TestPerfBatchQueriesScaleWithScopesOnly(t *testing.T) {
	app, repo := setupPerfApp(t, 200)
	ctx := loginCtx(7)
	scope := perfScope(3)
	objs := perfTables(scope, 500)

	// 预热：首查落缓存
	app.DecideAll(ctx, objs)
	repo.reset()

	// 热：同作用域 500 对象 → 0 次查询（候选集经 TTL 缓存/会话复用）
	start := time.Now()
	app.DecideAll(ctx, objs)
	warm := time.Since(start)
	calls, _ := repo.reset()
	require.Equal(t, 0, calls, "同作用域热路径不得再查库")
	t.Logf("DecideAll 500 对象同作用域 热: %v, 库查询=%d", warm, calls)

	// 冷（每次失效）：同作用域 500 对象 → 恰好 1 次查询
	src := app.policySource.(*policySourceImpl)
	src.Invalidate()
	start = time.Now()
	app.DecideAll(ctx, objs)
	cold := time.Since(start)
	calls, _ = repo.reset()
	require.Equal(t, 1, calls, "同作用域冷路径只能有 1 次查询（与对象数无关）")
	t.Logf("DecideAll 500 对象同作用域 冷: %v, 库查询=%d", cold, calls)

	// 冷 + 10 个作用域混批：exactly 10 次查询（不是 500 次）
	mixed := make([]entity.Object, 0, 500)
	for i := 0; i < 500; i++ {
		mixed = append(mixed, entity.Object{Scope: perfScope(i % 10), Kind: "perf.table", Name: fmt.Sprintf("t_%d", i), Action: entity.ActionAccess})
	}
	src.Invalidate()
	start = time.Now()
	app.DecideAll(ctx, mixed)
	mixedCold := time.Since(start)
	calls, _ = repo.reset()
	require.Equal(t, 10, calls, "跨作用域混批的查询次数必须等于作用域数")
	t.Logf("DecideAll 500 对象 × 10 作用域 冷: %v, 库查询=%d", mixedCold, calls)
}

// TestPerfCollectionQueriesStaySingleScope DeniedNames/RowFilters 是单作用域集合判定，
// 无论多少列/表都只能查一次库（会话内复用候选集）。
func TestPerfCollectionQueriesStaySingleScope(t *testing.T) {
	app, repo := setupPerfApp(t, 200)
	ctx := loginCtx(7)
	scope := perfScope(3)

	cols := make([]string, 0, 500)
	tables := make([]string, 0, 5)
	for i := 0; i < 500; i++ {
		cols = append(cols, fmt.Sprintf("c%d", i))
	}
	for i := 0; i < 5; i++ {
		tables = append(tables, fmt.Sprintf("t_%d", i))
	}

	app.policySource.(*policySourceImpl).Invalidate()
	repo.reset()
	start := time.Now()
	_, err := app.DeniedNames(ctx, scope, "perf.column", entity.ActionAccess, tables, cols)
	require.NoError(t, err)
	denied := time.Since(start)
	require.LessOrEqual(t, repoCallCount(repo), 1, "DeniedNames 单作用域最多 1 次候选查询")
	t.Logf("DeniedNames 500 列 × 5 表: %v", denied)

	tableKeys := make([]string, 0, 500)
	for i := 0; i < 500; i++ {
		tableKeys = append(tableKeys, fmt.Sprintf("t_%d", i))
	}
	app.policySource.(*policySourceImpl).Invalidate()
	repo.reset()
	start = time.Now()
	_, err = app.RowFilters(ctx, scope, "perf.row", entity.ActionAccess, tableKeys)
	require.NoError(t, err)
	rowFilters := time.Since(start)
	require.LessOrEqual(t, repoCallCount(repo), 1, "RowFilters 单作用域最多 1 次候选查询")
	t.Logf("RowFilters 500 表: %v", rowFilters)
}

// repoCallCount 读当前累计查询次数（不下发 reset）。
func repoCallCount(c *countingRepo) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}
