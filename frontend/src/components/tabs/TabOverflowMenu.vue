<template>
    <!-- 页签总览：溢出时把「看不见的页签」变成可直接跳转/关闭的列表 -->
    <el-popover
        v-model:visible="visible"
        placement="bottom-end"
        trigger="click"
        :width="280"
        :title="$t('components.tabs.listAll')"
        popper-class="mf-tab-list-popper"
    >
        <template #reference>
            <button type="button" class="mf-tab-overflow-btn" :title="$t('components.tabs.listAll')" :aria-label="$t('components.tabs.listAll')">
                <el-icon><ArrowDown /></el-icon>
            </button>
        </template>
        <ul class="mf-tab-list" role="listbox" :aria-label="$t('components.tabs.listAll')">
            <li
                v-for="item in items"
                :key="item.key"
                role="option"
                :aria-selected="item.key === modelValue"
                :class="{ 'is-active': item.key === modelValue }"
                :title="item.title || item.label"
                @click="onActivate(item.key)"
            >
                <span class="mf-tab-list-label">{{ item.label }}</span>
                <button
                    v-if="item.closable !== false"
                    type="button"
                    class="mf-tab-list-close"
                    :aria-label="$t('common.close')"
                    :title="$t('common.close')"
                    @click.stop="onClose(item.key)"
                >
                    <el-icon><Close /></el-icon>
                </button>
            </li>
        </ul>
    </el-popover>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { ArrowDown, Close } from '@element-plus/icons-vue';
import type { TabItem } from './types';

/**
 * 只依赖 TabItem 形态（key/label/title/closable），因此两种皮肤与资源操作页的外层页签条都能复用；
 * 外层条的页签对象不是 TabItem，映射成同形状传入即可，不必为它再写一份列表。
 */
defineProps<{
    items: TabItem[];
    /** 当前激活页签 key，用于列表内高亮 */
    modelValue: string;
}>();

const emit = defineEmits<{ activate: [key: string]; close: [key: string] }>();

const visible = ref(false);

/** 跳过去就是要去编辑那张表，列表继续盖在编辑器上只是噪声，所以选完即收 */
const onActivate = (key: string) => {
    visible.value = false;
    emit('activate', key);
};

/** 从列表里点 ✕ 是批量动作（清掉一排不看的页签），收起来反而迫使反复展开，故保持弹层 */
const onClose = (key: string) => {
    emit('close', key);
};
</script>

<style scoped>
.mf-tab-overflow-btn {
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

.mf-tab-overflow-btn:hover {
    background: var(--el-fill-color-dark);
    color: var(--el-text-color-primary);
}

.mf-tab-overflow-btn:focus-visible {
    outline: 2px solid var(--el-color-primary-light-5);
    outline-offset: -2px;
}

/* 列表限高滚动：页签几十个时不把面板撑出视口 */
.mf-tab-list {
    max-height: 320px;
    margin: 0;
    padding: 0;
    list-style: none;
    overflow-y: auto;
}

.mf-tab-list li {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 6px;
    border-radius: 4px;
    font-size: var(--font-size-xs);
    color: var(--el-text-color-regular);
    cursor: pointer;
}

.mf-tab-list li:hover {
    background: var(--el-fill-color-light);
    color: var(--el-text-color-primary);
}

.mf-tab-list li.is-active {
    background: var(--el-color-primary-light-9);
    color: var(--el-color-primary);
    font-weight: 600;
}

.mf-tab-list-label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.mf-tab-list-close {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    padding: 0;
    border: none;
    border-radius: 3px;
    background: transparent;
    color: var(--el-text-color-secondary);
    cursor: pointer;
    flex-shrink: 0;
}

.mf-tab-list-close:hover {
    background: var(--el-fill-color-dark);
    color: var(--el-text-color-primary);
}
</style>
