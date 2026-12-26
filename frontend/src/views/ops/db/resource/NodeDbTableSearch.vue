<template>
    <div class="db-table-search">
        <el-input
            v-model="keyword"
            size="small"
            clearable
            :placeholder="$t('db.tableSearchPlaceholder')"
            @input="scheduleSearch"
            @clear="onSearch"
            @keyup.enter="onSearch"
        />
    </div>
</template>

<script lang="ts" setup>
import { inject, onBeforeUnmount, onMounted, ref } from 'vue';

import { TreeApiKey } from '@/views/ops/resource';
import type { TreeNode } from '@/views/ops/resource';
import { tableResultsKey } from './helpers';

// 表名搜索框节点：仅当某库表数超阈值时出现。输入去抖后把过滤词写入【并列的结果节点】并只刷新它，
// 搜索框自身不在被刷新的子树内 → 不重挂载，光标/焦点/输入值全程保留；结果由服务端 LIKE 下推填充。
const props = defineProps<{ data: TreeNode }>();

const tree = inject(TreeApiKey)!;
// 父表菜单 key 由树归一写入 parentKey（不再冗余存在 params.menuKey）
const menuKey = props.data.parentKey ?? '';
if (!menuKey && import.meta.env.DEV) {
    console.warn('[db] 表搜索框节点缺少 parentKey，搜索与结果定位不可用');
}
const resultsKey = menuKey ? tableResultsKey(menuKey) : '';

// 本地态为准：不从 params 反向同步，避免刷新时回填覆盖用户正在输入的内容
const keyword = ref('');

// 搜索框出现即自动展开并列结果容器：首屏直接加载第一页表（浏览不被搜索门控），免去一次手动展开
onMounted(() => {
    if (resultsKey) {
        void tree.expandNode(resultsKey);
    }
});

const onSearch = () => {
    if (!menuKey) {
        return;
    }
    const results = tree.getNode(resultsKey);
    if (results) {
        results.params.tableFilter = keyword.value;
        // 先刷新（作废旧结果并重拉第一页），再确保结果容器展开：用户此前手动收起过结果节点时，
        // 收起态下 refresh 只置占位不会水合，不补 expandNode 则搜索后命中不呈现（与「浏览不被门控」相悖）
        tree.refresh(resultsKey);
        void tree.expandNode(resultsKey);
        return;
    }
    // 结果节点尚未水合等异常：兜底刷新表菜单本身
    tree.refresh(menuKey);
};

let timer: ReturnType<typeof setTimeout> | undefined;
const scheduleSearch = () => {
    if (timer) {
        clearTimeout(timer);
    }
    timer = setTimeout(onSearch, 300);
};

// 卸载（折叠释放/刷新）后不能再触发已游离节点的 refresh
onBeforeUnmount(() => {
    if (timer) {
        clearTimeout(timer);
        timer = undefined;
    }
});
</script>

<style scoped>
.db-table-search {
  width: 100%;
  padding: 0 4px;
}
</style>
