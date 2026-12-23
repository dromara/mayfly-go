import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue';
import { useResizeObserver } from '@vueuse/core';

/**
 * Milvus 文档表格动态高度：仅 body 滚动、表头固定；随容器尺寸与分页栏高度变化重算。
 * 容器节点由宿主渲染（模板 `ref="containerRef"`），表与分页栏按组件库既有类名取高。
 */
export function useTableHeight() {
    const containerRef = ref<HTMLElement>();
    const tableHeight = ref(300);
    let resizeObserver: ReturnType<typeof useResizeObserver> | undefined;

    const calcTableHeight = () => {
        if (!containerRef.value) return;
        const table = containerRef.value?.querySelector('.el-table');
        if (!table) return;
        const containerRect = containerRef.value?.getBoundingClientRect();
        const tableRect = table.getBoundingClientRect();
        const offset = tableRect.top - containerRect.top;
        const paginationEl = containerRef.value?.querySelector('.pagination-container') as HTMLElement;
        const paginationH = paginationEl ? paginationEl.offsetHeight + 15 : 0;
        const newHeight = containerRect.height - offset - paginationH;
        if (newHeight > 100) tableHeight.value = newHeight;
    };

    onMounted(() => {
        resizeObserver = useResizeObserver(containerRef, () => {
            nextTick(calcTableHeight);
        });
    });

    onBeforeUnmount(() => {
        resizeObserver?.stop();
    });

    return { containerRef, tableHeight };
}
