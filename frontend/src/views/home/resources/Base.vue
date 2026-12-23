<template>
    <!-- 加载中：与资源卡同尺寸的骨架，保持既有 4×2 槽位不跳动 -->
    <div v-if="!state.initialized && !state.failed" class="resource-tile is-skeleton" aria-hidden="true">
        <span class="skeleton-block skeleton-block--label"></span>
        <span class="resource-tile__stats">
            <span class="skeleton-block skeleton-block--icon"></span>
            <span class="skeleton-block skeleton-block--value"></span>
        </span>
    </div>

    <!-- 加载失败：失败不是 0，不能藏起来；点卡片原样重试 -->
    <button v-else-if="state.failed" type="button" class="resource-tile is-failed" :style="{ '--tile-color': resourceColor }" @click="reload">
        <span class="resource-tile__label">{{ $t(labelKey) }}</span>
        <span class="resource-tile__stats">
            <span class="resource-tile__icon">
                <SvgIcon :size="16" :name="resourceIcon" />
            </span>
            <span class="resource-tile__value resource-tile__value--failed">--</span>
        </span>
        <span class="resource-tile__failed-hint">{{ $t('home.resourceLoadFailed') }}</span>
    </button>

    <!-- 0 个资源不占位：全部类型为空时由首页渲染接入引导 -->
    <el-popover v-else-if="state.total > 0" placement="bottom" :width="650" trigger="hover" :show-after="300">
        <template #reference>
            <div class="resource-tile" :style="{ '--tile-color': resourceColor }" role="button" tabindex="0" @click="onCardClick" @keydown.enter="onCardClick">
                <span class="resource-tile__head">
                    <span class="resource-tile__label">{{ $t(labelKey) }}</span>
                    <!-- 类型自持的健康/状态摘要：放在标签行右侧，不新增第三行以免撑破 4×2 网格 -->
                    <span v-if="summary" class="resource-tile__summary" :data-tone="summary.tone">{{ summary.text }}</span>
                </span>
                <span class="resource-tile__stats">
                    <span class="resource-tile__icon">
                        <SvgIcon :size="16" :name="resourceIcon" />
                    </span>
                    <span class="resource-tile__value">{{ state.total }}</span>
                </span>
            </div>
        </template>

        <!-- 资源悬浮展示 -->
        <div class="resource-popover">
            <div class="flex justify-between items-center mb-3 pb-2 border-b border-(--el-border-color-lighter) font-medium text-sm">
                <span>{{ $t(labelKey) }}</span>
                <span class="text-muted-foreground">({{ state.total }})</span>
            </div>

            <el-scrollbar ref="scrollbarRef" :max-height="180" @scroll="handleScroll">
                <div v-loading="state.loading" class="min-w-0">
                    <div class="grid grid-cols-2 gap-2.5">
                        <!-- flex 容器 + 卡片 h-full：同一行的资源卡统一撑满行高，避免离线实例（无监控行）比别人矮一截 -->
                        <div v-for="resource in resources" :key="resource.code" class="min-w-0 flex" @click="navigateToResource(resource)">
                            <!-- 默认项即「新架构通用渲染」：类型图标（有子类型解析器则用之，如 db 方言）+ 名称 + 统一地址 + 备注，与资源列表行同源 -->
                            <slot name="item" :resource="resource">
                                <div class="resource-item-card">
                                    <div class="flex items-center justify-between gap-2">
                                        <div class="flex items-center gap-1.5 font-medium text-sm text-[var(--el-text-color-primary)] flex-1 min-w-0">
                                            <SvgIcon :name="itemIconOf(resource)" :size="16" />
                                            <span class="overflow-hidden text-ellipsis whitespace-nowrap">{{ resource.name || resource.code }}</span>
                                        </div>
                                    </div>
                                    <div class="flex flex-col gap-1.5 text-xs text-[var(--el-text-color-secondary)]">
                                        <div class="font-['Courier_New',monospace]">{{ addrTextOf(resource) }}</div>
                                        <div v-if="resource.remark" class="overflow-hidden text-ellipsis whitespace-nowrap text-xs">{{ resource.remark }}</div>
                                    </div>
                                </div>
                            </slot>
                        </div>
                    </div>

                    <!-- 加载更多提示 -->
                    <div v-if="state.hasMore" class="text-center py-3 text-xs text-muted-foreground">
                        <span class="italic">{{ $t('home.loadMore') }}</span>
                    </div>
                    <div v-else-if="resources.length > 0" class="text-center py-3 text-xs text-muted-foreground">
                        <span class="italic">{{ $t('home.loadedAll') }}</span>
                    </div>
                </div>
            </el-scrollbar>
        </div>
    </el-popover>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import { openResourceWorkspace, resourceApi, variantIconOf } from '@/views/ops/resource';
