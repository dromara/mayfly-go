<template>
    <div class="layout-navbars-tagsview" :class="{ 'layout-navbars-tagsview-shadow': themeConfig.layout === 'classic' }">
        <el-scrollbar ref="scrollbarRef" @wheel.prevent="onHandleScroll">
            <ul class="layout-navbars-tagsview-ul">
                <li
                    v-for="(v, k) in tagsViews"
                    :key="v.path"
                    class="layout-navbars-tagsview-ul-li"
                    :data-name="v.name"
                    :class="{ 'is-active': isActive(v) }"
                    @contextmenu.prevent="onContextmenu(v, $event)"
                    @click="onTagsClick(v, k)"
                    :ref="
                        (el) => {
                            if (el) tagsRefs[k] = el as HTMLElement;
                        }
                    "
                >
                    <SvgIcon :name="v.icon" class="layout-navbars-tagsview-ul-li-iconfont" v-if="themeConfig.isTagsviewIcon" />
                    <span>{{ $t(v.title) }}</span>

                    <SvgIcon
                        v-if="isActive(v)"
                        name="RefreshRight"
                        class="text-base! layout-navbars-tagsview-ul-li-icon layout-navbars-tagsview-ul-li-refresh"
                        @click.stop="refreshCurrentTagsView($route.fullPath)"
                    />
                    <span v-if="!v.isAffix" class="layout-navbars-tagsview-ul-li-close-wrap" @click.stop="closeCurrentTagsView(v.path)">
                        <SvgIcon name="Close" class="text-base! layout-navbars-tagsview-ul-li-close-icon" />
                    </span>
                </li>
            </ul>
        </el-scrollbar>
        <Contextmenu :items="state.contextmenu.items" :dropdown="state.contextmenu.dropdown" ref="contextmenuRef" />
    </div>
</template>

<script lang="ts" setup name="layoutTagsView">
import { reactive, onMounted, ref, nextTick, onBeforeUpdate, onBeforeUnmount, watch, useTemplateRef } from 'vue';
import { useRoute, useRouter, onBeforeRouteUpdate, type RouteLocationNormalized } from 'vue-router';
import { storeToRefs } from 'pinia';
import { useThemeConfig } from '@/store/themeConfig';
import Sortable from 'sortablejs';
import { Contextmenu, ContextmenuItem } from '@/components/contextmenu';
import { getTagViews, setTagViews, removeTagViews } from '@/common/utils/storage';
import { useTagsViews } from '@/store/tagsViews';
import { useKeepALiveNames } from '@/store/keepAliveNames';
import { useRoutesList } from '@/store/routesList';

interface ScrollbarExpose {
    update?: () => void;
    $refs?: { wrapRef?: HTMLElement };
    wrapRef?: HTMLElement;
}

const tagsRefs = ref<HTMLElement[]>([]);
const scrollbarRef = useTemplateRef<ScrollbarExpose>('scrollbarRef');
const contextmenuRef = ref();

const { themeConfig } = storeToRefs(useThemeConfig());
const { tagsViews } = storeToRefs(useTagsViews());
const { routesList } = storeToRefs(useRoutesList());

const keepAliveNamesStores = useKeepALiveNames();

const route = useRoute();
const router = useRouter();

const contextmenuItems = [
    new ContextmenuItem(0, 'layout.tagsView.refresh').withIcon('RefreshRight').withOnClick((data: unknown) => {
        const d = data as TagsView;
        // path为fullPath
        let { path } = d;
        let currentTag = tagsViews.value.find((v: TagsView) => v.path === path);
        refreshCurrentTagsView(path);
        router.push({ path, query: currentTag?.query });
    }),

    new ContextmenuItem(1, 'layout.tagsView.close').withIcon('Close').withOnClick((data: unknown) => closeCurrentTagsView((data as TagsView).path)),

    new ContextmenuItem(2, 'layout.tagsView.closeOther').withIcon('CircleClose').withOnClick((data: unknown) => {
        const d = data as TagsView;
        let { path } = d;
        let currentTag = tagsViews.value.find((v: TagsView) => v.path === path);
        router.push({ path, query: currentTag?.query });
        closeOtherTagsView(path);
    }),

    new ContextmenuItem(3, 'layout.tagsView.closeAll').withIcon('FolderDelete').withOnClick((data: unknown) => closeAllTagsView((data as TagsView).path)),

    new ContextmenuItem(4, 'layout.tagsView.fullscreen').withIcon('full-screen').withOnClick((data: unknown) => openCurrenFullscreen((data as TagsView).path)),
];

