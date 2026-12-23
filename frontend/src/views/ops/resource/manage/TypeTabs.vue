<template>
    <div
        class="type-tabs"
        role="tablist"
        :aria-label="$t('resource.typeTabsAria')"
        @keydown="onKeydown"
    >
        <button
            v-for="(tab, index) in tabs"
            :key="tab.value || 'all'"
            :ref="(el) => setTabRef(el, index)"
            type="button"
            role="tab"
            class="type-tab"
            :class="{ 'is-active': tab.value === modelValue }"
            :aria-selected="tab.value === modelValue"
            :tabindex="tab.value === modelValue ? 0 : -1"
            :disabled="!selectable(tab)"
            :title="`${tab.label} · ${$t('resource.typeTabsCount', { count: tab.count })}`"
            @click="choose(index)"
        >
            <SvgIcon
                v-if="tab.icon"
                :name="tab.icon.name"
                :color="tab.icon.color"
                class="text-xs shrink-0"
            />
            <span class="type-tab-label truncate">{{ tab.label }}</span>
            <span class="type-tab-count">{{ tab.count }}</span>
        </button>
    </div>
</template>

<script lang="ts" setup>
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import SvgIcon from '@/components/svg-icon/index.vue';
import { ALL_TYPES } from '../model/typeAxis';

/**
 * 资源类型切换条（统一资源列表的视图轴）。
 *
 * 为什么不是搜索区里的一个下拉：类型决定「表里有哪些列」（属性列/运行态列只在筛定单一类型后
 * 存在），是视图选择而不是筛选条件。收在下拉里时用户切了类型才发现列变了，规则看不见；
 * 做成常驻的带计数切换条后，「我在看哪一类」始终可见，属性列的出现也就有了上下文。
 * 对齐云资源中心 / Datadog / Rancher 的 facet 承载方式。
 *
 * 没有资源的类型不占位（调用方经 `visibleTypeItems` 过滤后传入）；计数尚未取到（首帧或切标签
 * 未就绪）时仍可能带着 0 计数项进来，此时禁用不可点，避免点进空视图。
 */
export interface TypeTabItem {
    /** 0 = 全部类型 */
    value: number;
    label: string;
    icon?: { name: string; color?: string };
    count: number;
}

const props = defineProps<{
    items: TypeTabItem[];
}>();

const modelValue = defineModel<number>('modelValue', { default: 0 });

const { t } = useI18n();

// 「全部」始终排在首位，其计数等于各类型之和
const tabs = computed<TypeTabItem[]>(() => {
    const list = props.items ?? [];
    return [{ value: 0, label: t('resource.allResourceTypes'), count: list.reduce((sum, x) => sum + (x.count || 0), 0) }, ...list];
});

// 「全部」永远可选：它是空标签下唯一的落点（列表空态 + 创建入口都在这里）。
// 0 计数项仅在计数未取到（首帧或切标签未就绪）时还会出现，置灰不可点，避免点进空视图。
const selectable = (tab: TypeTabItem): boolean => tab.value === ALL_TYPES || tab.count > 0;

const tabRefs = ref<HTMLElement[]>([]);

const setTabRef = (el: unknown, index: number) => {
    if (el) tabRefs.value[index] = el as HTMLElement;
};

const choose = (index: number) => {
    const tab = tabs.value[index];
    if (!tab || !selectable(tab)) return;
    modelValue.value = tab.value;
    tabRefs.value[index]?.focus();
};

// tablist 标准键盘行为：方向键在可选项间移动并即时生效（automatic activation）
const move = (from: number, step: number) => {
    const total = tabs.value.length;
    for (let i = 1; i <= total; i++) {
        const next = (from + step * i + total * i) % total;
        if (selectable(tabs.value[next]!)) {
            choose(next);
            return;
        }
    }
};

const onKeydown = (e: KeyboardEvent) => {
    const current = tabs.value.findIndex((x) => x.value === modelValue.value);
    if (current < 0) return;
    const keys: Record<string, () => void> = {
        ArrowRight: () => move(current, 1),
        ArrowLeft: () => move(current, -1),
        Home: () => move(-1, 1),
        End: () => move(tabs.value.length, -1),
    };
    const handler = keys[e.key];
    if (handler) {
        e.preventDefault();
        handler();
    }
};
</script>

<style scoped>
.type-tabs {
    display: flex;
    align-items: center;
    gap: var(--spacing-1, 4px);
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: thin;
    /* 单行不换行：窄视口下靠横向滚动，而不是把工具条撑成两行 */
    flex-wrap: nowrap;
    padding: 2px 0;
}

.type-tab {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex: 0 0 auto;
    height: 26px;
    padding: 0 9px;
    border: 1px solid transparent;
    border-radius: var(--radius-md, 8px);
    background: transparent;
    color: var(--el-text-color-regular);
    font-size: var(--font-size-xs, 12px);
    font-weight: 500;
    /* 不要用 line-height:1 压高度：行盒恰好等于字号时 g/y/p 的下伸部会被
       truncate 的 overflow:hidden 裁掉（实测 scrollHeight 13 > clientHeight 12） */
    line-height: normal;
    cursor: pointer;
    transition:
        background-color 180ms var(--ease-out-quart),
        border-color 180ms var(--ease-out-quart),
        color 180ms var(--ease-out-quart);
}

.type-tab:hover:not(:disabled):not(.is-active) {
    background: var(--el-fill-color-light);
    color: var(--el-text-color-primary);
}

.type-tab:focus-visible {
    outline: 2px solid var(--el-color-primary);
    outline-offset: 1px;
}

/* 选中态：用主色的可读档描边 + 淡底，而不是实心块——工具条里实心块会和主按钮抢注意力 */
.type-tab.is-active {
    background: var(--el-color-primary-light-9);
    border-color: var(--el-color-primary-light-5);
    color: var(--el-color-primary);
    font-weight: 600;
}

.type-tab:active:not(:disabled) {
    transform: scale(0.98);
}

.type-tab:disabled {
    cursor: not-allowed;
    opacity: 0.45;
}

.type-tab-count {
    font-size: var(--font-size-2xs, 10px);
    font-weight: 600;
    line-height: 1;
    color: var(--app-text-meta);
    font-variant-numeric: tabular-nums;
}

.type-tab.is-active .type-tab-count {
    color: var(--el-color-primary);
}

@media (prefers-reduced-motion: reduce) {
    .type-tab {
        transition: none;
    }
    .type-tab:active:not(:disabled) {
        transform: none;
    }
}
</style>