import { canOpenResourceWorkspace } from './entry';
import { addrTextOf } from '@/views/ops/resource/model/schema';
import { RESOURCE_TYPE_META_BY_VALUE } from '@/common/resourceTypes.generated';
import type { ResourceVO } from '@/views/ops/resource';
import type { ElScrollbar } from 'element-plus';
import { computed, onMounted, reactive, ref, shallowRef, watch } from 'vue';

/**
 * 资源概览卡基座（所有资源类型共用）：统一走 /resources 分页接口按 type 取数，
 * 表头文案/图标/配色与默认悬浮项均由资源类型中心元数据推导，新增一类资源无需新建包装组件
 * （只需在 manifest 登记类型；要展示运行态等专属信息才在 resources/index.ts 注册增强卡）。
 */
const props = defineProps<{
    /** 统一资源类型数值（RESOURCE_TYPE_META.value）：表头元数据与取数都由它推导 */
    resourceType: number;
    /**
     * tile 标签行右侧的一句话摘要（如机器健康结论）。
     * 由具体增强卡自行计算并传入，Base 不认识任何类型：不传就是原样。
     */
    summary?: { text: string; tone: 'ok' | 'warn' | 'bad' | 'muted' };
    /**
     * 宿主刷新信号：递增即重取。父级无需持有子实例引用调 reload（低耦合）；
     * 通用卡由首页直接传入，增强卡（Machine/Database）需像 resourceType 一样把它转发给 Base。
     */
    refreshNonce?: number;
    /**
     * 类型专属资源图标覆盖（如首页 db 卡的方言图标）：缺省走子类型图标解析器再回落类型图标。
     * 由增强卡按需传入，Base 不认识任何具体类型。
     */
    iconOf?: (resource: ResourceVO) => string | undefined;
}>();

// 表头元数据单一真源：类型中心元数据（contractgen 生成），不再由各包装组件重复传 label/icon/color
const resourceMeta = computed(() => RESOURCE_TYPE_META_BY_VALUE[props.resourceType]);
const labelKey = computed(() => resourceMeta.value?.labelKey ?? '');
const resourceIcon = computed(() => resourceMeta.value?.icon || 'Collection');
const resourceColor = computed(() => resourceMeta.value?.iconColor || 'var(--el-color-primary)');
// 悬浮项图标：类型专属覆盖优先，其次子类型解析器（如 db 方言图标），最后回落类型图标（与统一列表地址列同一取源）
const itemIconOf = (resource: ResourceVO) => props.iconOf?.(resource) || variantIconOf(props.resourceType, resource.variant) || resourceIcon.value;

const emit = defineEmits<{
    /** 总数变化：首页据此汇总「资源总数」，避免另发一轮只取 total 的请求 */
    (e: 'loaded', total: number): void;
    /** 加载失败：首页据此区分「0 个资源」与「没取到」，失败类型不得被当作 0 隐藏 */
    (e: 'failed'): void;
}>();

// 没有资源工作区入口时不跳转（基础码或 /my-resource 菜单任一命中）
const canOpenResource = canOpenResourceWorkspace();

const scrollbarRef = ref<InstanceType<typeof ElScrollbar>>();

// 资源列表（shallowRef 避免深层解包，列表始终整体替换）
const resources = shallowRef<ResourceVO[]>([]);

