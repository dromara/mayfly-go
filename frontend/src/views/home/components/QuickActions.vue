<template>
    <div v-if="visibleActions.length" class="quick-actions">
        <button
            v-for="(action, index) of visibleActions"
            :key="action.key"
            type="button"
            class="quick-action"
            :class="[`quick-action--${action.tone}`, { 'is-wide': index === visibleActions.length - 1 && visibleActions.length % 2 === 1 }]"
            @click="$emit('navigate', action)"
        >
            <span class="quick-action__icon">
                <SvgIcon :name="action.icon" :size="16" />
            </span>
            <span class="quick-action__text">
                <span class="quick-action__title">{{ $t(action.titleKey) }}</span>
                <span class="quick-action__desc">{{ $t(action.descKey) }}</span>
            </span>
            <SvgIcon name="ArrowRight" class="quick-action__arrow" :size="12" />
        </button>
    </div>

    <HomeEmpty v-else icon="Lock" variant="compact" :title="$t('home.noQuickAction')" :desc="$t('home.noQuickActionDesc')" tone="primary" />
</template>

<script lang="ts" setup>
import { hasPerm } from '@/components/auth/auth';
import SvgIcon from '@/components/svg-icon/index.vue';
import { computed } from 'vue';
import type { QuickActionItem } from '../types';
import HomeEmpty from './HomeEmpty.vue';

defineEmits<{
    (e: 'navigate', action: QuickActionItem): void;
}>();

const createIntent = { intent: 'create' };

/**
 * 权限码与各资源列表页「新建」按钮同源（MachineList 的 perms.addMachine、
 * InstanceList 的 perms.saveInstance），保证首页入口与列表页入口同进同退：
 * 只有查询/操作资源权限的账号看不到任何创建动作
 */

const actions: QuickActionItem[] = [
    {
        key: 'newMachine',
        icon: 'Monitor',
        tone: 'primary',
        titleKey: 'home.newMachine',
        descKey: 'home.newMachineDesc',
        mode: 'dialog',
        dialog: 'machine',
        permission: 'machine:add',
    },
    {
        key: 'newDatabase',
        icon: 'Coin',
        tone: 'primary',
        titleKey: 'home.newDatabase',
        descKey: 'home.newDatabaseDesc',
        mode: 'dialog',
        dialog: 'dbInstance',
        permission: 'db:instance:save',
    },
    {
        key: 'startFlow',
        icon: 'Tickets',
        tone: 'warning',
        titleKey: 'home.startFlow',
        descKey: 'home.startFlowDesc',
        mode: 'route',
        routeName: 'ProcinstList',
        query: createIntent,
        permission: 'flow:base',
    },
    {
        key: 'ai',
        icon: 'MagicStick',
        tone: 'success',
        titleKey: 'home.goAiAssistant',
        descKey: 'home.goAiAssistantDesc',
        mode: 'route',
        routeName: 'AiAssistant',
        permission: 'ai:chat',
    },
];

/** 没有任何创建/高频动作权限时，退回最通用的导航入口 */
const fallbackAction: QuickActionItem = {
    key: 'resource',
    icon: 'Menu',
    tone: 'primary',
    titleKey: 'home.goMyResource',
    descKey: 'home.goMyResourceDesc',
    mode: 'route',
    routeName: 'ResourceOp',
    permission: 'resource:base',
};

/**
 * 动作可见性只看权限码：没有对应权限码就说明做不了这个动作，入口直接不渲染。
 * 菜单被下线导致路由缺失的异常配置由跳转前的 router.hasRoute 兜底报错，不参与显隐判据
 */
const visibleActions = computed(() => {
    const available = actions.filter((action) => hasPerm(action.permission));
    if (available.length) {
        return available;
    }
    return hasPerm(fallbackAction.permission) ? [fallbackAction] : [];
});
</script>

<style scoped>
.quick-actions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  padding: 16px 18px 18px;
}
@container (max-width: 640px) {
  .quick-actions {
    grid-template-columns: minmax(0, 1fr);
  }
}

.quick-action {
  --action-tone: var(--el-color-primary);
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px;
  font: inherit;
  text-align: left;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  background: transparent;
  cursor: pointer;
  transition: border-color 0.2s ease, background-color 0.2s ease, transform 0.2s ease;
  /* 入口为奇数时最后一个占满整行，避免 2 列网格留下空位 */
}
.quick-action.is-wide {
  grid-column: 1/-1;
}
.quick-action--success {
  --action-tone: var(--el-color-success);
}
.quick-action--warning {
  --action-tone: var(--el-color-warning);
}
.quick-action--danger {
  --action-tone: var(--el-color-danger);
}
.quick-action:hover {
  transform: translateY(-1px);
  border-color: color-mix(in srgb, var(--action-tone) 40%, var(--el-border-color-lighter));
  background: color-mix(in srgb, var(--action-tone) 6%, transparent);
}
.quick-action:hover .quick-action__title {
  color: var(--action-tone);
}
.quick-action:hover .quick-action__arrow {
  color: var(--action-tone);
  transform: translateX(2px);
}
.quick-action:focus-visible {
  outline: 2px solid var(--action-tone);
  outline-offset: 2px;
}

.quick-action__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 32px;
  height: 32px;
  border-radius: 10px;
  color: var(--action-tone);
  background: color-mix(in srgb, var(--action-tone) 12%, transparent);
}

.quick-action__text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  flex: 1;
  min-width: 0;
}

.quick-action__title {
  font-size: var(--font-size-sm);
  font-weight: 600;
  line-height: 1.4;
  color: var(--el-text-color-primary);
  transition: color 0.2s ease;
}

.quick-action__desc {
  font-size: var(--font-size-xs);
  line-height: 1.4;
  color: var(--app-text-meta);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.quick-action__arrow {
  flex-shrink: 0;
  align-self: center;
  color: var(--app-text-meta);
  transition: color 0.2s ease, transform 0.2s ease;
}

@media (prefers-reduced-motion: reduce) {
  .quick-action:hover {
    transform: none;
  }
}
</style>
