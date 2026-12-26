import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { i18n } from '@/i18n';
import ResourceCommonSection from '../ResourceCommonSection.vue';

const apiMocks = vi.hoisted(() => ({ getTagTrees: vi.fn() }));
vi.mock('@/views/ops/tag/api', () => ({ tagApi: { getTagTrees: { request: apiMocks.getTagTrees } } }));

const AutoFormStub = defineComponent({
    name: 'AutoForm',
    props: { modelValue: { type: Object, default: () => ({}) } },
    setup(props, { slots }) {
        return () => h('div', slots.tags?.({ form: props.modelValue }));
    },
});

const ElTreeSelectStub = defineComponent({
    name: 'ElTreeSelect',
    props: {
        data: { type: Array, default: () => [] },
        modelValue: { type: Array, default: () => [] },
        checkStrictly: { type: Boolean, default: false },
    },
    template: '<div class="tree-select-stub" />',
});

const makeNode = (type: number, name: string, codePath: string, children: unknown[] = []) => ({
    id: Math.floor(Math.random() * 1e6),
    type,
    code: 'c',
    codePath,
    name,
    remark: '',
    children,
});

describe('ResourceCommonSection 资源分组选项', () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    it('树节点 label 只显示自身名称，不拼接祖先路径，且过滤掉资源节点', async () => {
        apiMocks.getTagTrees.mockResolvedValue([
            makeNode(-1, 'test', 't/', [
                makeNode(-1, 'test-child', 't/c1/'),
                makeNode(-1, 'test1', 't/t1/', [makeNode(-1, '222', 't/t1/222/')]),
                makeNode(-1, 'regression-test-child', 't/r/'),
                makeNode(1, 'machine-x', 't/1|x/'),
            ]),
            makeNode(-1, '默认', 'd/', [makeNode(2, 'db-inst', 'd/2|db/')]),
        ]);
        const w = mount(ResourceCommonSection, {
            props: { form: { tags: [] } },
            global: { plugins: [i18n], stubs: { AutoForm: AutoFormStub, ElTreeSelect: ElTreeSelectStub, SvgIcon: true } },
        });
        await flushPromises();

        const data = w.findComponent(ElTreeSelectStub).props('data') as { label: string; value: string; children: unknown[] }[];
        expect(data.map((n) => n.label)).toEqual(['test', '默认']);
        expect((data[0].children as { label: string; value: string; children: unknown[] }[]).map((n) => n.label)).toEqual([
            'test-child',
            'test1',
            'regression-test-child',
        ]);
        expect((data[0].children as { label: string; value: string; children: unknown[] }[])[1].children).toEqual([
            { value: 't/t1/222/', label: '222', children: [] },
        ]);
        expect((data[0].children as { value: string }[])[0].value).toBe('t/c1/');
        expect((data[0].children as { label: string }[]).some((n) => n.label === 'machine-x')).toBe(false);
        expect(data[1].children).toEqual([]);
        // 资源分组彼此独立：勾选父分组只保存父分组自身，不得连带把全部子分组一并关联（check-strictly）
        expect(w.findComponent(ElTreeSelectStub).props('checkStrictly')).toBe(true);
        w.unmount();
    });
});
