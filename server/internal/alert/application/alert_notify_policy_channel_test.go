package application

import (
	"testing"

	"mayfly-go/internal/alert/domain/entity"
	msgentity "mayfly-go/internal/msg/domain/entity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 本文件钉住告警概览「渠道分布」的计数口径。
//
// 此前这个统计由 SQL JOIN 一张从未建过的 t_alert_notify_policy_channel 完成（渠道关系实际存
// t_alert_notify_policy.channel_ids 这个 JSON 列里），每次打开概览 MySQL 都报表不存在，
// 错误被调用方吞掉，界面只剩一个空白区块。改回内存聚合后，「怎么算」就成了新的易错点：
// 同一条策略重复声明同一渠道、渠道重名、渠道已被删除，这三种形态在界面上都只是一个数字，
// 写错不会报错，只会让概览上的数字悄悄不符事实

// distChannel 造一条渠道：分布只用到 id 与名称
func distChannel(id uint64, name string) *msgentity.MsgChannel {
	c := &msgentity.MsgChannel{Name: name}
	c.Id = id
	return c
}

// TestChannelDistributionCountsPolicyOnce 同一条策略里重复填了同一个渠道，只算「一个策略覆盖该渠道」。
// 这条策略对渠道 4 的覆盖度并不比只填一次的策略更高，重复计数会虚增分布
func TestChannelDistributionCountsPolicyOnce(t *testing.T) {
	dist := channelDistribution(
		[]*entity.AlertNotifyPolicy{notifyPolicy(1, "", 4, 4, 1)},
		[]*msgentity.MsgChannel{distChannel(4, "本地钉钉验证"), distChannel(1, "test-企微")},
	)

	assert.Equal(t, map[string]int64{"本地钉钉验证": 1, "test-企微": 1}, dist)
}

// TestChannelDistributionAccumulatesAcrossPolicies 多条启用策略指向同一渠道时累加；
// 不同渠道实例重名时按名称合并——前端契约是 map[渠道名]数量，拆开两个键会凭空多出条目
func TestChannelDistributionAccumulatesAcrossPolicies(t *testing.T) {
	dist := channelDistribution(
		[]*entity.AlertNotifyPolicy{
			notifyPolicy(1, "", 4),
			notifyPolicy(2, "", 4),
			notifyPolicy(3, "", 7),
		},
		[]*msgentity.MsgChannel{distChannel(4, "test-企微"), distChannel(7, "test-企微")},
	)

	assert.Equal(t, map[string]int64{"test-企微": 3}, dist, "渠道 4 被 2 条策略引用、渠道 7 被 1 条引用，同名合并")
}

// TestChannelDistributionSkipsDeletedChannel 渠道被删除后加载不出来，就不该出现在分布里：
// 策略里残留的 id 只是历史配置，把它按空名或 id 计入会让总数对不上
func TestChannelDistributionSkipsDeletedChannel(t *testing.T) {
	dist := channelDistribution(
		[]*entity.AlertNotifyPolicy{notifyPolicy(1, "", 4, 9)},
		[]*msgentity.MsgChannel{distChannel(4, "本地钉钉验证")},
	)

	assert.Equal(t, map[string]int64{"本地钉钉验证": 1}, dist)
}

// TestChannelDistributionEmptyIsNotNull 没有启用策略时必须返回空 map：
// 概览与前端都以「channelDistribution 存在但为空」渲染空态，返回 nil 会让 JSON 序列化成 null
func TestChannelDistributionEmptyIsNotNull(t *testing.T) {
	dist := channelDistribution(nil, nil)

	require.NotNil(t, dist)
	assert.Empty(t, dist)
}

// TestCollectChannelIdsDedupes 渠道 id 汇总必须去重，否则会把重复 id 传给 IN 查询
func TestCollectChannelIdsDedupes(t *testing.T) {
	ids := collectChannelIds([]*entity.AlertNotifyPolicy{
		notifyPolicy(1, "", 4, 4, 1),
		notifyPolicy(2, "", 1),
	})

	assert.ElementsMatch(t, []uint64{4, 1}, ids)
}

// TestChannelDistributionCountsSameNamedChannelOnce 同一条策略引用两个同名渠道只计一次：
// 口径是「渠道名 → 引用它的启用策略数」，一条策略对该渠道名的覆盖度不因配了两个同名
// 实例而翻倍（渠道名无唯一约束，重名真实存在）；不同策略仍各自计数
func TestChannelDistributionCountsSameNamedChannelOnce(t *testing.T) {
	dist := channelDistribution(
		[]*entity.AlertNotifyPolicy{
			notifyPolicy(1, "", 4, 7), // 一条策略同时引用两个同名渠道
			notifyPolicy(2, "", 4),
		},
		[]*msgentity.MsgChannel{distChannel(4, "test-企微"), distChannel(7, "test-企微")},
	)

	assert.Equal(t, map[string]int64{"test-企微": 2}, dist)
}
