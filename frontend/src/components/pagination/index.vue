<template>
    <el-row class="mt-4" justify="end">
        <el-pagination
            :size="small ? 'small' : 'default'"
            layout="prev, pager, next, total, sizes"
            :total="total"
            :page-sizes="pageSizes"
            v-model:current-page="pageNum"
            v-model:page-size="pageSize"
            @current-change="emit('pageChange', $event)"
            @size-change="emit('sizeChange', $event)"
        />
    </el-row>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { resolvePageSizes } from './size';

/**
 * 全局统一分页条（唯一来源）。
 *
 * 页面/组件不要再手写 el-pagination：此前策略页漏掉 sizes 布局，同一系统里
 * 「每页条数可调」只在部分页面成立；默认每页条数也应统一吃 themeConfig 的
 * defaultListPageSize（按屏幕高度估算），而不是各页硬编码 10/20。
 * 布局、可选项与全局默认值任一变化都只改这一处。
 */
withDefaults(
    defineProps<{
        total: number;
        /** 与表格尺寸对齐：小表格用小分页器 */
        small?: boolean;
    }>(),
    { small: false }
);
const pageNum = defineModel<number>('pageNum', { default: 1 });
// 0 = 未初始化：可选项按全局默认值推导，调用方在 onMounted 用 resolveDefaultPageSize() 落值
const pageSize = defineModel<number>('pageSize', { default: 0 });
const emit = defineEmits<{ pageChange: [num: number]; sizeChange: [size: number] }>();

// 可选项基数在首次拿到有效 pageSize 后锁定：若跟随当前值重算，用户把每页条数调大后
// 选项列表整体右移（10 → 20 后选项变 20..100），再也回不到原来的每页条数
const basePageSize = ref(0);
watch(
    pageSize,
    (value) => {
        if (basePageSize.value <= 0 && value > 0) {
            basePageSize.value = value;
        }
    },
    { immediate: true }
);

const pageSizes = computed(() => {
    const sizes = resolvePageSizes(basePageSize.value);
    const current = pageSize.value;
    // 外部把每页条数改成非倍数时仍保证当前值可选，不出现「显示的值不在下拉里」
    return current > 0 && !sizes.includes(current) ? [...sizes, current].sort((a, b) => a - b) : sizes;
});
</script>
