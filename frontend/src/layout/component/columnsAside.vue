<template>
    <div class="w-[64px] h-full bg-[var(--bg-columnsMenuBar)]">
        <el-scrollbar>
            <ul class="relative">
                <li
                    v-for="(v, k) in state.columnsAsideList"
                    :key="k"
                    @click="onColumnsAsideMenuClick(v, k)"
                    :ref="
                        (el) => {
                            if (el) columnsAsideOffsetTopRefs[k] = el as HTMLElement;
                        }
                    "
                    :class="[
                        { 'text-white': state.liIndex === k },
                        'color-[var(--bg-columnsMenuBarColor)] w-full h-[50px] text-center flex cursor-pointer relative z-[1] transition-[color] duration-300 ease-out',
                    ]"
                    :title="$t(v.meta.title)"
                >
                    <div class="mx-auto my-auto" v-if="!v.meta.link || (v.meta.link && v.meta.linkType == 1)">
                        <SvgIcon :name="v.meta.icon" :size="18" />
                        <div class="pt-[1px] text-xs!">
                            {{ $t(v.meta.title) && $t(v.meta.title).length >= 4 ? $t(v.meta.title).substring(0, 4) : $t(v.meta.title) }}
                        </div>
                    </div>
                    <div class="mx-auto my-auto" v-else>
                        <a :href="v.meta.link" target="_blank" class="no-underline color-[var(--bg-columnsMenuBarColor)]">
                            <SvgIcon :name="v.meta.icon" :size="18" />
                            <div class="pt-[1px] text-xs!">
                                {{ $t(v.meta.title) && $t(v.meta.title).length >= 4 ? $t(v.meta.title).substring(0, 4) : $t(v.meta.title) }}
                            </div>
                        </a>
                    </div>
                </li>
                <div
                    ref="columnsAsideActiveRef"
                    :class="[
                        'absolute z-[0] bg-[var(--app-color-primary-strong)] text-white transition-all duration-300 ease-out',
                        setColumnsAsideStyle === 'columnsRound'
                            ? 'left-1/2 top-[2px] h-[44px] w-[58px] -translate-x-1/2 rounded-[var(--el-border-radius-base)]'
                            : 'left-0 top-0 h-[50px] w-full rounded-[0]',
                    ]"
                ></div>
            </ul>
        </el-scrollbar>
    </div>
</template>

<script lang="ts" setup name="layoutColumnsAside">
import { reactive, ref, computed, onMounted, nextTick, watch, inject, type Ref } from 'vue';
import { useRoute, useRouter, onBeforeRouteUpdate } from 'vue-router';
import { useThemeConfig } from '@/store/themeConfig';
import { useRoutesList } from '@/store/routesList';

const columnsAsideOffsetTopRefs = ref<HTMLElement[]>([]);
const columnsAsideActiveRef = ref();
const route = useRoute();
const router = useRouter();
const themeConfigStore = useThemeConfig();
const routesListStore = useRoutesList();
const state = reactive({
    columnsAsideList: [] as RouteItem[],
    liIndex: 0,
    difference: 0,
    routeSplit: [] as RouteItem[],
});

// 注入 columnsMenuData
const columnsMenuData = inject<Ref<SendChildrenResult | null> | undefined>('columnsMenuData');

// 设置高亮样式
const setColumnsAsideStyle = computed(() => {
    return themeConfigStore.themeConfig.columnsAsideStyle;
});

// 设置菜单高亮位置移动
const setColumnsAsideMove = (k: number) => {
    state.liIndex = k;
    const el = columnsAsideOffsetTopRefs.value[k];
    if (columnsAsideActiveRef.value && el) {
        columnsAsideActiveRef.value.style.top = `${el.offsetTop + state.difference}px`;
    }
};

// 菜单高亮点击事件
const onColumnsAsideMenuClick = (v: RouteItem, k: number) => {
    setColumnsAsideMove(k);
    if (v.children && v.children.length > 0) {
        router.push(v.children[0].path);
    } else {
        router.push(v.path);
    }
};
// 设置高亮动态位置
const onColumnsAsideDown = (k: number) => {
    nextTick(() => {
        setColumnsAsideMove(k);
    });
};
// 设置/过滤路由（非静态路由/是否显示在菜单中）
const setFilterRoutes = () => {
    state.columnsAsideList = filterRoutesFun(routesListStore.routesList);
    const resData = setSendChildren(route.path);
    const rootIndex = (resData.item?.[0] as (RouteItem & { k?: number }) | undefined)?.k;
    if (typeof rootIndex === 'number') {
        onColumnsAsideDown(rootIndex);
    }

    nextTick(() => {
        setTimeout(() => {
            if (columnsMenuData) {
                columnsMenuData.value = resData;
            }
        }, 300);
    });
};
// 传送当前子级数据到菜单中
const setSendChildren = (path: string): SendChildrenResult => {
    let currentData = {} as SendChildrenResult;
    const result = findRootRoute(state.columnsAsideList, path);

    if (result) {
        const k = state.columnsAsideList.findIndex((v: RouteItem) => v === result);
        if (k !== -1) {
            result['k'] = k;
            const resultItem = { ...result } as RouteItem & { k: number };
            currentData['item'] = [resultItem];
            currentData['children'] = [resultItem];
            if (result.children) currentData['children'] = result.children;
        }
    }

    return currentData;
};

// 路由过滤递归函数
const filterRoutesFun = (arr: RouteItem[]) => {
    return arr
        .filter((item: RouteItem) => !item.meta?.isHide)
        .map((item: RouteItem) => {
            item = Object.assign({}, item);
            if (item.children) {
                item.children = filterRoutesFun(item.children);
            }
            return item;
        });
};

// tagsView 点击时，根据路由查找下标 columnsAsideList，实现左侧菜单高亮
const setColumnsMenuHighlight = (path: string) => {
    const rootRoute = findRootRoute(state.columnsAsideList, path);
    if (rootRoute) {
        // 延迟拿值，防止取不到
        setTimeout(() => {
            onColumnsAsideDown(rootRoute.k as number);
        }, 0);
    }
};

// 递归查找路由并返回根节点
const findRootRoute = (routes: RouteItem[], currentPath: string): RouteItem | null => {
    for (const route of routes) {
        // 直接匹配
        if (route.path === currentPath) {
            return route;
        }

        // 在子路由中查找
        if (route.children && route.children.length > 0) {
            const found = findRootRoute(route.children, currentPath);
            if (found) {
                // 如果在子路由中找到了，返回根节点
                return route;
            }
        }
    }
    return null;
};

// 监听菜单与分栏样式变化，动态重建分栏菜单
watch(
    [() => routesListStore.routesList, () => themeConfigStore.themeConfig.columnsAsideStyle],
    ([, style]) => {
        state.difference = style === 'columnsRound' ? 3 : 0;
        setFilterRoutes();
    }
);

// 页面加载时
onMounted(() => {
    setFilterRoutes();
});

// 路由更新时
onBeforeRouteUpdate((to) => {
    setColumnsMenuHighlight(to.path);

    if (columnsMenuData) {
        columnsMenuData.value = setSendChildren(to.path);
    }
});
</script>
