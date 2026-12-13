<template>
    <div ref="containerRef" class="virtual-table" :style="height ? { height } : {}">
        <component :is="adapter.component" ref="tableRef" v-bind="adapterProps" class="virtual-table__inner">
            <!-- header slot: 仅当消费者提供时才透传，否则使用适配器默认表头 -->
            <template v-if="$slots.header" #header="slotProps">
                <slot name="header" v-bind="slotProps" />
            </template>
            <!-- cell slot: 仅当消费者提供时才透传 -->
            <template v-if="$slots.cell" #cell="slotProps">
                <slot name="cell" v-bind="slotProps" />
            </template>
            <!-- 加载覆盖层插槽：仅在 loading 时激活 -->
            <template v-if="loading && $slots.overlay" #overlay>
                <slot name="overlay" />
            </template>
            <!-- 空态插槽透传给引擎：无列时不注入占位行，此时空态由引擎自带的定位块（top=表头高、bottom=页脚高）承载。
                 不透传的话引擎会画它自己的默认空态（160px 大图 + 组件库文案），既不受宿主 emptyText 控制，
                 也与有列时下面那套覆盖层观感分叉 -->
            <template v-if="$slots.empty" #empty>
                <div class="virtual-table__empty-content">
                    <slot name="empty" />
                </div>
            </template>
        </component>
        <!-- 空态覆盖层（仅注入占位行的分支走这里）：占位行只负责维持横向滚动，el-table-v2 固定行高会把行内
             空态裁切到不可见，故空态统一铺在表头之下的 body 区域；不铺底色，保持清透档壁纸直透 -->
        <div v-if="isEmpty && $slots.empty" class="virtual-table__empty" :style="{ top: `${effectiveHeaderHeight}px` }">
            <slot name="empty" />
        </div>
    </div>
</template>

<script lang="ts" setup>
/**
 * VirtualTable — 全局通用虚拟表格容器
 *
 * 职责边界（严格遵守）：
 *   ✅ 容器尺寸管理（ResizeObserver）
 *   ✅ 适配器渲染（引擎可替换）
 *   ✅ 加载覆盖层（loading overlay）
 *   ✅ 空数据占位行（维持横向滚动能力）+ 空态覆盖层（#empty 插槽，不被固定行高裁切）
 *   ✅ 插槽透传（header / cell / overlay / empty 由消费者自行实现）
 *
 *   ❌ 不包含：右键菜单（业务层通过 cell slot 自行处理）
 *   ❌ 不包含：行选择（业务层通过 composable + cell slot 自行处理）
 *   ❌ 不包含：行号列（业务层在列定义中自行添加）
 *   ❌ 不包含：默认列头（业务层通过 header slot 自行实现）
 *
 * 架构示意：
 *
 *   ┌──────────────────────────────────────────────────┐
 *   │  VirtualTable (通用容器)                           │
 *   │  ┌─────────────────────────────────────────────┐ │
 *   │  │  ResizeObserver → containerSize             │ │
 *   │  │  adapter.getProps() → <component :is />    │ │
 *   │  │  loading overlay (slot 透传)                │ │
 *   │  │  empty data spacer                         │ │
 *   │  └─────────────────────────────────────────────┘ │
 *   └──────────────────────────────────────────────────┘
 *
 * 使用方（DB / ES / Mongo ...）通过 slots 注入业务特有的渲染逻辑，
 * 通过自身 composables 实现行选择、右键菜单等功能。
 */
import { computed, onBeforeUnmount, onMounted, reactive, ref, useSlots, useTemplateRef, watch } from 'vue';
import { defaultAdapter, normalizeColumns } from './adapters';
import type { VirtualTableAdapter, VirtualTableColumn, NormalizedRowEventHandlers, NormalizedScrollEvent } from './adapters';

const props = defineProps<{
    /** 表格数据 */
    data: Record<string, unknown>[];
    /** 列定义 */
    columns: VirtualTableColumn[];
    /** 表格引擎适配器（默认 el-table-v2） */
    adapter?: VirtualTableAdapter;
    /** 容器高度 */
    height?: string;
    /** 行高 */
    rowHeight?: number;
    /** 表头高度 */
    headerHeight?: number;
    /** 是否显示加载状态 */
    loading?: boolean;
    /** 行样式回调（由业务层控制，如选中高亮） */
    rowClass?: (row: { rowIndex: number }) => string;
    /** 行事件处理器（由业务层控制，如点击选择） */
    rowEventHandlers?: NormalizedRowEventHandlers;
    /** 滚动事件回调 */
    onScroll?: (e: NormalizedScrollEvent) => void;
}>();

const emit = defineEmits<{
    scrollChange: [scroll: { scrollLeft: number; scrollTop: number }];
}>();

