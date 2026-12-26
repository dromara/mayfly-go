package application

import (
	"context"
	"time"

	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/rediscli"
	"mayfly-go/pkg/utils/stringx"

	"github.com/redis/go-redis/v9"
)

const (
	// policyInvalidationChannel 跨实例策略缓存失效广播频道。
	// 频道名带模块前缀：Redis 常与其他缓存共用同一库，避免与其他系统频道相撞。
	policyInvalidationChannel = "mayfly:access:policy:invalidate"
	// policyInvalidationPublishTimeout 发布超时：配置写路径不等待，异步发布也不无限堆积。
	policyInvalidationPublishTimeout = 500 * time.Millisecond
	// policyInvalidationSubscribeTimeout 订阅确认超时：拿不到确认就退回 TTL 生效，不卡启动。
	policyInvalidationSubscribeTimeout = 5 * time.Second
	// policyInvalidationReconnectDelay 订阅失败/断开后的重连间隔。
	policyInvalidationReconnectDelay = 3 * time.Second
)

// policyInstanceID 本进程实例标识：广播携带它，订阅方忽略自己发出的消息，避免本机重复失效。
var policyInstanceID = stringx.RandLower(16)

// PolicyInvalidationPublisher 配置面写成功后广播策略缓存失效。
//
// 未配置 Redis 或发布失败时降级为 TTL 生效，不得阻断写操作本身；
// 本机缓存仍由 PolicyCache.Invalidate 立即失效。
type PolicyInvalidationPublisher interface {
	PublishInvalidation(ctx context.Context)
}

// PolicyCacheSync 多实例策略缓存失效同步：
//   - PublishInvalidation 本机写成功后发布失效事件；
//   - Start 订阅其他实例的失效事件并在本地触发 Invalidate。
//
// 未配置 Redis 时两者均为空操作（单实例由本机 Invalidate 立即生效，多实例退回 TTL）。
// 数据面与配置面只依赖 PolicySource/PolicyCache 接口，本组件不侵入判定链。
type PolicyCacheSync interface {
	PolicyInvalidationPublisher
	Start()
}

type policyCacheSync struct {
	policyCache PolicyCache `inject:"T"`
}

var _ PolicyCacheSync = (*policyCacheSync)(nil)

// Start 订阅失效广播并持续消费：订阅失败或连接断开后定时重连，断线期间其他实例最迟按 TTL 生效。
func (s *policyCacheSync) Start() {
	if s == nil || s.policyCache == nil {
		return
	}
	for s.subscribeOnce() {
		time.Sleep(policyInvalidationReconnectDelay)
	}
}

// subscribeOnce 建立一次订阅并消费至通道关闭或订阅失败：返回 true 表示可重连，
// 返回 false 表示 Redis 客户端已不可用（退出订阅循环）。
func (s *policyCacheSync) subscribeOnce() bool {
	client := rediscli.GetCli()
	if client == nil {
		return false
	}
	pubsub := client.Subscribe(context.Background(), policyInvalidationChannel)
	subCtx, cancel := context.WithTimeout(context.Background(), policyInvalidationSubscribeTimeout)
	_, err := pubsub.Receive(subCtx)
	cancel()
	if err != nil {
		logx.Warnf("[access] subscribe policy cache invalidation failed, retry in %s: %s", policyInvalidationReconnectDelay, err.Error())
		_ = pubsub.Close()
		return true
	}
	logx.Infof("[access] policy cache invalidation sync subscribed [%s]", policyInvalidationChannel)
	consumePolicyInvalidation(pubsub.Channel(), s.policyCache, policyInstanceID)
	_ = pubsub.Close()
	logx.Warnf("[access] policy cache invalidation subscription closed, reconnecting in %s", policyInvalidationReconnectDelay)
	return true
}

// PublishInvalidation 异步广播缓存失效：配置写路径不等待 Redis 往返；
// 未配置 Redis 直接跳过，发布失败只记日志（本地已失效，其他实例最迟 TTL 生效）。
func (s *policyCacheSync) PublishInvalidation(_ context.Context) {
	if s == nil {
		return
	}
	client := rediscli.GetCli()
	if client == nil {
		return
	}
	gox.Go(func() {
		pctx, cancel := context.WithTimeout(context.Background(), policyInvalidationPublishTimeout)
		defer cancel()
		if err := client.Publish(pctx, policyInvalidationChannel, policyInstanceID).Err(); err != nil {
			logx.Warnf("[access] publish policy cache invalidation failed, other instances will expire by TTL: %s", err.Error())
		}
	})
}

// consumePolicyInvalidation 消费订阅消息：忽略自身实例与空消息，其余触发本地失效。
// 抽成独立函数便于单测覆盖消息过滤与失效行为（无需真实 Redis）。
func consumePolicyInvalidation(messages <-chan *redis.Message, cache PolicyCache, selfID string) {
	if cache == nil {
		return
	}
	for msg := range messages {
		if msg == nil || (selfID != "" && msg.Payload == selfID) {
			continue
		}
		cache.Invalidate()
	}
}

// StartPolicyCacheSync 启动策略缓存失效订阅（由 access/init 在启动期调用）。
func StartPolicyCacheSync() {
	ioc.Get[PolicyCacheSync]().Start()
}
