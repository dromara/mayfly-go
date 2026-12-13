<template>
    <div ref="tablistRef" class="unified-tab-bar" role="tablist" @keydown="onKeydown">
        <div ref="stripRef" class="tab-scroll" @wheel="onWheel">
            <div
                v-for="tab in tabs"
                :key="tab.key"
                class="tab-item"
                :class="{ active: modelValue === tab.key }"
                role="tab"
                :aria-selected="modelValue === tab.key"
                :tabindex="modelValue === tab.key ? 0 : -1"
                @click="$emit('update:modelValue', tab.key)"
                @contextmenu.prevent="onContextmenu($event, tab)"
                @mousedown.middle.prevent
                @auxclick.middle.stop="onMiddleClose(tab)"
            >
                <slot name="prefix" :tab="tab" />
                <slot name="label" :tab="tab">
                    <span class="tab-label" :title="tab.title || tab.label">{{ tab.label }}</span>
                </slot>
                <button v-if="tab.closable !== false" class="tab-close" type="button" :aria-label="$t('common.close')" @click.stop="$emit('close', tab.key)">
                    <el-icon><Close /></el-icon>
                </button>
            </div>

            <!-- 占位条：把「非激活 tab 的底部分隔线」延伸到空白区，保证整条横线贯通；
                 激活 tab 自身底边透明，从而与下方内容区连通（编辑器标签的连通感） -->
            <span class="tab-spacer" aria-hidden="true"></span>
        </div>

        <!--
            溢出导航：仅在横向确实可滚时出现（不给未溢出的页签条留常驻占位）。
            鼠标用户没有横向手势，而 macOS 下横向滚动条不占位、几不可见；箭头与总览是两条可达路径。
            总览列表是「滚到头也找不到那张表」时的兼底：能直接看到全量并跳转。
        -->
        <div v-if="overflowing" class="tab-strip-nav">
            <button
                type="button"
                class="tab-strip-nav-btn"
                :disabled="atStart"
                :title="$t('components.tabs.scrollPrevious')"
                :aria-label="$t('components.tabs.scrollPrevious')"
                @click="scrollStep(-1)"
            >
                <el-icon><ArrowLeft /></el-icon>
            </button>
            <button
                type="button"
                class="tab-strip-nav-btn"
                :disabled="atEnd"
                :title="$t('components.tabs.scrollNext')"
                :aria-label="$t('components.tabs.scrollNext')"
                @click="scrollStep(1)"
            >
                <el-icon><ArrowRight /></el-icon>
            </button>
            <TabOverflowMenu :items="tabs" :model-value="modelValue" @activate="(key) => emit('update:modelValue', key)" @close="(key) => emit('close', key)" />
        </div>

        <div v-if="$slots.extra" class="tab-extra">
            <slot name="extra" />
        </div>

        <!-- 内置右键菜单：关闭当前 / 关闭其它（共享 useTabContextmenu，页面无需接线） -->
        <Contextmenu ref="contextmenuRef" :dropdown="dropdown" :items="items" />
    </div>
</template>

<script setup lang="ts">
import { nextTick, ref, useTemplateRef } from 'vue';
import { ArrowLeft, ArrowRight, Close } from '@element-plus/icons-vue';
import { Contextmenu } from '@/components/contextmenu';
import TabOverflowMenu from './TabOverflowMenu.vue';
import { useTabStripScroll } from './useTabStripScroll';
import type { TabBarEmits, TabBarProps, TabItem } from './types';
import { useTabContextmenu } from './useTabContextmenu';

const props = defineProps<TabBarProps>();
const emit = defineEmits<TabBarEmits>();

// 内置右键菜单（关闭当前 / 其它 / 右侧 / 全部）：所有标签条实现共享同一套逻辑，业务页面零接线即得
const { contextmenuRef, dropdown, items, openTabContextmenu } = useTabContextmenu({
    getTabs: () => props.tabs,
    getActiveKey: () => props.modelValue,
    close: (key) => emit('close', key),
    activate: (key) => emit('update:modelValue', key),
});

// 右键先用内置菜单兜底，再向外抛 contextmenu 事件供页面观察/扩展（默认无需接线）
const onContextmenu = (event: MouseEvent, tab: TabItem) => {
    openTabContextmenu(event, tab);
    emit('contextmenu', event, tab);
};

const tablistRef = ref<HTMLElement>();
const stripRef = useTemplateRef<HTMLElement>('stripRef');

const { overflowing, atStart, atEnd, scrollStep, onWheel } = useTabStripScroll({
    strip: stripRef,
    // 两种皮肤的高亮标识不同：自研实现用 .active + aria-selected，此处取语义属性而非样式类
    activeSelector: '.tab-item[aria-selected="true"]',
    deps: [() => props.modelValue, () => props.tabs.length],
});

/**
 * 标签条键盘导航。
 *
 * 方向键：←/→ 循环、Home/End 首尾，焦点跟随到目标页签（仅当焦点在某个 tab 上时响应，
 * 不误捕 extra 区输入框的方向键）。焦点落在 tab 上时浏览器会把容器滚到可见，所以键盘路径
 * 「看起来有自动跟随」；程序化激活（点树开页签）不会 focus，必须靠 useTabStripScroll 显式滚入。
 *
 * Ctrl/Cmd+PageUp|PageDown：切换相邻页签，到头不循环。不用 Ctrl+Tab 是因为浏览器会吞掉它。
 */
