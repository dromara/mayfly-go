<template>
    <div class="er-diagram" ref="containerRef">
        <div class="er-diagram__toolbar">
            <el-button-group>
                <el-button size="small" :title="$t('db.erZoomInTip')" @click="zoomIn">
                    <el-icon><ZoomIn /></el-icon>
                </el-button>
                <el-button size="small" :title="$t('db.erZoomOutTip')" @click="zoomOut">
                    <el-icon><ZoomOut /></el-icon>
                </el-button>
                <el-button size="small" :title="$t('db.erResetView')" @click="resetView">
                    <el-icon><Refresh /></el-icon>
                </el-button>
            </el-button-group>
            <el-button size="small" @click="fitView">{{ $t('db.teErAutoLayout') }}</el-button>
            <!-- 一个关键字同时匹配表名/表备注/字段名/字段备注：命中项高亮、其余淡出，回车逐个定位 -->
            <el-input
                v-model="keyword"
                class="er-diagram__search"
                size="small"
                clearable
                :placeholder="$t('db.erSearchPlaceholder')"
                @keyup.enter="jumpToNext"
            >
                <template #prefix>
                    <el-icon><Search /></el-icon>
                </template>
            </el-input>
            <span v-if="normalizedKeyword" class="er-diagram__count">
                {{ $t('db.erMatchCount', { tables: matchedTables.length, columns: matchedColumns }) }}
            </span>
            <el-checkbox v-if="normalizedKeyword" v-model="onlyMatched" size="small">{{ $t('db.erOnlyMatched') }}</el-checkbox>
            <span class="er-diagram__hint">{{ $t('db.erHint') }}</span>
        </div>
        <div
            class="er-diagram__canvas"
            ref="canvasRef"
            @wheel="handleWheel"
            @pointerdown="startPan"
            @pointermove="onPan"
            @pointerup="endPan"
            @pointercancel="endPan"
        >
            <svg :width="viewWidth" :height="viewHeight" :viewBox="viewBox">
                <g class="er-diagram__relations">
                    <line
                        v-for="(rel, idx) in relations"
                        :key="idx"
                        :x1="rel.x1"
                        :y1="rel.y1"
                        :x2="rel.x2"
                        :y2="rel.y2"
                        :style="{ stroke: rel.color }"
                        stroke-width="2"
                        :stroke-dasharray="rel.dashed ? '5,5' : 'none'"
                    />
                </g>
                <g class="er-diagram__tables">
                    <g
                        v-for="table in layoutTables"
                        :key="table.name"
                        :transform="`translate(${table.x}, ${table.y})`"
                        class="er-diagram__table"
                        :class="{
                            'is-selected': selectedTable === table.name,
                            'is-matched': isTableMatched(table.name),
                            'is-dimmed': isDimmed(table.name),
                        }"
                        @click="handleTableClick(table.name)"
                        @pointerenter="onCardEnter($event, table)"
                        @pointerleave="scheduleHide"
                    >
                        <!-- 卡片高度固定：字段多的表折叠成「还有 N 个字段」，避免高矮参差 -->
                        <rect :width="CARD_WIDTH" :height="CARD_HEIGHT" rx="4" class="er-diagram__card" stroke-width="1" />
                        <!-- 表头：表名 + 表备注（没有备注时不显示副标题）；表名/备注命中时表头变橙 -->
                        <rect
                            :width="CARD_WIDTH"
                            :height="HEADER_HEIGHT"
                            rx="4"
                            :style="{ fill: isTableMatched(table.name) ? 'var(--el-color-warning)' : 'var(--el-color-primary)' }"
                        />
                        <text
                            :x="CARD_WIDTH / 2"
                            :y="hasTableComment(table) ? 16 : 21"
                            text-anchor="middle"
                            class="er-diagram__card-title"
                            font-size="13"
                            font-weight="600"
                        >
                            {{ table.name }}
                        </text>
                        <!-- 有备注才显示副标题：没备注时留空，避免满屏「未设置」的噪音 -->
                        <text
                            v-if="hasTableComment(table)"
                            :x="CARD_WIDTH / 2"
                            y="30"
                            text-anchor="middle"
                            class="er-diagram__card-comment"
                            font-size="10"
                        >
                            <title>{{ table.comment }}</title>
                            {{ fitText(table.comment, 196, 10) }}
                        </text>
                        <!-- 字段行：每行固定 ROW_SLOT 高度；第一行「列名 + 类型」，有备注时第二行显示备注 -->
                        <g
                            v-for="(row, rowIdx) in displayRows(table)"
                            :key="rowIdx"
                            :transform="`translate(0, ${row.y})`"
                            class="er-diagram__row"
                        >
                            <rect
                                :width="CARD_WIDTH"
                                :height="ROW_SLOT"
                                :style="{
                                    fill:
                                        row.col && isColumnMatched(table.name, row.col.index)
                                            ? 'var(--el-color-warning-light-9)'
                                            : rowIdx % 2 === 0
                                              ? 'var(--el-fill-color-lighter)'
                                              : 'var(--el-bg-color-overlay)',
                                }"
                            />
                            <template v-if="row.col">
                                <text x="8" y="17" font-size="12" :style="{ fill: row.col.isPrimaryKey ? 'var(--app-color-warning-readable)' : 'var(--el-text-color-primary)' }">
                                    <title>{{ row.col.name }}</title>
                                    {{ row.col.isPrimaryKey ? '🔑 ' : '' }}{{ fitText(row.col.name, PREFIX_WIDTH, 12) }}
                                </text>
                                <text :x="CARD_WIDTH - 8" y="17" text-anchor="end" font-size="10" class="er-diagram__type">
                                    <title>{{ row.col.type }}</title>
                                    {{ fitText(row.col.type, TYPE_WIDTH, 10) }}
                                </text>
                                <text v-if="hasColumnComment(row.col)" x="8" y="33" font-size="10" class="er-diagram__comment">
                                    <title>{{ row.col.comment }}</title>
                                    {{ fitText(row.col.comment, COMMENT_WIDTH, 10) }}
                                </text>
                            </template>
                            <!-- 折叠行：剩余字段数，悬浮查看完整字段列表 -->
                            <text v-else x="8" y="24" font-size="11" class="er-diagram__more">
                                {{ $t('db.erMoreFields', { count: row.more }) }}
                            </text>
                        </g>
                    </g>
                </g>
            </svg>
            <!-- 悬浮只补「卡片里没显示的那几个字段」，不重复卡片上已有的内容；
                 表备注在标题下完整显示（卡片里会按宽度截断） -->
            <div
                v-if="hoverCard"
                class="er-diagram__popover"
                :style="hoverCard.style"
                @pointerenter="cancelHide"
                @pointerleave="scheduleHide"
                @wheel.stop
                @pointerdown.stop
            >
                <div class="er-diagram__popover-title">
                    <span class="er-diagram__popover-name">{{ hoverCard.name }}</span>
                    <span class="er-diagram__popover-more">{{ $t('db.erMoreFieldsShort', { count: hoverCard.moreCount }) }}</span>
                </div>
                <div v-if="hoverCard.comment" class="er-diagram__popover-tablecomment">{{ hoverCard.comment }}</div>
                <div class="er-diagram__popover-body">
                    <div v-for="column in hoverCard.hiddenColumns" :key="column.name" class="er-diagram__popover-row">
                        <span class="er-diagram__popover-name">{{ column.isPrimaryKey ? '🔑 ' : '' }}{{ column.name }}</span>
                        <span class="er-diagram__popover-type">{{ column.type }}</span>
                        <span class="er-diagram__popover-desc" :title="column.comment">{{ column.comment }}</span>
                    </div>
                </div>
            </div>
            <div v-if="normalizedKeyword && !matchedTables.length" class="er-diagram__empty">
                {{ $t('db.erNoMatch') }}
            </div>
        </div>
    </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue';
