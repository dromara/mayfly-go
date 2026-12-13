/**
 * el-table-v2 适配器
 *
 * 将 Element Plus el-table-v2 的 API 差异封装在适配器内部，
 * 对外暴露统一的 VirtualTableAdapter 接口。
 */
import { ElTableV2 } from 'element-plus';
import type { AdapterPropsInput, NormalizedColumn, NormalizedRowEventHandlers, TableInstance, VirtualTableAdapter } from './types';

function transformRowEventHandlers(handlers: NormalizedRowEventHandlers): Record<string, unknown> {
    const result: Record<string, (params: { event: MouseEvent; rowIndex: number; rowData: Record<string, unknown> }) => void> = {};

    if (handlers.onClick) {
        const fn = handlers.onClick;
        result.onClick = (p: { event: MouseEvent; rowIndex: number; rowData: Record<string, unknown> }) =>
            fn({ event: p.event, rowIndex: p.rowIndex, rowData: p.rowData });
    }
    if (handlers.onDblclick) {
        const fn = handlers.onDblclick;
        result.onDblclick = (p: { event: MouseEvent; rowIndex: number; rowData: Record<string, unknown> }) =>
            fn({ event: p.event, rowIndex: p.rowIndex, rowData: p.rowData });
    }
    if (handlers.onContextmenu) {
        const fn = handlers.onContextmenu;
        result.onContextmenu = (p: { event: MouseEvent; rowIndex: number; rowData: Record<string, unknown> }) =>
            fn({ event: p.event, rowIndex: p.rowIndex, rowData: p.rowData });
    }

    return result;
}

function transformColumns(columns: NormalizedColumn[]): unknown[] {
    return columns.map((col) => col.raw);
}

function getProps(input: AdapterPropsInput): Record<string, unknown> {
    return {
        columns: transformColumns(input.columns),
        data: input.data,
        width: input.width,
        height: input.height,
        headerHeight: input.headerHeight,
        rowHeight: input.rowHeight,
        rowClass: input.rowClass,
        rowKey: null,
        fixed: true,
        // 滚动条常驻：el-table-v2 默认只在鼠标悬停时才显出细滚动条，宽结果集里用户找不到可拖动的
        // 横向把手（表现为「列放不下却没法横向滚动」）。这里用官方 prop 而非覆盖 EP 样式
        scrollbarAlwaysOn: true,
        rowEventHandlers: input.rowEventHandlers ? transformRowEventHandlers(input.rowEventHandlers) : undefined,
    };
}

function getInstance(tableRef: { value: unknown }): TableInstance {
    const ref = tableRef.value as { scrollTo: (opts: { scrollLeft?: number; scrollTop?: number }) => void; scrollToLeft: (left: number) => void } | null;
    return {
        scrollTo: (options) => ref?.scrollTo(options),
        scrollToLeft: (scrollLeft) => ref?.scrollToLeft(scrollLeft),
    };
}

export const elTableV2Adapter: VirtualTableAdapter = {
    name: 'el-table-v2',
    component: ElTableV2 as import('vue').Component,
    // 四个插槽均为 el-table-v2 实际消费的插槽（header / cell / overlay / empty）
    slots: ['header', 'cell', 'overlay', 'empty'],
    transformColumns,
    transformRowEventHandlers,
    getProps,
    getInstance,
};
