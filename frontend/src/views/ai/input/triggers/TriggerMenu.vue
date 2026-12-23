<template>
    <!-- 开合由父层（TriggerOverlays）的 v-if + Transition 控制：本组件不再自套 Transition，
         否则挂载时 visible 已为 true，进出两端都没有动画 -->
    <div ref="menuRef" :id="TRIGGER_LAYER_ID" class="trigger-menu" :style="menuStyle" @mouseleave="hoverIndex = null">
        <div v-if="items.length === 0" class="trigger-menu__empty">
            {{ t('ai.chat.noMatchingItems') }}
        </div>
        <div
            v-for="(item, index) in items"
            :key="item.id"
            class="trigger-menu__item"
            :class="{ 'is-selected': index === activeIndex }"
            @mousedown.prevent="selectItem(index)"
            @mouseenter="hoverIndex = index"
        >
            <div class="trigger-menu__item-row">
                <div class="trigger-menu__item-icon">
                    <slot name="icon" :item="item">
                        <span v-if="item.icon" v-html="sanitizeIcon(item.icon)" />
                        <component v-else :is="iconOf(item)" class="trigger-menu__zap" />
                    </slot>
                </div>
                <div class="trigger-menu__item-content">
                    <div class="trigger-menu__item-label">{{ item.label }}</div>
                    <div v-if="item.description" class="trigger-menu__item-desc">{{ item.description }}</div>
                </div>
            </div>
        </div>
    </div>
</template>

<script setup lang="ts">
/**
 * TriggerMenu - 浮动建议菜单（列表模式）
 * 由 @floating-ui/dom 定位到光标附近。
 *
 * 图标不在此判 kind/resourceType：图标名由 chipIcon()（芯片注册表）给出，本组件只做
 * 「名字 → lucide 组件」的渲染映射。此前这里按 resourceType 手写 if-else 链，与 chipNode/
 * InlineChip 各写一份同一事实；而且全仓根本没有任何代码产出 kind='resource' 的菜单项
 * （资源走的是面板模式，无 buildItems），那些分支连同分组标题都是死代码。
 */
import { computed, ref, watch, type Component } from 'vue';
import { useI18n } from 'vue-i18n';
import { DatabaseIcon, ServerIcon, ZapIcon } from '@lucide/vue';
import DOMPurify from 'dompurify';
import { chipIcon } from '../chipRegistry';
import './menuBase.css';
import './glass.css';
import type { TriggerMenuItem } from './types';
import { TRIGGER_LAYER_ID } from './types';

const props = defineProps<{
    items: TriggerMenuItem[];
    selectedIndex: number;
    menuStyle?: Record<string, string>;
}>();

const emit = defineEmits<{
    (e: 'select', index: number): void;
}>();

const { t } = useI18n();
const menuRef = ref<HTMLElement | null>(null);

/** item.icon 来自可配置的技能数据，v-html 前必须消毒（仅保留安全的 HTML/SVG 标记，拦截脚本与事件属性） */
const sanitizeIcon = (icon: string): string => DOMPurify.sanitize(icon, { USE_PROFILES: { html: true, svg: true, svgFilters: true } });

/** 图标名 → 渲染组件（名字集合与 chipStyles.css 的 mask 集合同源，由 SUPPORTED_CHIP_ICONS 单测卡住） */
const MENU_ICONS: Record<string, Component> = { zap: ZapIcon, server: ServerIcon, database: DatabaseIcon };

const iconOf = (item: TriggerMenuItem): Component =>
    MENU_ICONS[chipIcon(item.kind ?? '', { label: item.label, data: (item.data ?? {}) as Record<string, unknown> })] ?? ZapIcon;

/** 供父组件用 floating-ui 定位（floating 参照元素必须是菜单自身 DOM） */
defineExpose({ menuRef });

// 鼠标悬停优先于键盘选中（避免直接突变 prop）
const hoverIndex = ref<number | null>(null);
const activeIndex = computed(() => hoverIndex.value ?? props.selectedIndex);
// 键盘选中变化时清除鼠标残留悬停：hover 高亮不得掩盖键盘游标
watch(
    () => props.selectedIndex,
    () => {
        hoverIndex.value = null;
    }
);

const selectItem = (index: number) => {
    emit('select', index);
};
</script>

<style scoped>
/* 浮层基线（定位/层级/材质/高度上限）与入场动效已收到 menuBase.css，与资源引用面板共用，
   这里只声明本组件确有差异的尺寸与内边距 */
.trigger-menu {
    min-width: 220px;
    max-width: 360px;
    overflow-y: auto;
    padding: 4px;
}

.trigger-menu__empty {
    padding: 8px 12px;
    font-size: var(--font-size-sm);
    /* placeholder 灰在白底只 2.30:1，空态是唯一正文必须可读 */
    color: var(--app-text-meta);
    text-align: center;
}

.trigger-menu__item-row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
}

.trigger-menu__item {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 6px;
    cursor: pointer;
    transition: background-color 0.15s;
}

.trigger-menu__item:hover,
.trigger-menu__item.is-selected {
    background: var(--el-fill-color-light);
}

.trigger-menu__zap {
    width: 16px;
    height: 16px;
}

.trigger-menu__item-icon {
    flex-shrink: 0;
    width: 24px;
    height: 24px;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: var(--font-size-lg);
}

.trigger-menu__item-content {
    flex: 1;
    min-width: 0;
}

.trigger-menu__item-label {
    font-size: var(--font-size-sm);
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.trigger-menu__item-desc {
    font-size: var(--font-size-xs);
    /* 副描述是小字正文，placeholder 灰不达 AA */
    color: var(--app-text-meta);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
</style>