import { ZoomIn, ZoomOut, Refresh, Search } from '@element-plus/icons-vue';
import type { TableDefinition } from '../types/schema';
import {
    CARD_HEIGHT,
    CARD_WIDTH,
    COMMENT_WIDTH,
    HEADER_HEIGHT,
    MAX_VISIBLE_ROWS,
    PREFIX_WIDTH,
    ROW_SLOT,
    TYPE_WIDTH,
    columnsPerRowFor,
    computeTableMatches,
    computeTableRelations,
    displayRows,
    fitText,
    hasColumnComment,
    hasTableComment,
    layoutTableCards,
} from './services/erDiagramLayout';
import { useErDiagramHover } from './composables/useErDiagramHover';

interface Props {
    tables: TableDefinition[];
}

const props = defineProps<Props>();
const emit = defineEmits<{ (e: 'table-click', tableName: string): void }>();

const containerRef = ref<HTMLElement>();
const canvasRef = ref<HTMLElement>();
const { hoverCard, clearTimers, scheduleHide, cancelHide, onCardEnter } = useErDiagramHover(canvasRef, () => panning);
const selectedTable = ref<string>('');
const scale = ref(1);
const offsetX = ref(0);
const offsetY = ref(0);
// 画布像素尺寸：viewBox 与容器同宽高比，滚轮与拖拽的位移才能按真实像素换算
const viewWidth = ref(1200);
const viewHeight = ref(700);

