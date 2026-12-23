import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import { i18n } from '@/i18n';
import NestedControl from '../NestedControl.vue';
import type { ResourceSchemaField } from '../../../types';

const globalOpts = { plugins: [i18n] };

describe('resource/edit/controls/NestedControl 嵌套字段共享控件', () => {
    it('object：按 children 渲染子字段并写回完整对象', async () => {
        const field: ResourceSchemaField = {
            prop: 'endpoint',
            secret: false,
            type: 'object',
            label: 'endpoint',
            children: [
                { prop: 'addr', label: 'addr', type: 'input', rules: { required: true }, secret: false },
                { prop: 'tls', label: 'tls', type: 'switch', secret: false },
            ],
        };
        const w = mount(NestedControl, { props: { field, modelValue: {} }, global: globalOpts });
        expect(w.findAll('.nested-field').length).toBe(2);
        expect(w.find('.required-mark').exists()).toBe(true);

        await w.find('input').setValue('10.0.0.1:6379');
        expect(w.emitted('update:modelValue')?.at(-1)).toEqual([{ addr: '10.0.0.1:6379' }]);
    });

    it('object：条件子字段按 rootForm 顶层字段显隐', async () => {
        const field: ResourceSchemaField = {
            prop: 'endpoint',
            secret: false,
            type: 'object',
            label: 'endpoint',
            children: [
                { prop: 'addr', label: 'addr', type: 'input', secret: false },
                { prop: 'clusterOnly', label: 'clusterOnly', type: 'input', when: { field: 'variant', in: ['cluster'] }, secret: false },
            ],
        };
        const w = mount(NestedControl, {
            props: { field, modelValue: {}, rootForm: { variant: 'standalone' } },
            global: globalOpts,
        });
        expect(w.findAll('.nested-field').length).toBe(1);
        await w.setProps({ rootForm: { variant: 'cluster' } });
        expect(w.findAll('.nested-field').length).toBe(2);
    });

    it('array（标量）：使用标签输入器', () => {
        const field: ResourceSchemaField = { prop: 'nodes', type: 'array', label: 'nodes', itemType: 'input', secret: false };
        const w = mount(NestedControl, { props: { field, modelValue: ['h1:6379'] }, global: globalOpts });
        expect(w.findComponent({ name: 'ElInputTag' }).exists()).toBe(true);
    });

    it('array（对象）：支持新增/删除行并遵守 minItems/maxItems', async () => {
        const field: ResourceSchemaField = {
            prop: 'items',
            secret: false,
            type: 'array',
            label: 'items',
            minItems: 1,
            maxItems: 2,
            children: [{ prop: 'name', label: 'name', type: 'input', secret: false }],
        };
        const w = mount(NestedControl, { props: { field, modelValue: [{ name: 'a' }] }, global: globalOpts });
        expect(w.findAll('.array-card').length).toBe(1);
        // minItems=1 时不可删除
        expect(w.find('.array-remove-btn').attributes('disabled')).toBeDefined();

        await w.find('.array-add-btn').trigger('click');
        expect(w.emitted('update:modelValue')?.at(-1)).toEqual([[{ name: 'a' }, {}]]);

        // 达到 maxItems 后不再展示新增按钮
        await w.setProps({ modelValue: [{ name: 'a' }, { name: 'b' }] });
        expect(w.find('.array-add-btn').exists()).toBe(false);

        // minItems=0 时可删除
        await w.setProps({ modelValue: [{ name: 'a' }], field: { ...field, minItems: 0 } });
        await w.find('.array-remove-btn').trigger('click');
        expect(w.emitted('update:modelValue')?.at(-1)).toEqual([[]]);
    });

    it('array（数组套数组）：按 item 递归渲染元素', async () => {
        const field: ResourceSchemaField = {
            prop: 'matrix',
            secret: false,
            type: 'array',
            label: 'matrix',
            item: { prop: 'matrix', type: 'array', label: 'matrix', itemType: 'input', secret: false },
        };
        const w = mount(NestedControl, { props: { field, modelValue: [['a']] }, global: globalOpts });
        expect(w.findAll('.array-card').length).toBe(1);
        expect(w.findAllComponents({ name: 'ElInputTag' }).length).toBe(1);
        await w.find('.array-add-btn').trigger('click');
        expect(w.emitted('update:modelValue')?.at(-1)).toEqual([[['a'], []]]);
    });
});