const state = reactive({
    routePath: route.fullPath,
    // dropdown: { x: '', y: '' },
    tagsRefsIndex: 0,
    sortable: null as Sortable | null,
    contextmenu: {
        items: contextmenuItems,
        dropdown: { x: 0, y: 0 },
    },
});

// 存储 tagsViewList 到浏览器临时缓存中，页面刷新时，保留记录
const addBrowserSetSession = (tagsViewList: Array<object>) => {
    setTagViews(tagsViewList);
};

/** 递归收集菜单路由里配置为固定的页签（isAffix 且未隐藏） */
const collectAffixTags = (routes: RouteItem[], result: TagsView[] = []): TagsView[] => {
    for (const r of routes) {
        if (r.meta?.isAffix && !r.meta?.isHide) {
            result.push({
                path: r.path,
                name: r.name as string,
                query: {},
                title: r.meta.title as string,
                icon: r.meta.icon as string,
                isAffix: true,
                isKeepAlive: r.meta.isKeepAlive as boolean,
            });
        }
        if (r.children?.length) {
            collectAffixTags(r.children, result);
        }
    }
    return result;
};

// 获取 tagsViewRoutes 列表
const getTagsViewRoutes = () => {
    state.routePath = route.fullPath;
    tagsViews.value = [];
    if (!themeConfig.value.isCacheTagsView) {
        removeTagViews();
    }
    initTagsView();
};
// 获取路由信息：如果是设置了固定的（isAffix），进行初始化显示
const initTagsView = () => {
    const tagViews = getTagViews();
    if (tagViews && themeConfig.value.isCacheTagsView) {
        tagsViews.value = tagViews as TagsView[];
    } else {
        // 固定页签来自菜单路由，而不是遍历已被清空的 tagsViews（旧实现恒为空，isAffix 永远初始化不出来）
        const affixTags = collectAffixTags(routesList.value);
        tagsViews.value = affixTags;
        affixTags.forEach((v) => {
            void keepAliveNamesStores.addCachedView(v);
        });
    }
    // 页面刷新直达某地址时，缓存里可能还没有当前页签，始终补一次
    addTagsView(route.fullPath);
    addBrowserSetSession(tagsViews.value);
    // 初始化当前元素(li)的下标
    setTagsRefsIndex(route.fullPath);
    // 添加初始化横向滚动条移动到对应位置
    tagsViewmoveToCurrentTag();
};

// 1、添加 tagsView：未设置隐藏（isHide）也添加到在 tagsView 中
// path为fullPath
const addTagsView = (path: string, to: RouteLocationNormalized | null = null, tagViewIndex: number = -1) => {
    const target = to ?? route;
    if (tagsViews.value.some((tv: TagsView) => tv.path === path)) {
        return;
    }

    const tagView: TagsView = {
        path: path,
        name: target.name as string,
        query: target.query as TagsView['query'],
        title: target.meta.title as string,
        icon: target.meta.icon as string,
        isAffix: target.meta.isAffix as boolean,
        isKeepAlive: target.meta.isKeepAlive as boolean,
    };

    if (tagViewIndex != -1) {
        tagsViews.value.splice(tagViewIndex + 1, 0, tagView);
    } else {
        tagsViews.value.push(tagView);
    }
    void keepAliveNamesStores.addCachedView(tagView);
    addBrowserSetSession(tagsViews.value);
};

// 2、刷新当前 tagsView：
// path为fullPath
const refreshCurrentTagsView = async (path: string) => {
    const item = getTagsView(path);
    if (!item) return;
    await keepAliveNamesStores.delCachedView(item);
    await keepAliveNamesStores.addCachedView(item);
    useTagsViews().setCurrentRefreshPath(path);
};

const getTagsView = (path: string) => {
    return tagsViews.value.find((v: TagsView) => v.path === path);
};

