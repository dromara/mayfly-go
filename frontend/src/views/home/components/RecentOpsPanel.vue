<template>
    <HomeFeedPanel
        :title="$t('home.recentOperations')"
        icon="Clock"
        :count="logs.length || null"
        :loading="loading"
        :failed="failed"
        :has-items="logs.length > 0"
        @retry="$emit('retry')"
    >
        <button
            v-for="log of logs"
            :key="log.id"
            type="button"
            class="op-item"
            :class="{ 'is-static': !linkable }"
            @click="linkable && $emit('navigate', log.codePath)"
        >
            <span class="op-item__time">{{ formatFeedTime(log.createTime) }}</span>
            <span class="op-item__path">
                <TagCodePath :path="log.codePath" />
            </span>
            <span v-if="linkable" class="op-item__action">
                {{ $t('home.openResource') }}
                <SvgIcon name="ArrowRight" :size="12" />
            </span>
        </button>

        <template #empty>
            <HomeEmpty icon="Document" variant="compact" :title="$t('home.noOpRecord')" tone="primary" />
        </template>
    </HomeFeedPanel>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import type { ResourceOpLog } from '@/views/ops/tag/types';
import { TagCodePath } from '@/views/ops/component/ui';
import { formatFeedTime } from '../utils';
import HomeEmpty from './HomeEmpty.vue';
import HomeFeedPanel from './HomeFeedPanel.vue';

withDefaults(
    defineProps<{
        logs: ResourceOpLog[];
        loading?: boolean;
        failed?: boolean;
        /** 当前账号是否有资源页菜单权限：无权限时只展示路径，不提供跳转入口 */
        linkable?: boolean;
    }>(),
    {
        loading: false,
        failed: false,
        linkable: true,
    }
);

defineEmits<{
    (e: 'navigate', codePath: string): void;
    (e: 'retry'): void;
}>();
</script>

<style scoped>
.op-item {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  padding: 9px 10px;
  font: inherit;
  text-align: left;
  border: 0;
  border-radius: 10px;
  background: transparent;
  cursor: pointer;
  transition: background-color 0.18s ease;
}
.op-item:hover {
  background: var(--el-fill-color-light);
}
.op-item.is-static {
  cursor: default;
}
.op-item.is-static:hover {
  background: transparent;
}
.op-item:focus-visible {
  outline: 2px solid var(--el-color-primary);
  outline-offset: -2px;
}

.op-item__time {
  flex-shrink: 0;
  width: 82px;
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
  font-variant-numeric: tabular-nums;
}

.op-item__path {
  flex: 1;
  min-width: 0;
  overflow: hidden;
}

.op-item__action {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
  font-size: var(--font-size-xs);
  font-weight: 500;
  color: var(--el-color-primary);
}

@container (max-width: 640px) {
  .op-item__time {
    width: 72px;
  }
}
</style>
