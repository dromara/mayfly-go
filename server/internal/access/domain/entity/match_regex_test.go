package entity

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// 正则匹配器是命令管控等「对象名是自由文本」种类的安全边界：
// 匹配语义必须与旧命令过滤规则一致（部分匹配），且非法模式不能让引擎崩溃。
func TestRegexMatcher(t *testing.T) {
	require.True(t, Match(MatchRegex, `rm\s+-rf`, "rm -rf /tmp"))
	require.True(t, Match(MatchRegex, `^shutdown`, "shutdown -h now"))
	require.False(t, Match(MatchRegex, `^shutdown`, "echo shutdown"))
	require.True(t, Match(MatchRegex, `shutdown`, "echo shutdown"), "未加锚点时按部分匹配")
	// 坏模式不允许当成「全部命中」：那会让一条写坏的 allow 策略变成万能放行
	require.False(t, Match(MatchRegex, `([unclosed`, "anything"))
	// 同名模式命中多次走编译缓存，结果一致
	require.True(t, Match(MatchRegex, `^ls$`, "ls"))
	require.True(t, Match(MatchRegex, `^ls$`, "ls"))
}

func TestValidateRegexPattern(t *testing.T) {
	require.NoError(t, ValidateRegexPattern(`rm\s+-rf`))
	require.Error(t, ValidateRegexPattern(`([unclosed`))
}

// 保存自检必须拦住编不动的正则：存进去一条编不动的模式等于让这条策略在判定链上
// 静默不命中（保存不报错、运行期也不报错）。
func TestPolicyRecordValidateRejectsBrokenRegex(t *testing.T) {
	// 仅依赖种类声明中 matcher=regex 的分支：临时注册一个种类
	EnsureKind(&ObjectKind{
		Key:           "test.regex-kind",
		Parent:        []int8{1},
		Actions:       []Action{ActionExec},
		DefaultEffect: DefaultDefer,
		Matcher:       MatchRegex,
		FilterMode:    FilterNone,
	})

	record := func(pattern string) *PolicyRecord {
		r := &PolicyRecord{
			ScopeType:   1,
			ScopeRef:    "default/1|m/",
			ObjectKind:  "test.regex-kind",
			Pattern:     PatternFields{PatternValueKey: pattern},
			SubjectType: string(SubjectAll),
			Effect:      EffectDeny,
		}
		return r
	}
	require.NoError(t, record(`rm\s+-rf`).Validate())
	policyErr := AsPolicyError(record(`([unclosed`).Validate())
	require.NotNil(t, policyErr)
	require.Equal(t, "pattern", policyErr.Field, "拒绝必须指向模式字段，配置页才能定位")
}

// TestRegexCompileCacheStaysBoundedUnderConcurrency 缓存有上限且并发下计数不能漂移：
// 并发未命中与超限清空必须互斥，否则计数错乱会让缓存无界增长或每次未命中都触发清空。
func TestRegexCompileCacheStaysBoundedUnderConcurrency(t *testing.T) {
	regexCacheMu.Lock()
	clearRegexCompileCacheLocked()
	regexCacheMu.Unlock()
	t.Cleanup(func() {
		regexCacheMu.Lock()
		clearRegexCompileCacheLocked()
		regexCacheMu.Unlock()
	})

	const goroutines = 8
	const perGoroutine = 700 // 总数超过 maxRegexCacheEntries，必然触发清空
	var failed atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				pattern := fmt.Sprintf("^r%d_%d$", g, i)
				name := fmt.Sprintf("r%d_%d", g, i)
				if !Match(MatchRegex, pattern, name) || Match(MatchRegex, pattern, name+"x") {
					failed.Add(1)
				}
			}
		}(g)
	}
	wg.Wait()
	require.Zero(t, failed.Load(), "并发编译与清空不得影响匹配结果")

	regexCacheMu.Lock()
	size := regexCacheSize
	regexCacheMu.Unlock()
	require.Greater(t, size, 0)
	require.LessOrEqual(t, size, maxRegexCacheEntries, "缓存条数不得超过上限")
}