// ==================== 适配器 ====================

const adapter = computed(() => props.adapter ?? defaultAdapter);

const slots = useSlots();

/** 宿主用了、但适配器没声明消费的插槽 */
const unsupportedSlots = computed(() => {
    const supported = adapter.value.slots;
    return (['header', 'cell', 'overlay', 'empty'] as const).filter((name) => slots[name] && !supported.includes(name));
});

// 插槽不被消费是静默失效（引擎直接用自己的默认渲染），比报错难查得多，故 DEV 下主动响
if (import.meta.env.DEV) {
    watch(
        unsupportedSlots,
        (names) => {
            if (names.length) {
                console.warn(`[virtual-table] 适配器 ${adapter.value.name} 未声明消费插槽: ${names.join(', ')}（会被引擎静默忽略）`);
            }
        },
        { immediate: true }
    );
}

/** 空数据且有列：与 adapterProps 注入占位行同一判据——有占位行时引擎不会渲染自己的空态，空态才由本组件覆盖层承担 */
const isEmpty = computed(() => props.data.length === 0 && props.columns.length > 0);

/**
 * 交给引擎与覆盖层共用的表头高度。
 *
 * 零列时归 0：没有列的表头是一条不含任何内容的空带（真机反馈为「空表顶部多出一道行」），
 * 空态也不该从它下面起算。
 */
const effectiveHeaderHeight = computed(() => (props.columns.length ? (props.headerHeight ?? 30) : 0));

// ==================== 容器尺寸 ====================

const containerRef = useTemplateRef<HTMLElement>('containerRef');
const tableRef = ref();
let resizeObserver: ResizeObserver | null = null;

const containerSize = reactive({ width: 800, height: 600 });

onMounted(() => {
    if (containerRef.value) {
        const rect = containerRef.value.getBoundingClientRect();
        containerSize.height = rect.height || 600;
        containerSize.width = rect.width || 800;

        resizeObserver = new ResizeObserver((entries) => {
            for (const entry of entries) {
                const { height, width } = entry.contentRect;
                if (height > 0) containerSize.height = height;
                if (width > 0) containerSize.width = width;
            }
        });
        resizeObserver.observe(containerRef.value);
    }
});

onBeforeUnmount(() => {
    resizeObserver?.disconnect();
});

// ==================== 适配器 Props 构建 ====================

const adapterProps = computed(() => {
    const normalizedCols = normalizeColumns(props.columns);

    // 数据为空但有列时插一个占位行以维持 scroll container 宽度（使 header 可横向滚动）。
    // 零列时不能插：它除了多出一条无内容的空行带没有任何作用（无列就没有宽度可维持），
    // 不插才能让引擎的 showEmpty 为真、把下面透传过去的 #empty 渲染出来
    let data = props.data;
    if (data.length === 0 && props.columns.length > 0) {
        data = [{ __vt_empty_spacer__: true }];
    }

    return adapter.value.getProps({
        columns: normalizedCols,
        data,
        width: containerSize.width,
        height: containerSize.height,
        headerHeight: effectiveHeaderHeight.value,
        rowHeight: props.rowHeight ?? 30,
        rowClass: props.rowClass,
        rowEventHandlers: props.rowEventHandlers,
        onScroll: (e) => emit('scrollChange', e),
    });
});

// ==================== 表格实例 ====================

const tableInstance = computed(() => adapter.value.getInstance(tableRef));

// ==================== 公开 API ====================

defineExpose({
    /** 滚动到指定位置 */
    scrollTo: (options: { scrollLeft?: number; scrollTop?: number }) => tableInstance.value.scrollTo(options),
    /** 水平滚动 */
    scrollToLeft: (left: number) => tableInstance.value.scrollToLeft(left),
});
</script>

<style>
.virtual-table {
  position: relative;
  overflow: hidden;
  height: 100%;
}
.virtual-table__inner {
  border-left: var(--el-table-border);
  border-top: var(--el-table-border);
}
.virtual-table__empty {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  /* 空态无交互，事件穿透到下方表格，横向滚动/右键不受影响 */
  pointer-events: none;
}
/* 居中交给子元素 margin:auto 而非仅靠 align-items:center：内容高于可用 body 时，
   几何居中会把上半截顶出上边界（溢出区不可回滚），而 auto 边距会自动塌缩为顶对齐，
   保证至少从开头可见；同时不留 overflow:auto 带来的隐形滚动条 */
.virtual-table__empty > * {
  margin: auto;
}
/* 透传给引擎的空态内容：引擎的 __empty 块只给定位（top/bottom/width）不负责居中，
   裹一层撑满并居中，使零列分支与有列分支的空态位置一致 */
.virtual-table__empty-content {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
}
.virtual-table__empty-content > * {
  margin: auto;
}
</style>