const MIN_SCALE = 0.2;
const MAX_SCALE = 3;
const viewBox = computed(() => `${offsetX.value} ${offsetY.value} ${viewWidth.value / scale.value} ${viewHeight.value / scale.value}`);

// ---------------------------- 搜索：一个关键字命中表名/表备注/字段名/字段备注 ----------------------------

const keyword = ref('');
const onlyMatched = ref(false);
const normalizedKeyword = computed(() => keyword.value.trim().toLowerCase());

const matches = computed(() => computeTableMatches(props.tables, normalizedKeyword.value));

const matchedTables = computed(() => props.tables.filter((table) => matches.value.has(table.name)));
const matchedColumns = computed(() => Array.from(matches.value.values()).reduce((sum, item) => sum + item.columns.size, 0));

function isTableMatched(name: string): boolean {
    return !!normalizedKeyword.value && matches.value.has(name);
}

function isDimmed(name: string): boolean {
    return !!normalizedKeyword.value && !matches.value.has(name);
}

function isColumnMatched(name: string, columnIdx: number): boolean {
    return !!normalizedKeyword.value && !!matches.value.get(name)?.columns.has(columnIdx);
}

/** 「只看匹配」时只排匹配到的表；默认保留全量并淡出其他卡片，避免卡片凭空消失失去空间感 */
const visibleTables = computed(() => (onlyMatched.value && normalizedKeyword.value ? matchedTables.value : props.tables));

const columnsPerRow = computed(() => columnsPerRowFor(viewWidth.value / scale.value, 0));

const layoutTables = computed(() => layoutTableCards(visibleTables.value, columnsPerRow.value));

const relations = computed(() => computeTableRelations(props.tables, layoutTables.value));

function handleTableClick(name: string) {
    selectedTable.value = name;
    emit('table-click', name);
}

function clearHover() {
    clearTimers();
    hoverCard.value = null;
}
function zoomIn() {
    clearHover();
    scale.value = Math.min(scale.value * 1.2, MAX_SCALE);
}
function zoomOut() {
    clearHover();
    scale.value = Math.max(scale.value / 1.2, MIN_SCALE);
}
function resetView() {
    clearHover();
    scale.value = 1;
    offsetX.value = 0;
    offsetY.value = 0;
}

/**
 * 自动布局：按当前缩放重排，并把视口移回左上角。
 *
 * 这里刻意不改缩放：83 张表要「全部可见」需要缩到 0.1 倍以下，字完全看不清；
 * 而缩小本身已经会让每行排更多列（columnsPerRow 跟着缩放走），所以用户缩一下就是全览效果。
 */
function fitView() {
    clearHover();
    offsetX.value = 0;
    offsetY.value = 0;
}

// ---------------------------- 搜索定位 ----------------------------

let matchCursor = 0;

