<template>
    <button type="button" class="feed-item" :class="{ 'is-static': !clickable }" @click="onActivate">
        <span v-if="leading === 'bar'" class="feed-item__bar" :class="tone ? `is-${tone}` : ''"></span>
        <span v-else class="feed-item__dot"></span>
        <span class="feed-item__body">
            <span class="feed-item__head">
                <span class="feed-item__title"><slot name="title" /></span>
                <slot name="badge" />
            </span>
            <span class="feed-item__meta"><slot name="meta" /></span>
        </span>
        <span class="feed-item__side">
            <span class="feed-item__time">{{ time }}</span>
            <slot name="action">
                <span class="feed-item__action">
                    {{ $t('home.viewAction') }}
                    <SvgIcon name="ArrowRight" :size="12" />
                </span>
            </slot>
        </span>
    </button>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';

/**
 * 首页信息流行：左侧标记（告警优先级竖条 / 待办圆点）+ 标题与副信息 + 右侧时间与动作。
 * 无菜单权限时整行不可点（is-static），也不给 hover 反馈
 */
const props = withDefaults(
    defineProps<{
        /** 行首标记形态：bar = 优先级竖条，dot = 待办圆点 */
        leading?: 'bar' | 'dot';
        /** 竖条色阶（danger / warning / info / success） */
        tone?: string;
        time?: string;
        clickable?: boolean;
    }>(),
    {
        leading: 'dot',
        tone: '',
        time: '',
        clickable: true,
    }
);

const emit = defineEmits<{
    (e: 'activate'): void;
}>();

const onActivate = () => {
    if (props.clickable) {
        emit('activate');
    }
};
</script>

<style scoped>
.feed-item {
  display: flex;
  align-items: center;
  gap: 10px;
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
.feed-item:hover {
  background: var(--el-fill-color-light);
}
.feed-item.is-static {
  cursor: default;
}
.feed-item.is-static:hover {
  background: transparent;
}
.feed-item:focus-visible {
  outline: 2px solid var(--el-color-primary);
  outline-offset: -2px;
}

.feed-item__bar {
  --bar-tone: var(--el-color-danger);
  flex-shrink: 0;
  width: 3px;
  height: 28px;
  border-radius: 3px;
  background: var(--bar-tone);
}
.feed-item__bar.is-warning {
  --bar-tone: var(--el-color-warning);
}
.feed-item__bar.is-info {
  --bar-tone: var(--el-color-info);
}
.feed-item__bar.is-success {
  --bar-tone: var(--el-color-success);
}

.feed-item__dot {
  flex-shrink: 0;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--el-color-warning);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--el-color-warning) 16%, transparent);
}

.feed-item__body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  flex: 1;
  min-width: 0;
}

.feed-item__head {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.feed-item__title {
  font-size: var(--font-size-sm);
  font-weight: 500;
  color: var(--el-text-color-primary);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.feed-item__meta {
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

:slotted(.feed-item__sep) {
  margin: 0 4px;
}

.feed-item__side {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-shrink: 0;
}

.feed-item__time {
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
  font-variant-numeric: tabular-nums;
}

.feed-item__action {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding-left: 2px;
  font-size: var(--font-size-xs);
  font-weight: 500;
  color: var(--el-color-primary);
}
</style>
