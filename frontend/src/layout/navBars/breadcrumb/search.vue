<template>
    <div class="layout-search-dialog">
        <el-dialog v-model="state.isShowSearch" width="300px" destroy-on-close :modal="false" fullscreen :show-close="false">
            <el-autocomplete
                v-model="state.menuQuery"
                :fetch-suggestions="menuSearch"
                :placeholder="$t('layout.user.searchPlaceholder')"
                ref="layoutMenuAutocompleteRef"
                @select="onHandleSelect"
                @blur="onSearchBlur"
            >
                <template #prefix>
                    <el-icon class="el-input__icon">
                        <search />
                    </el-icon>
                </template>
                <template #default="{ item }">
                    <div><SvgIcon :name="item.meta.icon" class="mr-1" />{{ $t(item.meta.title) }}</div>
                </template>
            </el-autocomplete>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup name="layoutBreadcrumbSearch">
import { reactive, nextTick, useTemplateRef } from 'vue';
import { useRouter } from 'vue-router';
import { useRoutesList } from '@/store/routesList';
import { useI18n } from 'vue-i18n';

const { t } = useI18n();

const layoutMenuAutocompleteRef = useTemplateRef<{ focus: () => void }>('layoutMenuAutocompleteRef');
const router = useRouter();
const state = reactive({
    isShowSearch: false,
    menuQuery: '',
    tagsViewList: [] as RouteItem[],
});
// 搜索弹窗打开
const openSearch = () => {
    state.menuQuery = '';
    state.isShowSearch = true;
    initTageView();
    nextTick(() => {
        setTimeout(() => {
            layoutMenuAutocompleteRef.value?.focus();
        });
    });
};
// 搜索弹窗关闭
const closeSearch = () => {
    state.isShowSearch = false;
};

// 菜单搜索数据过滤（直接用用户输入匹配，不能把用户输入当 i18n key 翻译）
const menuSearch = (queryString: string, cb: (results: RouteItem[]) => void) => {
    const keyword = queryString.trim();
    const results = keyword ? state.tagsViewList.filter(createFilter(keyword)) : state.tagsViewList;
    cb(results);
};
// 菜单搜索过滤：路径与当前语言标题都参与匹配
const createFilter = (queryString: string) => {
    const keyword = queryString.toLowerCase();
    return (item: RouteItem) => {
        const path = item.path.toLowerCase();
        const title = t(item.meta.title).toLowerCase();
        return path.includes(keyword) || title.includes(keyword);
    };
};
// 初始化菜单数据：每次打开重建，避免菜单/权限变更后沿用旧快照
const initTageView = () => {
    state.tagsViewList = [];
    getRoutes(useRoutesList().routesList).forEach((v: RouteItem) => {
        if (!v.meta.isHide) {
            state.tagsViewList.push({ ...v });
        }
    });
};
// 获取所有根节点的route，即可访问的route
const getRoutes = (routes: RouteItem[]): RouteItem[] => {
    const menu: RouteItem[] = [];
    for (let i = 0; i < routes.length; i++) {
        const item = { ...routes[i] };
        if (item.children) {
            getRoutes(item.children).forEach((r: RouteItem) => {
                menu.push(r);
            });
            continue;
        }
        menu.push(item);
    }
    return menu;
};

// 当前菜单选中时
const onHandleSelect = (item: RouteItem) => {
    let { path, redirect } = item;
    if (item.meta.link && item.meta.linkType == 2) window.open(item.meta.link, '_blank', 'noopener,noreferrer');
    else if (redirect) router.push(redirect);
    else router.push(path);
    closeSearch();
};
// input 失去焦点时
const onSearchBlur = () => {
    closeSearch();
};

defineExpose({ openSearch });
</script>

<style scoped>
.layout-search-dialog :deep(.el-dialog) {
  box-shadow: unset !important;
  border-radius: 0 !important;
  background: rgba(0, 0, 0, 0.5);
  display: flex;
  justify-content: center;
  padding-top: 100px;
}
.layout-search-dialog :deep(.el-autocomplete) {
  width: 560px;
}
</style>
