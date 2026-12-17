package application

import (
	"context"
	"testing"

	"mayfly-go/pkg/rediscli"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type countingPolicyCache struct {
	invalidated int
}

func (c *countingPolicyCache) Invalidate() {
	c.invalidated++
}

type recordingPolicyInvalidator struct {
	calls int
}

func (r *recordingPolicyInvalidator) PublishInvalidation(context.Context) {
	r.calls++
}

// TestConsumePolicyInvalidationFiltersSelf 订阅消费：忽略自己发出的消息与空消息，
// 其他实例的消息触发本机缓存失效。
func TestConsumePolicyInvalidationFiltersSelf(t *testing.T) {
	const selfID = "instance-a"
	messages := make(chan *redis.Message, 5)
	messages <- &redis.Message{Payload: "instance-b"}
	messages <- &redis.Message{Payload: selfID}
	messages <- nil
	messages <- &redis.Message{Payload: ""}
	messages <- &redis.Message{Payload: "instance-c"}
	close(messages)

	cache := &countingPolicyCache{}
	consumePolicyInvalidation(messages, cache, selfID)
	require.Equal(t, 3, cache.invalidated, "其他实例/空负载消息应失效，自身实例消息应忽略")
}

// TestPolicyAppInvalidateBroadcasts 配置面写成功后的失效：本机立即 Invalidate，
// 同时广播跨实例失效；广播器未注入（单测/旧装配）时只失效本机。
func TestPolicyAppInvalidateBroadcasts(t *testing.T) {
	cache := &countingPolicyCache{}
	publisher := &recordingPolicyInvalidator{}
	app := &policyAppImpl{policyCache: cache, policyInvalidator: publisher}

	app.invalidateCache(context.Background())
	require.Equal(t, 1, cache.invalidated, "写成功必须立即失效本机缓存")
	require.Equal(t, 1, publisher.calls, "写成功必须广播跨实例失效")

	// 未注入广播器：只失效本机，不 panic
	app = &policyAppImpl{policyCache: cache}
	app.invalidateCache(context.Background())
	require.Equal(t, 2, cache.invalidated)
}

// TestPolicyCacheSyncWithoutRedisIsNoop 未配置 Redis 时订阅/发布均为空操作：
// 不影响启动，也不让配置面写入因缺少 Redis 失败（退回 TTL 生效）。
func TestPolicyCacheSyncWithoutRedisIsNoop(t *testing.T) {
	prev := rediscli.GetCli()
	rediscli.SetCli(nil)
	t.Cleanup(func() { rediscli.SetCli(prev) })

	sync := &policyCacheSync{}
	require.NotPanics(t, func() {
		sync.Start()
		sync.PublishInvalidation(context.Background())
	})
}