// 3、关闭当前 tagsView：如果是设置了固定的（isAffix），不可以关闭
// path为fullPath
const closeCurrentTagsView = (path: string) => {
    const index = tagsViews.value.findIndex((v: TagsView) => v.path === path);
    if (index === -1) return;
    const target = tagsViews.value[index];
    if (target.isAffix) return;
    void keepAliveNamesStores.delCachedView(target);
    tagsViews.value.splice(index, 1);
    addBrowserSetSession(tagsViews.value);
    setTimeout(() => {
        if (state.routePath !== path) {
            return;
        }
        const next = tagsViews.value[index] ?? tagsViews.value[index - 1];
        if (next) {
            router.push({ path: next.path, query: next.query });
        } else {
            router.push({ path: '/' });
        }
    }, 0);
};

// 4、关闭其它 tagsView：如果是设置了固定的（isAffix），不进行关闭
const closeOtherTagsView = (path: string) => {
    const current = getTagsView(path);
    const affixTags = tagsViews.value.filter((v: TagsView) => v.isAffix && !v.isHide).map((v) => ({ ...v }));
    const kept = current && !current.isAffix ? [...affixTags.filter((v) => v.path !== current.path), { ...current }] : affixTags;
    tagsViews.value = kept;
    keepAliveNamesStores.delAllCachedViews();
    kept.forEach((v) => {
        void keepAliveNamesStores.addCachedView(v);
    });
    addBrowserSetSession(tagsViews.value);
};

// 5、关闭全部 tagsView：如果是设置了固定的（isAffix），不进行关闭
const closeAllTagsView = (path: string) => {
    const affixTags = tagsViews.value.filter((v: TagsView) => v.isAffix && !v.isHide).map((v) => ({ ...v }));
    tagsViews.value = affixTags;
    keepAliveNamesStores.delAllCachedViews();
    affixTags.forEach((v) => {
        void keepAliveNamesStores.addCachedView(v);
    });
    if (path && affixTags.some((v: TagsView) => v.path === path)) {
        router.push({ path, query: route.query });
    } else if (affixTags.length > 0) {
        router.push({ path: affixTags[0].path, query: affixTags[0].query });
    } else {
        router.push({ path: '/' });
    }
    addBrowserSetSession(tagsViews.value);
};
// 6、开启当前页面全屏
const openCurrenFullscreen = (path: string) => {
    const item = tagsViews.value.find((v: TagsView) => v.path === path);
    nextTick(() => {
        router.push({ path, query: item?.query });
        const element = document.querySelector('.layout-main');
        if (element && document.fullscreenEnabled) {
            element.requestFullscreen().catch(() => {
                // 浏览器拒绝全屏时保持当前页面，不产生未处理 Promise 拒绝
            });
        }
    });
};

// 判断页面高亮
const isActive = (tagView: TagsView) => {
    return tagView.path === state.routePath;
};
// 右键点击时：传 x,y 坐标值到子组件中（props）
const onContextmenu = (v: TagsView, e: MouseEvent) => {
    const { clientX, clientY } = e;
    state.contextmenu.dropdown.x = clientX;
    state.contextmenu.dropdown.y = clientY;
    contextmenuRef.value?.openContextmenu(v);
};
// 当前的 tagsView 项点击时
const onTagsClick = (v: TagsView, k: number) => {
    state.routePath = v.path;
    state.tagsRefsIndex = k;
    void router.push({ path: v.path, query: v.query });
};

const getScrollbarWrap = (): HTMLElement | null => {
    const scrollbar = scrollbarRef.value;
    return scrollbar?.$refs?.wrapRef ?? scrollbar?.wrapRef ?? null;
};

