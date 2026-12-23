<template>
    <HomeFeedPanel
        :title="$t('home.activeAlerts')"
        icon="Bell"
        :count="total"
        :loading="loading"
        :failed="failed"
        :has-items="alerts.length > 0"
        :viewable="viewable"
        @view-all="$emit('view-all')"
        @retry="$emit('retry')"
    >
        <HomeFeedItem
            v-for="alert of alerts"
            :key="alert.id"
            leading="bar"
            :tone="getPriorityTagType(alert.priority)"
            :time="formatFeedTime(alert.lastTriggerTime)"
            :clickable="viewable"
            @activate="$emit('view-all')"
        >
            <template #title>{{ alert.ruleName }}</template>
            <template #badge>
                <span class="feed-item__priority" :class="`is-${getPriorityTagType(alert.priority)}`">
                    {{ getPriorityLabel(alert.priority) }}
                </span>
            </template>
            <template #meta>
                {{ resourceTextOf(alert) }}
                <span class="feed-item__sep">·</span>
                {{ metricTextOf(alert) }}
            </template>
        </HomeFeedItem>

        <template #empty>
            <HomeEmpty icon="CircleCheckFilled" variant="compact" :title="$t('home.noAlert')" :desc="$t('home.noAlertDesc')" />
        </template>
    </HomeFeedPanel>
</template>

<script lang="ts" setup>
import type { AlertEventVO } from '@/views/ops/alert/types';
import { formatMetricValue, getMetricLabel, getPriorityLabel, getPriorityTagType, getResourceTypeLabel } from '@/views/ops/alert/utils';
import { useI18n } from 'vue-i18n';
import { formatFeedTime } from '../utils';
import HomeEmpty from './HomeEmpty.vue';
import HomeFeedItem from './HomeFeedItem.vue';
import HomeFeedPanel from './HomeFeedPanel.vue';

withDefaults(
    defineProps<{
        alerts: AlertEventVO[];
        total: number | null;
        loading?: boolean;
        failed?: boolean;
        /** 当前账号是否有告警菜单权限：无权限时只展示数据，不提供跳转入口 */
        viewable?: boolean;
    }>(),
    {
        loading: false,
        failed: false,
        viewable: true,
    }
);

defineEmits<{
    (e: 'view-all'): void;
    (e: 'retry'): void;
}>();

const { t } = useI18n();

/** 资源名为空时回退到「类型#资源编码」（与告警事件列表同口径） */
const resourceTextOf = (alert: AlertEventVO) => {
    return alert.resourceName || `${getResourceTypeLabel(alert.resourceType)}#${alert.resourceCode}`;
};

/** status 指标的标签本身就是「在线状态」，再拼「：在线」会重复；只保留值，读作「资源 · 在线」 */
const metricTextOf = (alert: AlertEventVO) => {
    const value = formatMetricValue(alert.metric, alert.currentValue);
    if (alert.metric === 'status') {
        return value;
    }
    return t('home.metricValue', { metric: getMetricLabel(alert.metric), value });
};
</script>

<style scoped>
.feed-item__priority {
  --tag-tone: var(--el-color-danger);
  flex-shrink: 0;
  padding: 0 6px;
  font-size: var(--font-size-xs);
  font-weight: 600;
  line-height: 16px;
  border-radius: 4px;
  color: var(--tag-tone);
  background: color-mix(in srgb, var(--tag-tone) 12%, transparent);
}
.feed-item__priority.is-warning {
  --tag-tone: var(--el-color-warning);
}
.feed-item__priority.is-info {
  --tag-tone: var(--el-color-info);
}
.feed-item__priority.is-success {
  --tag-tone: var(--el-color-success);
}
</style>