// 内部状态
const state = reactive({
    currentPage: 1,
    pageSize: 6,
    loading: false,
    hasMore: true,
    total: 0,
    initialized: false,
    failed: false,
});

onMounted(() => {
    initLoad();
});

// 失败返回 null 而不是假装 { total: 0 }：否则失败会被当成「没有资源」隐藏掉
// 请求代际号：刷新/加载更多并发时只允许最新请求落库并结束 loading
let requestSeq = 0;
const fetchData = async (pageNum: number, seq: number) => {
    state.loading = true;
    try {
        const res = await resourceApi.page.request({ type: props.resourceType, pageSize: state.pageSize, pageNum });
        return seq === requestSeq ? res : null;
    } catch (error) {
        console.error(`Failed to load resource type ${props.resourceType}:`, error);
        return null;
    } finally {
        if (seq === requestSeq) {
            state.loading = false;
        }
    }
};

// 初始化加载数据
const initLoad = async () => {
    if (state.initialized) return;
    const seq = ++requestSeq;
    const res = await fetchData(1, seq);
    if (seq !== requestSeq) return;
    if (!res) {
        state.failed = true;
        emit('failed');
        return;
    }
    const items = res.list || [];

    state.failed = false;
    state.total = res.total;
    resources.value = items.slice(0, state.pageSize);
    state.hasMore = resources.value.length < state.total;
    state.initialized = true;
    emit('loaded', state.total);
};

// 加载更多数据
const loadMore = async () => {
    if (state.loading || !state.hasMore) return;

    const seq = ++requestSeq;
    const nextPage = state.currentPage + 1;
    const res = await fetchData(nextPage, seq);
    if (seq !== requestSeq || !res) return;

    const newItems = res.list || [];
    resources.value = [...resources.value, ...newItems];
    state.currentPage = nextPage;
    state.total = res.total;
    state.hasMore = resources.value.length < res.total;
    emit('loaded', res.total);
};

// 处理滚动
const handleScroll = () => {
    if (!scrollbarRef.value) return;

    const wrapRef = scrollbarRef.value?.wrapRef;
    if (!wrapRef) return;

    // 滚动到底部时加载更多
    if (wrapRef.scrollHeight - wrapRef.scrollTop - wrapRef.clientHeight < 20) {
        void loadMore();
    }
};

// 跳转到资源工作区：与统一列表的运行期动作共用 openResourceWorkspace（含树定位）。
// codePath 直接取列表 VO 的 tags[0]，与 tag-trees/query 返回的 codePath 同串（实测等价），不再多打一次接口
const navigateToResource = (resource: ResourceVO) => {
    if (!canOpenResource) {
        return;
    }
    void openResourceWorkspace(resource.tags?.[0]);
};

// 点击卡片
const onCardClick = () => {
    const first = resources.value[0];
    if (first) {
        navigateToResource(first);
    }
};

/** 刷新：重置分页后重新拉取（含总数） */
const reload = async () => {
    state.currentPage = 1;
    state.hasMore = true;
    state.initialized = false;
    state.failed = false;
    await initLoad();
};

// 监听宿主刷新信号：首次不触发（非 immediate），仅在 nonce 真正变化时重取
watch(
    () => props.refreshNonce,
    (nonce, prev) => {
        if (prev !== undefined && nonce !== prev) void reload();
    }
);
</script>

