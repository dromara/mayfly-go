package kfm

import (
	"context"
	"fmt"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

var (
	poolGroup = pool.NewPoolGroup[*KafkaConn]()

	// consumerGroup 客户端缓存，key: kafka:<code>:<fingerprint>:group:<group>
	consumerGroupClients = make(map[string]*consumerGroupClientEntry)
	cgClientMu           sync.RWMutex
	cgClientCleanupDelay = 5 * time.Minute // 空闲 5 分钟后清除
)

// consumerGroupClientEntry 记录客户端及其最近使用时间：清理必须按空闲时长判定，
// 不能在创建满 5 分钟后无条件关掉仍在轮询的客户端
type consumerGroupClientEntry struct {
	client   *kgo.Client
	lastUsed atomic.Int64
	stop     chan struct{}
}

// GetKafkaConn 从缓存中获取 kafka 连接信息，若缓存中不存在则会使用回调函数获取 kafkaInfo 进行连接并缓存。
//
// 连接池按 (资源 code, 连接配置指纹) 组键：改名/改备注/改自定义属性不换指纹、不重建连接；
// 连接字段或凭证变化时指纹变化，新请求不会命中旧池，旧池由监听器按前缀回收。
func GetKafkaConn(ctx context.Context, code, fingerprint string, getKafkaInfo func() (*KafkaInfo, error)) (*KafkaConn, error) {
	cachePool, err := poolGroup.GetCachePool(connPoolKey(code, fingerprint), func(context.Context) (*KafkaConn, error) {
		// 若缓存中不存在，则从回调函数中获取 KafkaInfo
		mi, err := getKafkaInfo()
		if err != nil {
			return nil, err
		}

		// 连接 kafka
		return mi.Conn()
	})

	if err != nil {
		return nil, err
	}
	// 从连接池中获取一个可用的连接
	return cachePool.Get(ctx)
}

// 获取或创建带 group 的消费者客户端（带缓存）
func GetOrCreateConsumerGroupClient(ctx context.Context, code, group string, info *KafkaInfo, consumeOpts []kgo.Opt) (*kgo.Client, error) {
	cacheKey := getConsumerGroupCacheKey(code, info.Fingerprint, group)

	cgClientMu.RLock()
	if entry, exists := consumerGroupClients[cacheKey]; exists {
		entry.lastUsed.Store(time.Now().UnixNano())
		cl := entry.client
		cgClientMu.RUnlock()
		return cl, nil
	}
	cgClientMu.RUnlock()

	// 构建基础配置与客户端放在锁外：隧道获取可能涉及网络/元数据查询，不能持全局缓存锁做 IO
	opts, err := info.BuildBaseOpts(ctx)
	if err != nil {
		return nil, err
	}
	opts = append(opts, kgo.ConsumerGroup(group))
	opts = append(opts, consumeOpts...)

	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}

	cgClientMu.Lock()
	if entry, exists := consumerGroupClients[cacheKey]; exists {
		entry.lastUsed.Store(time.Now().UnixNano())
		existing := entry.client
		cgClientMu.Unlock()
		// 并发首用落败的一条：当场关闭自建客户端
		closeConsumerGroupClient(cacheKey, cl)
		return existing, nil
	}

	// 缓存客户端
	entry := &consumerGroupClientEntry{client: cl, stop: make(chan struct{})}
	entry.lastUsed.Store(time.Now().UnixNano())
	consumerGroupClients[cacheKey] = entry
	cgClientMu.Unlock()

	// 设置定时清理（仅空闲超时后回收）
	gox.Go(func() { scheduleConsumerGroupCleanup(cacheKey, entry) })

	logx.Debugf("create consumer group client: %s", cacheKey)
	return cl, nil
}

// 安排消费者组客户端清理：按最近使用时间空闲满 cgClientCleanupDelay 才回收
func scheduleConsumerGroupCleanup(cacheKey string, entry *consumerGroupClientEntry) {
	for {
		idle := time.Since(time.Unix(0, entry.lastUsed.Load()))
		wait := cgClientCleanupDelay - idle
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
				continue
			case <-entry.stop:
				timer.Stop()
				return
			}
		}

		cgClientMu.Lock()
		cur, exists := consumerGroupClients[cacheKey]
		if !exists || cur != entry {
			cgClientMu.Unlock()
			return
		}
		// 加锁后复核空闲时长：持锁前读者可能刚通过 RLock 拿到该客户端并刷新了 lastUsed，
		// 不复查会把正在使用的客户端关掉
		if time.Since(time.Unix(0, entry.lastUsed.Load())) < cgClientCleanupDelay {
			cgClientMu.Unlock()
			continue
		}
		delete(consumerGroupClients, cacheKey)
		cgClientMu.Unlock()

		closeConsumerGroupClient(cacheKey, entry.client)
		logx.Debugf("cleanup idle consumer group client: %s", cacheKey)
		return
	}
}

// closeConsumerGroupClient 关闭消费者客户端：关闭可能等待在途请求，必须带预算
func closeConsumerGroupClient(cacheKey string, cl *kgo.Client) {
	if cl == nil {
		return
	}
	if err := pool.BoundedClose(func() error { cl.Close(); return nil }); err != nil {
		logx.Errorf("close consumer group client [%s] failed: %v", cacheKey, err)
	}
}

// 生成消费者组缓存 key：kafka:<code>:<fingerprint>:group:<group>
func getConsumerGroupCacheKey(code, fingerprint, group string) string {
	return fmt.Sprintf("%s:group:%s", connPoolKey(code, fingerprint), group)
}

// CloseResourceConns 回收该资源的全部连接池与消费者组客户端（含旧指纹池），返回关闭的连接池数量。
//
// 改配置后旧指纹对应的池与消费者客户端已无法从新快照推出，按资源 code 前缀一次性回收。
func CloseResourceConns(code string) int {
	if code == "" {
		return 0
	}
	prefix := "kafka:" + code + ":"
	closed := poolGroup.CloseByPrefix(prefix)

	type closingEntry struct {
		key   string
		entry *consumerGroupClientEntry
	}
	var closing []closingEntry
	cgClientMu.Lock()
	for key, entry := range consumerGroupClients {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		delete(consumerGroupClients, key)
		close(entry.stop)
		closing = append(closing, closingEntry{key: key, entry: entry})
	}
	cgClientMu.Unlock()

	for _, item := range closing {
		closeConsumerGroupClient(item.key, item.entry.client)
	}
	return closed
}
