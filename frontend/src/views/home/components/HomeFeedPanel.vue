<template>
    <!-- 外层容器承受 container-type，供内部列表按面板自身宽度自适应列数（不能拿整页容器宽度判） -->
    <div class="feed-panel">
        <SectionCard :title="title" :icon="icon" :count="count">
            <template v-if="viewable" #actions>
                <el-link type="primary" underline="never" class="feed-panel__link" @click="$emit('view-all')">
                    {{ $t('home.viewAll') }}
                    <SvgIcon name="ArrowRight" :size="12" />
                </el-link>
            </template>

            <div v-if="loading" class="feed-skeleton" aria-hidden="true">
                <span v-for="row of skeletonRows" :key="row" class="feed-skeleton__row"></span>
            </div>

            <div v-else-if="failed" class="feed-failed">
                <span>{{ $t('home.loadFailed') }}</span>
                <el-link type="primary" underline="never" @click="$emit('retry')">{{ $t('home.retry') }}</el-link>
            </div>

            <div v-else-if="hasItems" class="feed-list">
                <slot />
            </div>

            <slot v-else name="empty" />
        </SectionCard>
    </div>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import SectionCard from '@/components/section-card/SectionCard.vue';

/**
 * 首页信息流面板外壳：标题卡 + 「查看全部」入口 + 骨架屏 / 加载失败 / 列表 / 空态四态。
 * 待办、告警、最近操作三个面板共用同一套状态切换与占位样式，避免各写一份骨架与失败态
 */
withDefaults(
    defineProps<{
        title: string;
        icon?: string;
        count?: number | null;
        loading?: boolean;
        failed?: boolean;
        skeletonRows?: number;
        /** 是否有条目：有则渲染默认插槽（列表项），无则渲染 empty 插槽 */
        hasItems?: boolean;
        /** 是否提供右上角「查看全部」跳转入口 */
        viewable?: boolean;
    }>(),
    {
        icon: '',
        count: null,
        loading: false,
        failed: false,
        skeletonRows: 4,
        hasItems: false,
        viewable: false,
    }
);

defineEmits<{
    (e: 'view-all'): void;
    (e: 'retry'): void;
}>();
</script>

<style scoped>
.feed-panel {
  height: 100%;
  container-type: inline-size;
}

.feed-panel__link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  font-size: var(--font-size-xs);
}

.feed-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px;
}
/* 单独占满整行时（如账号没有待办/没有资源概览，某一列只有告警），单列会把每行拉成超宽长条；
   面板自身够宽就改双列，与最近操作面板的宽屏口径一致 */
@container (min-width: 1100px) {
  .feed-list {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 2px 16px;
  }
}

.feed-skeleton {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px 18px;
}

.feed-skeleton__row {
  height: 14px;
  border-radius: 6px;
  background: var(--el-fill-color);
  animation: feed-pulse 1.2s var(--ease-pulse) infinite;
}
.feed-skeleton__row:nth-child(2n) {
  width: 72%;
}
.feed-skeleton__row:nth-child(3n) {
  width: 86%;
}

.feed-failed {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 36px 20px;
  font-size: var(--font-size-xs);
  color: var(--el-text-color-secondary);
}

@keyframes feed-pulse {
  0%, 100% {
    opacity: 0.45;
  }
  50% {
    opacity: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .feed-skeleton__row {
    animation: none;
  }
}
</style>