<style scoped>
.resource-tile {
  --tile-color: var(--el-color-primary);
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 14px;
  background: var(--el-fill-color-lighter);
  cursor: pointer;
  transition: border-color 0.2s var(--ease-out-quart), background-color 0.2s var(--ease-out-quart), transform 0.2s var(--ease-out-quart);
}
/** 标签行：左类型名 + 右摘要（同一行，tile 高度不随摘要增减变化） */
.resource-tile__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
}
.resource-tile__summary {
  font-size: var(--font-size-xs);
  line-height: 1.4;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
/* 文案色走可读档（明暗自适应），不用组件库原始语义色：小字号色块对比度不足 */
.resource-tile__summary[data-tone='ok'] {
  color: var(--app-color-success-readable);
}
.resource-tile__summary[data-tone='warn'] {
  color: var(--app-color-warning-readable);
}
.resource-tile__summary[data-tone='bad'] {
  color: var(--app-color-danger-readable);
}
.resource-tile__summary[data-tone='muted'] {
  color: var(--app-text-meta);
}
.resource-tile:hover {
  transform: translateY(-1px);
  border-color: color-mix(in srgb, var(--tile-color) 38%, var(--el-border-color-lighter));
  background: color-mix(in srgb, var(--tile-color) 7%, var(--el-fill-color-lighter));
}
.resource-tile:focus-visible {
  outline: 2px solid var(--tile-color);
  outline-offset: 2px;
}
.resource-tile.is-skeleton {
  cursor: default;
  pointer-events: none;
}
.is-skeleton .skeleton-block {
  display: block;
  border-radius: 6px;
  background: var(--el-fill-color);
  animation: tile-pulse 1.2s var(--ease-pulse) infinite;
}
.skeleton-block--label {
  width: 56%;
  height: 14px;
}
.skeleton-block--icon {
  width: 32px;
  height: 32px;
  border-radius: 10px;
}
.skeleton-block--value {
  width: 28px;
  height: 22px;
}

/* 失败卡：虚线边强调可重试，点击整卡原样重拉 */
.resource-tile.is-failed {
  width: 100%;
  font: inherit;
  text-align: left;
  color: inherit;
  cursor: pointer;
  border-style: dashed;
  border-color: color-mix(in srgb, var(--el-color-danger) 45%, var(--el-border-color-lighter));
}
.resource-tile.is-failed:hover {
  transform: none;
  border-color: var(--el-color-danger);
  background: color-mix(in srgb, var(--el-color-danger) 6%, var(--el-fill-color-lighter));
}
.resource-tile.is-failed:focus-visible {
  outline: 2px solid var(--el-color-danger);
  outline-offset: 2px;
}
.resource-tile__value--failed {
  color: var(--app-text-meta);
}
.resource-tile__failed-hint {
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
}

/* 名称独占一行：6/12 宽度下 4 列卡片只有 130-220px，横向排布会把 Elasticsearch 这类长名截断 */
.resource-tile__label {
  font-size: var(--font-size-sm);
  font-weight: 500;
  color: var(--el-text-color-regular);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.resource-tile__stats {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.resource-tile__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 32px;
  height: 32px;
  border-radius: 10px;
  color: var(--tile-color);
  background: color-mix(in srgb, var(--tile-color) 14%, transparent);
}

.resource-tile__value {
  font-size: var(--font-size-2xl);
  font-weight: 700;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
  color: var(--el-text-color-primary);
}

@keyframes tile-pulse {
  0%, 100% {
    opacity: 0.45;
  }
  50% {
    opacity: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .resource-tile:hover {
    transform: none;
  }
  .is-skeleton .skeleton-block {
    animation: none;
  }
}
</style>

<style>
/* 悬浮列表资源卡 chrome 单源：8 个资源包装组件共用，改一处全站生效。
   插槽内容属消费者作用域，scoped 压不到，故入 components 层；
   数值为迁移前真机实测的像素等价值（根字号 14px 下 rem 档位的实际渲染值） */
@layer components {
  .resource-item-card {
    display: flex;
    flex-direction: column;
    gap: 7px;
    height: 100%;
    width: 100%;
    min-width: 0;
    max-width: 100%;
    box-sizing: border-box;
    padding: 8.75px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6.75px;
    background: var(--el-bg-color);
    cursor: pointer;
    /* 只过渡 hover 实际变化的三个属性，缓动走全站单源 token */
    transition:
      border-color 0.2s var(--ease-out-quart),
      background-color 0.2s var(--ease-out-quart),
      box-shadow 0.2s var(--ease-out-quart);
  }
  .resource-item-card:hover {
    border-color: var(--el-color-primary-light-7);
    background: var(--el-fill-color-light);
    box-shadow: var(--shadow-hover-lift);
  }
}
</style>