// 更新滚动条显示
const updateScrollbar = () => {
    scrollbarRef.value?.update?.();
};
// 鼠标滚轮滚动
const onHandleScroll = (e: WheelEvent) => {
    const wrapRef = getScrollbarWrap();
    if (!wrapRef) return;
    const delta = (e as WheelEvent & { wheelDelta?: number }).wheelDelta ?? -e.deltaY;
    wrapRef.scrollLeft += delta / 4;
};
// tagsView 横向滚动
const tagsViewmoveToCurrentTag = () => {
    nextTick(() => {
        if (tagsRefs.value.length <= 0) return;
        const liDom = tagsRefs.value[state.tagsRefsIndex];
        const liIndex = state.tagsRefsIndex;
        const liLength = tagsRefs.value.length;
        const liFirst = tagsRefs.value[0];
        const liLast = tagsRefs.value[liLength - 1];
        const wrapRef = getScrollbarWrap();
        if (!liDom || !wrapRef) return;
        const scrollS = wrapRef.scrollWidth;
        const offsetW = wrapRef.offsetWidth;
        const scrollL = wrapRef.scrollLeft;
        const liPrevTag = tagsRefs.value[liIndex - 1];
        const liNextTag = tagsRefs.value[liIndex + 1];
        if (liDom === liFirst) {
            wrapRef.scrollLeft = 0;
        } else if (liDom === liLast) {
            wrapRef.scrollLeft = scrollS - offsetW;
        } else {
            const beforePrevL = liPrevTag ? liPrevTag.offsetLeft - 5 : liFirst.offsetLeft - 5;
            const afterNextL = liNextTag ? liNextTag.offsetLeft + liNextTag.offsetWidth + 5 : liLast.offsetLeft + liLast.offsetWidth + 5;
            if (afterNextL > scrollL + offsetW) {
                wrapRef.scrollLeft = afterNextL - offsetW;
            } else if (beforePrevL < scrollL) {
                wrapRef.scrollLeft = beforePrevL;
            }
        }
        // 更新滚动条，防止不出现
        updateScrollbar();
    });
};
// 获取 tagsView 的下标：用于处理 tagsView 点击时的横向滚动
const setTagsRefsIndex = (path: string) => {
    if (tagsViews.value.length > 0) {
        state.tagsRefsIndex = tagsViews.value.findIndex((item: TagsView) => item.path === path);
    }
};
const destroySortable = () => {
    state.sortable?.destroy();
    state.sortable = null;
};

// 设置 tagsView 可以进行拖拽
const initSortable = () => {
    const el = document.querySelector('.layout-navbars-tagsview-ul') as HTMLElement | null;
    destroySortable();
    if (!el || !themeConfig.value.isSortableTagsView) return;
    state.sortable = Sortable.create(el, {
        animation: 300,
        dataIdAttr: 'data-name',
        onEnd: () => {
            if (!state.sortable) return;
            const order = state.sortable.toArray();
            const sorted: TagsView[] = [];
            order.forEach((name) => {
                const tag = tagsViews.value.find((v: TagsView) => v.name === name);
                if (tag) sorted.push({ ...tag });
            });
            // 状态与 DOM 同步重排，避免下次重渲染把拖拽结果还原
            if (sorted.length === tagsViews.value.length) {
                tagsViews.value = sorted;
            }
            addBrowserSetSession(tagsViews.value);
        },
    });
};

watch([() => themeConfig.value.isSortableTagsView, () => routesList.value], () => {
    if (themeConfig.value.isSortableTagsView) {
        initSortable();
    } else {
        destroySortable();
    }
});

// 页面更新时
onBeforeUpdate(() => {
    tagsRefs.value = [];
});
// 页面加载时
onMounted(() => {
    // 初始化 tagsViewRoutes 列表
    getTagsViewRoutes();
    initSortable();
});
onBeforeUnmount(() => {
    destroySortable();
});
// 路由更新时
onBeforeRouteUpdate((to) => {
    const path = to.fullPath;
    state.routePath = path;
    addTagsView(path, to, state.tagsRefsIndex);
    setTagsRefsIndex(path);
    tagsViewmoveToCurrentTag();
});
</script>

<style scoped lang="css">
.layout-navbars-tagsview {
    background-color: var(--bg-main-color);
    border-bottom: 1px solid var(--el-border-color-light, #ebeef5);
    position: relative;
    z-index: 4;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.05);
}

.layout-navbars-tagsview :deep(.el-scrollbar__wrap) {
    overflow-x: auto !important;
}

.layout-navbars-tagsview-ul {
    list-style: none;
    margin: 0;
    height: 38px;
    display: flex;
    align-items: center;
    color: var(--el-text-color-regular);
    font-size: var(--font-size-sm);
    white-space: nowrap;
    padding: 0 15px;
}

