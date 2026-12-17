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
        <span class="resource-tile__label">{{ resourceLabel }}</span>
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
                <span class="resource-tile__label">{{ resourceLabel }}</span>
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
                <span>{{ resourceLabel }}</span>
                <span class="text-muted-foreground">({{ state.total }})</span>
            </div>

            <el-scrollbar ref="scrollbarRef" :max-height="180" @scroll="handleScroll">
                <div v-loading="state.loading" class="min-w-0">
                    <div class="grid grid-cols-2 gap-2.5">
                        <!-- flex 容器 + 卡片 h-full：同一行的资源卡统一撑满行高，避免离线实例（无监控行）比别人矮一截 -->
                        <div v-for="resource in resources" :key="resource.id" class="min-w-0 flex" @click="navigateToResource(resource)">
                            <slot name="item" :resource="resource"></slot>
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

<script lang="ts" setup generic="T extends { id: number; code?: string; name?: string }">
import SvgIcon from '@/components/svg-icon/index.vue';
import { hasPerm } from '@/components/auth/auth';
import { useAutoOpenResource } from '@/store/autoOpenResource';
import { tagApi } from '@/views/ops/tag/api';
import type { ElScrollbar } from 'element-plus';
import { onMounted, reactive, ref, shallowRef } from 'vue';
import { useRouter } from 'vue-router';

/** 资源列表请求方法（方法声明，参数双变兼容各 Api 实例） */
interface ApiMethod<R> {
    request(param?: Record<string, unknown>): Promise<{ list: R[]; total: number }>;
}

const props = defineProps<{
    resourceLabel: string;
    resourceIcon: string;
    resourceColor: string;
    apiMethod: ApiMethod<T>;
}>();

const emit = defineEmits<{
    /** 总数变化：首页据此汇总「资源总数」，避免另发一轮只取 total 的请求 */
    (e: 'loaded', total: number): void;
    /** 加载失败：首页据此区分「0 个资源」与「没取到」，失败类型不得被当作 0 隐藏 */
    (e: 'failed'): void;
}>();

const router = useRouter();

// 没有资源页基础权限时，资源卡仍可悬浮查看列表，但点击不跳转
const canOpenResource = hasPerm('resource:base');

const scrollbarRef = ref<InstanceType<typeof ElScrollbar>>();

// 资源列表（shallowRef 避免泛型深层解包，列表始终整体替换）
const resources = shallowRef<T[]>([]);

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
const fetchData = async (pageNum: number) => {
    try {
        state.loading = true;
        return await props.apiMethod.request({ pageSize: state.pageSize, pageNum });
    } catch (error) {
        console.error(`Failed to load ${props.resourceLabel}:`, error);
        return null;
    } finally {
        state.loading = false;
    }
};

// 初始化加载数据
const initLoad = async () => {
    if (state.initialized) return;
    const res = await fetchData(1);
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

    const nextPage = state.currentPage + 1;
    const res = await fetchData(nextPage);
    if (!res) return;

    const newItems = res.list || [];
    resources.value = [...resources.value, ...newItems];
    state.currentPage = nextPage;
    state.hasMore = resources.value.length < res.total;
    emit('loaded', state.total);
};

// 处理滚动
const handleScroll = () => {
    if (!scrollbarRef.value) return;

    const wrapRef = scrollbarRef.value?.wrapRef;
    if (!wrapRef) return;

    // 滚动到底部时加载更多
    if (wrapRef.scrollHeight - wrapRef.scrollTop - wrapRef.clientHeight < 20) {
        loadMore();
    }
};

// 跳转到资源
const navigateToResource = async (resource: T) => {
    if (!canOpenResource) {
        return;
    }
    const tagResources = await tagApi.listByQuery.request({ codes: resource?.code });
    useAutoOpenResource().setCodePath(tagResources?.[0]?.codePath);
    router.push({ path: '/my-resource' });
};

// 点击卡片
const onCardClick = () => {
    const first = resources.value[0];
    if (first) {
        navigateToResource(first);
    }
};

/** 首页刷新：重置分页后重新拉取（含总数），供父级通过模板引用统一驱动 */
const reload = async () => {
    state.currentPage = 1;
    state.hasMore = true;
    state.initialized = false;
    state.failed = false;
    await initLoad();
};

// 暴露方法给父组件
defineExpose({
    initLoad,
    reload,
    state,
});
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
