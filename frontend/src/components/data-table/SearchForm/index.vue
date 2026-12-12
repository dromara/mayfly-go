<template>
    <div v-if="items.length" class="card search-form px-[18px] pt-[18px] pb-0 mb-[10px]">
        <el-form ref="formRef" :model="searchParam" label-width="auto">
            <Grid ref="gridRef" :collapsed="collapsed" :gap="[20, 0]" :cols="searchCol">
                <GridItem v-for="(item, index) in items" :key="item.prop" v-bind="getResponsive(item)" :index="index">
                    <el-form-item>
                        <template #label>
                            <el-space :size="4">
                                <span>{{ `${$t(item?.label)}` }}</span>
                                <el-tooltip v-if="item.tooltip" :content="item?.tooltip" placement="top">
                                    <SvgIcon name="QuestionFilled" />
                                </el-tooltip>
                            </el-space>
                        </template>

                        <SearchFormItem @keyup.enter="handleItemKeyupEnter(item)" v-if="!item.slot" :item="item" v-model="searchParam[item.prop]" />

                        <!-- 与简易搜索条一致：slot 项的回车也触发查询（事件不能绑在 <slot> 上，包一层真元素接住） -->
                        <div v-else class="w-full" @keyup.enter="handleItemKeyupEnter(item)">
                            <slot :name="item.slot"></slot>
                        </div>
                    </el-form-item>
                </GridItem>
                <GridItem suffix>
                    <div class="operation">
                        <el-button type="primary" icon="Search" @click="search" plain> {{ $t('common.search') }} </el-button>
                        <el-button icon="RefreshLeft" @click="reset"> {{ $t('common.reset') }} </el-button>
                        <el-button v-if="showCollapse" type="primary" link class="search-isOpen" @click="collapsed = !collapsed">
                            {{ collapsed ? $t('common.expand') : $t('common.collapse') }}
                            <SvgIcon :name="collapsed ? 'ArrowDown' : 'ArrowUp'" :size="14" class="ml-1" />
                        </el-button>
                    </div>
                </GridItem>
            </Grid>
        </el-form>
    </div>
</template>
<script setup lang="ts" name="SearchForm">
import { computed, ref } from 'vue';
import { BreakPoint } from '@/components/data-table/Grid/interface/index';
import SearchFormItem from './components/SearchFormItem.vue';
import Grid from '@/components/data-table/Grid/index.vue';
import GridItem from '@/components/data-table/Grid/components/GridItem.vue';
import SvgIcon from '@/components/svg-icon/index.vue';
import { SearchItem } from './index';

interface ProTableProps {
    items: SearchItem[]; // 搜索配置项
    searchCol: number | Record<BreakPoint, number>;
    search: () => void; // 搜索方法
    reset: () => void; // 重置方法
}

// 默认值
const props = withDefaults(defineProps<ProTableProps>(), {
    items: () => [],
});

const searchParam = defineModel<Record<string, unknown>>('modelValue', { default: () => ({}) });

// 获取响应式设置
const getResponsive = (item: SearchItem) => {
    return {
        span: item?.span,
        offset: item.offset ?? 0,
    };
};

// 是否默认折叠搜索项
const collapsed = ref(true);

// 获取响应式断点
const gridRef = ref();
const breakPoint = computed<BreakPoint>(() => gridRef.value?.breakPoint);

// 判断是否显示 展开/合并 按钮
const showCollapse = computed(() => {
    let show = false;
    props.items.reduce((prev: number, current: SearchItem) => {
        prev += (current?.span ?? 1) + (current?.offset ?? 0);
        if (typeof props.searchCol !== 'number') {
            if (prev >= props.searchCol[breakPoint.value]) show = true;
        } else {
            if (prev >= props.searchCol) show = true;
        }
        return prev;
    }, 0);
    return show;
});

const handleItemKeyupEnter = (item: SearchItem) => {
    if (item.type == 'input') {
        props.search();
    }
};
</script>
<style scoped>
/* chrome（底/描边/圆角）单源消费 .card，内边距与外边距由模板 utility 覆盖；
   此处只留 EP 内部穿透与自有 operation 行，入 components 层不压 utility */
@layer components {
  .search-form :deep(.el-form .el-form-item__content > *) {
    width: 100%;
  }
  .search-form :deep(.el-form .el-range-editor.el-input__wrapper) {
    padding: 0 10px;
  }
  .search-form :deep(.el-form .el-form-item) {
    margin-bottom: 18px;
  }
  /* 冒号后缀属标签文字的一部分：secondary 灰压白底 3.08:1 不达 AA，走 meta 可读档 */
  .search-form :deep(.el-form-item__label::after) {
    content: ':';
    color: var(--app-text-meta);
  }
  .search-form .operation {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    margin-bottom: 18px;
  }
}
</style>
