import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { defineComponent, h } from 'vue';

import VirtualTable from '../VirtualTable.vue';
import { elTableV2Adapter } from '../adapters';
import type { AdapterPropsInput, NormalizedColumn, NormalizedRowEventHandlers, TableInstance, VirtualTableAdapter, VirtualTableColumn } from '../adapters';

/**
 * 空态的两条分支必须各自闭合（真机两轮反馈都出在这里）
 *
 * - 有列且无数据：注入占位行维持表头横向滚动，此时引擎的 showEmpty 为假，空态由本组件的
 *   `.virtual-table__empty` 覆盖层承担。
 * - 无列且无数据：既没有宽度可维持、也没有内容可作表头，占位行与 30px 表头带都会变成「空表顶部
 *   多出一道无内容的行带」；此时不注入占位行，改为把 `#empty` 透传给引擎自带的定位块渲染。
 *   不透传的话引擎会画它自己的默认空态（160px 大图 + 组件库文案），既不受宿主 emptyText 控制。
 *
 * 因此每条分支都要同时钉三件事：交给引擎的数据、空态出现在哪一侧、表头高度。
 */

// jsdom 不提供 ResizeObserver，容器尺寸测量在测试里无意义，给个空实现（不用类型断言去绕）
class NoopResizeObserver {
    observe(): void {}
    unobserve(): void {}
    disconnect(): void {}
}
if (!globalThis.ResizeObserver) {
    Object.assign(globalThis, { ResizeObserver: NoopResizeObserver });
}

// 替身引擎：如实回显收到的行高与表头高，并渲染被透传的 empty 插槽（真实 el-table-v2 仅在无数据时渲染它）
const StubTable = defineComponent({
    name: 'StubTable',
    props: {
        data: { type: Array, default: () => [] },
        headerHeight: { type: Number, default: 30 },
    },
    setup: (props, { slots }) => () =>
        h(
            'div',
            {
                class: 'stub-table',
                'data-rows': props.data.length,
                'data-header-height': props.headerHeight,
            },
            // 与真实引擎同判据（showEmpty = 无数据）：注入了占位行时引擎不会渲染空态插槽
            [props.data.length === 0 && slots.empty ? h('div', { class: 'stub-empty-block' }, slots.empty()) : null]
        ),
});

/** 记录容器交给引擎的入参，用于断言占位行与表头高度 */
function makeAdapter(sink: AdapterPropsInput[]): VirtualTableAdapter {
    return {
        name: 'stub',
        component: StubTable,
        // 替身引擎消费全部插槽（真实 el-table-v2 也是如此），本测试只关心容器怎么分配空态
        slots: ['header', 'cell', 'overlay', 'empty'],
        transformColumns: (cols: NormalizedColumn[]) => cols,
        transformRowEventHandlers: (handlers: NormalizedRowEventHandlers) => handlers,
        getProps: (input: AdapterPropsInput) => {
            sink.push(input);
            return { data: input.data, headerHeight: input.headerHeight };
        },
        getInstance: (): TableInstance => ({ scrollTo: () => undefined, scrollToLeft: () => undefined }),
    };
}

function mountTable(data: Record<string, unknown>[], columns: VirtualTableColumn[], withEmptySlot = true) {
    const sink: AdapterPropsInput[] = [];
    const wrapper = mount(VirtualTable, {
        props: { data, columns, headerHeight: 30, adapter: makeAdapter(sink) },
        slots: withEmptySlot ? { empty: '<p class="my-empty">暂无数据</p>' } : {},
    });
    return { wrapper, sink };
}

describe('VirtualTable 空态分支', () => {
    it('有列且无数据：注入占位行 + 渲染自有覆盖层（引擎没有空数组可渲染，不会叠两层）', () => {
        const { wrapper, sink } = mountTable([], [{ key: 'a', title: 'A', width: 80 }]);

        expect(sink[0].data, '交给引擎的必须是占位行，用于维持表头横向滚动').toHaveLength(1);
        expect(wrapper.find('.virtual-table__empty').exists(), '空态覆盖层必须出现').toBe(true);
        expect(wrapper.find('.virtual-table__empty .my-empty').exists()).toBe(true);
        expect(wrapper.find('.stub-empty-block').exists(), '占位行已让引擎静默，不得再叠一层空态').toBe(false);
        expect(sink[0].headerHeight, '有列时表头高度照给').toBe(30);
    });

    it('无列且无数据：不注入占位行、表头高度归 0，空态改由透传给引擎的插槽渲染', () => {
        const { wrapper, sink } = mountTable([], []);

        expect(sink[0].data, '零列时占位行只会多出一条无内容的空行带').toHaveLength(0);
        expect(sink[0].headerHeight, '零列时不给表头留高度，否则顶部出现空带').toBe(0);
        expect(wrapper.find('.virtual-table__empty').exists(), '覆盖层与引擎空态不得同时存在').toBe(false);
        // 宿主内容确实交到了引擎手上（不是让引擎渲染它自己的默认空态）
        expect(wrapper.find('.stub-empty-block .virtual-table__empty-content .my-empty').exists()).toBe(true);
    });

    it('有数据：既不注入占位行也不渲染空态，表头高度保留', () => {
        const { wrapper, sink } = mountTable([{ a: 1 }], [{ key: 'a', title: 'A', width: 80 }]);

        expect(sink[0].data).toHaveLength(1);
        expect(sink[0].data[0]).toEqual({ a: 1 });
        expect(wrapper.find('.virtual-table__empty').exists()).toBe(false);
        expect(wrapper.find('.stub-empty-block').exists()).toBe(false);
        expect(sink[0].headerHeight).toBe(30);
    });

    it('宿主没有提供 empty 插槽：不产生空壳覆盖层，也不向引擎透传空插槽', () => {
        const { wrapper } = mountTable([], [], false);

        expect(wrapper.find('.virtual-table__empty').exists()).toBe(false);
        expect(wrapper.find('.stub-empty-block').exists()).toBe(false);
    });
});

/**
 * 插槽能力必须在适配器契约上声明
 *
 * 容器向引擎透传 header/cell/overlay/empty 四个插槽；引擎不消费某个插槽时 Vue 不报错，
 * 表现为表头/单元格/空态静默退回引擎默认。换引擎（ag-grid 等）时只要忘了声明就会整块退化且门禁全绿，
 * 故把「默认适配器确实消费四个插槽」钉住。
 */
describe('VirtualTable 适配器插槽契约', () => {
    it('默认适配器声明消费容器透传的全部插槽', () => {
        expect([...elTableV2Adapter.slots].sort()).toEqual(['cell', 'empty', 'header', 'overlay']);
    });
});
