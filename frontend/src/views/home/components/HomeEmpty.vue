<template>
    <div class="home-empty" :class="{ 'home-empty--compact': variant === 'compact' }">
        <span class="home-empty__icon" :class="`home-empty__icon--${tone}`">
            <SvgIcon :name="icon" :size="variant === 'compact' ? 14 : 20" />
        </span>
        <div class="home-empty__body">
            <div class="home-empty__title">{{ title }}</div>
            <div v-if="desc" class="home-empty__desc">{{ desc }}</div>
        </div>
        <div v-if="$slots.actions" class="home-empty__actions">
            <slot name="actions" />
        </div>
    </div>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';

/**
 * 面板空状态：统一的图标底座 + 标题 + 说明，避免各面板各写一套留白。
 * compact 变体把空态收成单行（待办/告警/最近操作为 0 时不再用大留白占首屏）
 */
withDefaults(
    defineProps<{
        icon: string;
        title: string;
        desc?: string;
        tone?: 'success' | 'primary';
        variant?: 'default' | 'compact';
    }>(),
    {
        desc: '',
        tone: 'success',
        variant: 'default',
    }
);
</script>

<style scoped>
.home-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 36px 20px;
  text-align: center;
}

.home-empty__icon {
  --empty-tone: var(--el-color-success);
  display: flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  margin-bottom: 8px;
  border-radius: 14px;
  color: var(--empty-tone);
  background: color-mix(in srgb, var(--empty-tone) 12%, transparent);
}
.home-empty__icon--primary {
  --empty-tone: var(--el-color-primary);
}

.home-empty__body {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.home-empty__title {
  font-size: var(--font-size-sm);
  font-weight: 600;
  color: var(--el-text-color-regular);
}

.home-empty__desc {
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
}

.home-empty__actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
}

/* 紧凑态：左对齐单行，高度从大留白收成一行 */
.home-empty--compact {
  flex-direction: row;
  justify-content: flex-start;
  gap: 10px;
  padding: 14px 18px;
  text-align: left;
}

.home-empty--compact .home-empty__icon {
  width: 28px;
  height: 28px;
  margin-bottom: 0;
  border-radius: 8px;
}

.home-empty--compact .home-empty__body {
  align-items: flex-start;
  gap: 2px;
}

.home-empty--compact .home-empty__actions {
  margin-top: 0;
  margin-left: auto;
}
</style>