/** 把某张表移到视口中心（保持当前缩放） */
function centerOn(table: TableDefinition) {
    const positioned = layoutTables.value.find((item) => item.name === table.name);
    if (!positioned) {
        return;
    }
    offsetX.value = positioned.x + CARD_WIDTH / 2 - viewWidth.value / (2 * scale.value);
    offsetY.value = positioned.y + CARD_HEIGHT / 2 - viewHeight.value / (2 * scale.value);
}

/** 回车在匹配结果间循环定位，配合工具栏的匹配计数使用 */
function jumpToNext() {
    const list = matchedTables.value;
    if (!list.length) {
        return;
    }
    const target = list[matchCursor % list.length];
    matchCursor = (matchCursor + 1) % list.length;
    centerOn(target);
}

// ---------------------------- 交互：拖拽平移 + 滚轮 ----------------------------

let panning = false;
let panStartX = 0;
let panStartY = 0;
let panOriginX = 0;
let panOriginY = 0;

/**
 * 在画布空白处按下才平移；按在表节点上是选中，不该挪动画布。
 *
 * 用 pointer + setPointerCapture：拖拽过程中鼠标常常会移出弹窗范围，
 * 捕获后 move/up 仍回到画布，既不会中断平移，也不会在遮罩上合成一次点击把弹窗关掉。
 */
function startPan(e: PointerEvent) {
    if (e.button !== 0) {
        return;
    }
    if (e.target instanceof Element && e.target.closest('.er-diagram__table')) {
        return;
    }
    clearHover();
    panning = true;
    panStartX = e.clientX;
    panStartY = e.clientY;
    panOriginX = offsetX.value;
    panOriginY = offsetY.value;
    canvasRef.value?.setPointerCapture?.(e.pointerId);
    e.preventDefault();
}

function onPan(e: PointerEvent) {
    if (!panning) {
        return;
    }
    // 屏幕像素 → SVG 世界坐标（除以缩放）
    offsetX.value = panOriginX - (e.clientX - panStartX) / scale.value;
    offsetY.value = panOriginY - (e.clientY - panStartY) / scale.value;
}

function endPan(e?: PointerEvent) {
    if (!panning) {
        return;
    }
    panning = false;
    if (e) {
        const canvas = canvasRef.value;
        if (canvas?.hasPointerCapture?.(e.pointerId)) {
            canvas.releasePointerCapture(e.pointerId);
        }
    }
}

/**
 * 滚轮语义与业界一致：
 * - 普通滚轮 → 上下平移
 * - Shift + 滚轮 → 左右平移
 * - Ctrl/⌘ + 滚轮 → 以鼠标位置为中心缩放
 */
function handleWheel(e: WheelEvent) {
    e.preventDefault();
    clearHover();
    if (e.ctrlKey || e.metaKey) {
        const canvas = canvasRef.value;
        if (!canvas) {
            return;
        }
        const rect = canvas.getBoundingClientRect();
        const ratioX = (e.clientX - rect.left) / rect.width;
        const ratioY = (e.clientY - rect.top) / rect.height;
        const beforeW = viewWidth.value / scale.value;
        const beforeH = viewHeight.value / scale.value;
        const worldX = offsetX.value + ratioX * beforeW;
        const worldY = offsetY.value + ratioY * beforeH;
        const factor = e.deltaY < 0 ? 1.1 : 1 / 1.1;
        scale.value = Math.min(Math.max(scale.value * factor, MIN_SCALE), MAX_SCALE);
        const afterW = viewWidth.value / scale.value;
        const afterH = viewHeight.value / scale.value;
        offsetX.value = worldX - ratioX * afterW;
        offsetY.value = worldY - ratioY * afterH;
        return;
    }
    const step = e.deltaY / scale.value;
    if (e.shiftKey) {
        offsetX.value += step;
    } else {
        offsetY.value += step;
    }
}

// ---------------------------- 尺寸同步 ----------------------------

let resizeObserver: ResizeObserver | null = null;

function syncCanvasSize() {
    const canvas = canvasRef.value;
    if (!canvas) {
        return;
    }
    viewWidth.value = Math.max(canvas.clientWidth, 320);
    viewHeight.value = Math.max(canvas.clientHeight, 240);
}