const onKeydown = (event: KeyboardEvent) => {
    const onTab = !!(event.target as HTMLElement).closest('[role="tab"]');
    if (!onTab) {
        return;
    }
    const total = props.tabs.length;
    if (!total) {
        return;
    }
    const current = props.tabs.findIndex((tab) => tab.key === props.modelValue);
    if ((event.ctrlKey || event.metaKey) && (event.key === 'PageDown' || event.key === 'PageUp')) {
        event.preventDefault();
        const step = event.key === 'PageDown' ? 1 : -1;
        const next = Math.min(Math.max(current + step, 0), total - 1);
        emit('update:modelValue', props.tabs[next].key);
        nextTick(() => tablistRef.value?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus());
        return;
    }
    const navKeys = ['ArrowLeft', 'ArrowRight', 'Home', 'End'];
    if (!navKeys.includes(event.key)) {
        return;
    }
    event.preventDefault();
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? total - 1 : event.key === 'ArrowLeft' ? (current - 1 + total) % total : (current + 1) % total;
    emit('update:modelValue', props.tabs[next].key);
    nextTick(() => tablistRef.value?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus());
};

// 中键点击关闭（对齐常见编辑器/浏览器标签习惯）；与 ✕ 同口径，非可关闭标签不响应
const onMiddleClose = (tab: TabItem) => {
    if (tab.closable !== false) {
        emit('close', tab.key);
    }
};
</script>

<style scoped>
/* 标签条底色：与内容区形成一层浅带，激活 tab 用内容底色「 punching 」出来 */
.unified-tab-bar {
    display: flex;
    align-items: stretch;
    background: var(--el-fill-color-light);
}

.tab-scroll {
    display: flex;
    align-items: stretch;
    flex: 1;
    min-width: 0;
    overflow-x: auto;
}

/*
 * 不显示原生横向滚动条。页签条目只有 30px 高，而表名在条目里垂直居中——滚动条无论是浮动式
 * （macOS overlay，自动滚入激活页签时一条灰带正好横扫在字下方）还是占位式（传统滚动条，直接
 * 吃掉 6px 内容高，把条目底部连底边一起裁掉），观感都是「表名底部被遮挡」。
 * 溢出的可滚动证据改由箭头 + 总览列表承担（见 .tab-strip-nav，仅在确实溢出时出现），
 * 滚轮转横向与键盘导航照常可用。
 */
.tab-scroll {
    scrollbar-width: none; /* Firefox */
}
.tab-scroll::-webkit-scrollbar {
    display: none; /* Chromium / WebKit */
}

.tab-item {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 30px;
    padding: 0 8px;
    border-bottom: 1px solid var(--el-border-color-lighter);
    border-right: 1px solid var(--el-border-color-lighter);
    background: transparent;
    color: var(--el-text-color-secondary);
    font-size: var(--font-size-xs);
    /* 行盒必须容纳字形下伸部（表名里的 g/y/p）：压成 1 会被标签的 overflow:hidden 切掉底边，
       且 #label 插槽消费方的自定义文本节点会继承此值，收在这里一处生效 */
    line-height: normal;
    white-space: nowrap;
    flex-shrink: 0;
    cursor: pointer;
    transition:
        background-color 0.15s ease,
        color 0.15s ease;
}

.tab-item:hover {
    background: var(--el-fill-color);
    color: var(--el-text-color-primary);
}

.tab-item:focus-visible {
    outline: 2px solid var(--el-color-primary-light-5);
    outline-offset: -2px;
}

/* 激活态：底色换成内容区底色并去掉自身底边，与下方内容连成一体；顶部一条主色高亮线 */
.tab-item.active {
    background: var(--el-bg-color);
    color: var(--el-text-color-primary);
    border-bottom-color: transparent;
}

.tab-item.active::before {
    content: '';
    position: absolute;
    inset: 0 0 auto 0;
    height: 1px;
    background: var(--el-color-primary);
}

/* 标签宽度随内容自适应，不做硬截断（避免遮住表名）；tab 过多时由 .tab-scroll 横向滚动兑底 */
.tab-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.tab-close {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 14px;
    height: 14px;
    padding: 0;
    border: none;
    border-radius: 3px;
    background: transparent;
    color: var(--el-text-color-secondary);
    cursor: pointer;
    opacity: 0;
    transition:
        opacity 0.15s ease,
        background-color 0.15s ease,
        color 0.15s ease;
}

.tab-item:hover .tab-close,
.tab-item.active .tab-close {
    opacity: 1;
}

.tab-close:hover {
    background: var(--el-fill-color-dark);
    color: var(--el-text-color-primary);
}

.tab-spacer {
    flex: 1;
    min-width: 0;
    border-bottom: 1px solid var(--el-border-color-lighter);
}

.tab-extra {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 0 8px;
    flex-shrink: 0;
}

.tab-strip-nav {
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 0 2px 0 4px;
    flex-shrink: 0;
}

.tab-strip-nav-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    height: 20px;
    padding: 0;
    border: none;
    border-radius: 3px;
    background: transparent;
    color: var(--el-text-color-secondary);
    cursor: pointer;
    transition:
        background-color 0.15s var(--ease-out-quart, ease-out),
        color 0.15s var(--ease-out-quart, ease-out);
}

.tab-strip-nav-btn:hover:not(:disabled) {
    background: var(--el-fill-color-dark);
    color: var(--el-text-color-primary);
}

.tab-strip-nav-btn:focus-visible {
    outline: 2px solid var(--el-color-primary-light-5);
    outline-offset: -2px;
}

/* 到头时置灰而不是隐藏：保留按钮位宽，不让整条页签条因滚动而左右跳 */
.tab-strip-nav-btn:disabled {
    color: var(--el-text-color-disabled);
    cursor: default;
}
</style>