.layout-navbars-tagsview-ul-li {
    height: 30px;
    line-height: 30px;
    display: flex;
    align-items: center;
    border-radius: 6px;
    padding: 0 12px;
    margin-right: 6px;
    position: relative;
    z-index: 0;
    cursor: pointer;
    justify-content: space-between;
    transition:
        background-color 0.2s var(--ease-out-quart),
        border-color 0.2s var(--ease-out-quart),
        color 0.2s var(--ease-out-quart);
    border: 1px solid var(--el-border-color, #dcdfe6);
    box-sizing: border-box;
    background-color: var(--el-bg-color, #fafafa);
    color: var(--el-text-color-regular, #606266);
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.05);
}

.layout-navbars-tagsview-ul-li:not(.is-active):hover {
    background-color: var(--el-fill-color-blank, #f5f7fa);
    color: var(--el-text-color-primary, #303133);
    border-color: var(--el-color-primary-light-7, #c6e2ff);
}

.layout-navbars-tagsview-ul-li-iconfont {
    position: relative;
    left: -3px;
    font-size: var(--font-size-xs);
    margin-right: 4px;
}

.layout-navbars-tagsview-ul-li-icon {
    border-radius: 4px;
    position: relative;
    height: 18px;
    width: 18px;
    right: -3px;
    margin-left: 4px;
    transition:
        background-color 0.2s var(--ease-out-quart),
        color 0.2s var(--ease-out-quart);
    color: var(--el-text-color-secondary, #909399);
    display: flex;
    align-items: center;
    justify-content: center;
}

.layout-navbars-tagsview-ul-li-icon:hover {
    background-color: var(--el-color-info-light-7);
}

/* 关闭按钮动画容器：默认宽度0不占位，hover/active 时平滑展开 */
.layout-navbars-tagsview-ul-li-close-wrap {
    position: relative;
    right: -3px;
    height: 18px;
    width: 0;
    min-width: 0;
    margin-left: 0;
    overflow: hidden;
    opacity: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    cursor: pointer;
    pointer-events: none;
    transition:
        width 0.2s var(--ease-out-quart),
        min-width 0.2s var(--ease-out-quart),
        margin-left 0.2s var(--ease-out-quart),
        opacity 0.2s var(--ease-out-quart);
}

/* 鼠标悬浮 li 或激活状态时展开 */
.layout-navbars-tagsview-ul-li:hover .layout-navbars-tagsview-ul-li-close-wrap,
.layout-navbars-tagsview-ul .is-active .layout-navbars-tagsview-ul-li-close-wrap {
    width: 18px;
    min-width: 18px;
    opacity: 1;
    pointer-events: auto;
}

/* 关闭按钮图标：与刷新按钮尺寸和视觉完全一致 */
.layout-navbars-tagsview-ul-li-close-icon {
    border-radius: 4px;
    display: flex !important;
    align-items: center;
    justify-content: center;
    color: var(--el-text-color-secondary, #909399);
    transition:
        background-color 0.2s ease,
        color 0.2s ease;
    flex-shrink: 0;
}

/* 非激活 tag：关闭图标 hover 变红 */
.layout-navbars-tagsview-ul-li:not(.is-active):hover .layout-navbars-tagsview-ul-li-close-icon:hover {
    background-color: var(--el-color-danger);
    color: var(--el-color-white);
}

.layout-navbars-tagsview-ul .is-active {
    /* 激活页签是「主色当文字」：#409eff 在 light-9 浅蓝底上只有 2.52:1，走可读档 */
    color: var(--app-color-primary-readable, #266bb1);
    background: var(--el-color-primary-light-9, #ecf5ff);
    border-color: var(--el-color-primary-light-5, #409eff);
    box-shadow: 0 2px 4px color-mix(in srgb, var(--el-color-primary) 20%, transparent);
}

.layout-navbars-tagsview-ul .is-active .layout-navbars-tagsview-ul-li-icon {
    color: var(--app-color-primary-readable, #266bb1);
}

.layout-navbars-tagsview-ul .is-active .layout-navbars-tagsview-ul-li-icon:hover {
    background-color: var(--el-color-primary);
    color: var(--el-color-white);
}

/* 激活 tag 的关闭图标使用主色调 */
.layout-navbars-tagsview-ul .is-active .layout-navbars-tagsview-ul-li-close-icon {
    color: var(--app-color-primary-readable, #266bb1);
}

/* 激活 tag 的关闭图标 hover 变红 */
.layout-navbars-tagsview-ul .is-active .layout-navbars-tagsview-ul-li-close-icon:hover {
    background-color: var(--el-color-danger);
    color: var(--el-color-white);
}

.layout-navbars-tagsview-shadow {
    box-shadow: rgb(0 21 41 / 4%) 0px 1px 4px;
}
</style>