onMounted(() => {
    syncCanvasSize();
    if (typeof ResizeObserver !== 'undefined' && canvasRef.value) {
        resizeObserver = new ResizeObserver(syncCanvasSize);
        resizeObserver.observe(canvasRef.value);
    }
});

onBeforeUnmount(() => {
    resizeObserver?.disconnect();
    clearTimers();
    panning = false;
});
</script>

<style scoped>
.er-diagram {
  display: flex;
  flex-direction: column;
  height: 100%;
  border: 1px solid var(--el-border-color-light);
  border-radius: 4px;
  overflow: hidden;
}
.er-diagram__toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  background: var(--el-fill-color-light);
  border-bottom: 1px solid var(--el-border-color-light);
}
.er-diagram__search {
  width: 230px;
}
.er-diagram__count {
  font-size: var(--font-size-xs);
  color: var(--app-color-warning-readable);
  white-space: nowrap;
}
.er-diagram__hint {
  margin-left: auto;
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
}
.er-diagram__canvas {
  position: relative;
  flex: 1;
  overflow: hidden;
  background: var(--el-fill-color-light);
  cursor: grab;
  user-select: none;
  touch-action: none;
}
.er-diagram__canvas:active {
  cursor: grabbing;
}
.er-diagram__popover {
  position: absolute;
  z-index: 10;
  max-height: 360px;
  overflow: auto;
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--el-border-color-light);
  border-radius: var(--el-border-radius-base);
  box-shadow: var(--shadow-overlay-lift);
  pointer-events: auto;
  overscroll-behavior: contain;
}
.er-diagram__popover-title {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  font-size: var(--font-size-xs);
  font-weight: 600;
  color: var(--el-text-color-primary);
  background: var(--el-fill-color-light);
  border-bottom: 1px solid var(--el-border-color-light);
}
.er-diagram__popover-more {
  flex: none;
  font-size: var(--font-size-xs);
  font-weight: 400;
  color: var(--app-color-warning-readable);
}
.er-diagram__popover-tablecomment {
  overflow: hidden;
  padding: 5px 10px;
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
  text-overflow: ellipsis;
  white-space: nowrap;
  border-bottom: 1px dashed var(--el-border-color-lighter);
}
.er-diagram__popover-body {
  padding: 3px 0;
}
.er-diagram__popover-row {
  display: grid;
  grid-template-columns: 128px 78px 1fr;
  gap: 8px;
  padding: 3px 10px;
  font-size: var(--font-size-xs);
  line-height: 16px;
}
.er-diagram__popover-name {
  overflow: hidden;
  color: var(--el-text-color-primary);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.er-diagram__popover-type {
  overflow: hidden;
  color: var(--app-text-meta);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.er-diagram__popover-desc {
  overflow: hidden;
  color: var(--app-text-meta);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.er-diagram__empty {
  position: absolute;
  top: 16px;
  left: 50%;
  transform: translateX(-50%);
  padding: 6px 12px;
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--el-border-color-light);
  border-radius: var(--el-border-radius-base);
}
.er-diagram__table {
  cursor: pointer;
}
/* SVG presentation attribute 不吃 var()，卡片/文字配色统一走 class + 主题变量，明暗两主题自动适配 */
.er-diagram__card {
  fill: var(--el-bg-color-overlay);
  stroke: var(--el-border-color);
}
.er-diagram__card-title {
  fill: var(--el-color-white);
}
.er-diagram__card-comment {
  fill: color-mix(in srgb, var(--el-color-white) 85%, var(--el-color-primary));
}
.er-diagram__type,
.er-diagram__comment,
.er-diagram__more {
  fill: var(--app-text-meta);
}
.er-diagram__table:hover {
  filter: brightness(0.97);
}
.er-diagram__table.is-selected rect:first-of-type {
  stroke: var(--el-color-primary);
  stroke-width: 2;
}
.er-diagram__table.is-matched rect:first-of-type {
  stroke: var(--el-color-warning);
  stroke-width: 2;
}
.er-diagram__table.is-dimmed {
  opacity: 0.2;
}
</style>
