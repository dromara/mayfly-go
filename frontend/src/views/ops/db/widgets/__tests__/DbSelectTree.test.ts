import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import DbSelectTree from '../DbSelectTree.vue';

const apiMocks = vi.hoisted(() => ({ dbs: vi.fn() }));
vi.mock('@/views/ops/db/api', () => ({ dbApi: { dbs: { request: apiMocks.dbs } } }));
vi.mock('@/views/ops/resource/resource', () => ({ loadResourceTags: vi.fn().mockResolvedValue([]) }));

const ResourceSelectStub = defineComponent({
    name: 'ResourceSelectStub',
    props: ['modelValue', 'cacheData', 'leafKinds'],
    emits: {
        'update:modelValue': (value: string | undefined) => true,
        change: (node: Record<string, unknown>) => true,
    },
    setup(_, { emit, slots }) {
        const select = () => {
            emit('update:modelValue', 'inst-code.tree-code.app');
            emit('change', {
                key: 'inst-code.tree-code.app',
                label: 'app',
                params: { id: 11, instanceId: 7, dbCode: 'tree-code', db: 'app', name: 'local', type: 'mysql', tagPath: 'default/' },
            });
        };
        return () =>
            h('div', { class: 'resource-select-stub' }, [
                slots.iconPrefix?.(),
                h('button', { class: 'select-node', onClick: select }),
                h('button', { class: 'clear-node', onClick: () => emit('update:modelValue', '') }),
            ]);
    },
});

const i18n = createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'zh-cn', messages: { 'zh-cn': {} } });
const mountTree = (
    props: { dbId?: number; dbName?: string; instanceId?: number; code?: string; databaseOnly?: boolean; nodeKey?: string; nodeLabel?: string } = {}
) =>
    mount(DbSelectTree, {
        props,
        global: {
            plugins: [ElementPlus, i18n],
            stubs: {
                ResourceSelect: ResourceSelectStub,
                TagCodePath: { props: ['code'], template: '<span class="tag-code-path-stub" :data-code="code" />' },
                SvgIcon: { template: '<i />' },
            },
        },
    });

describe('DbSelectTree 选择值与清除', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        apiMocks.dbs.mockResolvedValue({
            list: [{ id: 11, code: 'db-code', name: 'app', instanceId: 7, instanceCode: 'inst-code' }],
        });
    });

    it('脱敏等数据库粒度入口禁止继续选择 schema', () => {
        const wrapper = mountTree({ databaseOnly: true });
        expect(wrapper.findComponent(ResourceSelectStub).props('leafKinds')).toEqual(['db']);
        wrapper.unmount();
    });

    it('首次挂载不清空宿主尚未完成回填的实例、库名和 code', async () => {
        const wrapper = mountTree({ dbName: 'app', instanceId: 7, code: 'existing-code' });
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('existing-code');
        expect(wrapper.emitted('update:dbName')).toBeUndefined();
        expect(wrapper.emitted('update:instanceId')).toBeUndefined();
        expect(wrapper.emitted('update:code')).toBeUndefined();
        wrapper.unmount();
    });

    it('外部回填会生成真实节点 key 和缓存项，供选择器显示与清除', async () => {
        const wrapper = mountTree({ dbId: 11, dbName: 'app' });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code.app');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code.app', label: 'app' }]);
        expect(wrapper.emitted('update:instanceId')?.at(-1)).toEqual([7]);
        expect(wrapper.emitted('update:code')?.at(-1)).toEqual(['db-code']);
        wrapper.unmount();
    });

    it('真实 Element Plus 选择器能显示回填库名并同步实例 id', async () => {
        const wrapper = mount(DbSelectTree, {
            props: { dbId: 11, dbName: 'app' },
            attrs: { load: async () => [], placeholder: '请选择' },
            global: {
                plugins: [ElementPlus, i18n],
                stubs: {
                    TagCodePath: { props: ['code'], template: '<span class="tag-code-path-stub" :data-code="code" />' },
                    SvgIcon: { template: '<i />' },
                },
            },
        });
        await flushPromises();

        expect(wrapper.emitted('update:instanceId')?.at(-1)).toEqual([7]);
        expect(wrapper.find('.el-select__selection .el-select__placeholder').text()).toBe('app');
        wrapper.unmount();
    });

    it('树选择直接使用节点 code，不再重复请求数据库详情', async () => {
        const wrapper = mountTree();
        const select = wrapper.findComponent(ResourceSelectStub);
        select.vm.$emit('update:modelValue', 'inst-code.tree-code.app/public');
        select.vm.$emit('change', {
            key: 'inst-code.tree-code.app/public',
            label: 'public',
            params: { id: 11, instanceId: 7, dbCode: 'tree-code', db: 'app/public', name: 'local', type: 'postgres', tagPath: 'default/' },
        });
        expect(wrapper.emitted('update:instanceId')?.at(-1)).toEqual([7]);
        expect(wrapper.emitted('update:code')?.at(-1)).toEqual(['tree-code']);
        await flushPromises();

        expect(select.props('modelValue')).toBe('inst-code.tree-code.app/public');
        expect(wrapper.emitted('update:dbName')?.at(-1)).toEqual(['app/public']);
        expect(wrapper.emitted('update:instanceId')?.at(-1)).toEqual([7]);
        expect(apiMocks.dbs).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it('外部回填保留物理库名，不用资源记录名覆盖节点身份', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ id: 11, code: 'db-code', name: 'resource-label', instanceId: 7, instanceCode: 'inst-code' }],
        });
        const wrapper = mountTree({ dbId: 11, dbName: 'physical_db' });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code.physical_db');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code.physical_db', label: 'physical_db' }]);
        expect(wrapper.emitted('update:dbName')).toBeUndefined();
        wrapper.unmount();
    });

    it('缺少物理库位时只水合资源节点，不伪造物理库名', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ id: 11, code: 'db-code', name: 'resource-label', instanceId: 7, instanceCode: 'inst-code' }],
        });
        const wrapper = mountTree({ dbId: 11 });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code', label: 'resource-label' }]);
        expect(wrapper.emitted('update:dbName')).toBeUndefined();
        wrapper.unmount();
    });

    it('外部真实 nodeKey 可直接水合，切换同一 dbId 也能更新', async () => {
        const wrapper = mountTree({ dbId: 11, dbName: 'app', nodeKey: 'inst-code.db-code.app', nodeLabel: 'app' });
        await flushPromises();
        expect(apiMocks.dbs).not.toHaveBeenCalled();

        await wrapper.setProps({ nodeKey: 'inst-code.db-code.app/public', nodeLabel: 'public' });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code.app/public');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code.app/public', label: 'public' }]);
        expect(apiMocks.dbs).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it('快速切换外部 dbId 时丢弃过期响应，不覆盖新库路径', async () => {
        type DbResponse = { list: { id: number; code: string; name: string; instanceId: number; instanceCode: string }[] };
        const pending = new Map<number, (response: DbResponse) => void>();
        apiMocks.dbs.mockImplementation(({ id }: { id: number }) => new Promise<DbResponse>((resolve) => pending.set(id, resolve)));

        const wrapper = mountTree({ dbId: 1, dbName: 'first' });
        await flushPromises();
        await wrapper.setProps({ dbId: 2, dbName: 'second' });
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('');
        expect(wrapper.findComponent(ResourceSelectStub).props('cacheData')).toEqual([]);

        pending.get(2)!({ list: [{ id: 2, code: 'second-code', name: 'second', instanceId: 8, instanceCode: 'inst-code' }] });
        await flushPromises();
        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('second-code');
        expect(wrapper.findComponent(ResourceSelectStub).props('modelValue')).toBe('inst-code.second-code.second');

        pending.get(1)!({ list: [{ id: 1, code: 'first-code', name: 'first', instanceId: 7, instanceCode: 'inst-code' }] });
        await flushPromises();
        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('second-code');
        expect(wrapper.emitted('update:code')?.at(-1)).toEqual(['second-code']);
        wrapper.unmount();
    });

    it('外部清空 dbId 时同步清除资源路径缓存', async () => {
        const wrapper = mountTree({ dbId: 11, dbName: 'app' });
        await flushPromises();
        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('db-code');

        await wrapper.setProps({ dbId: undefined });
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('');
        expect(wrapper.findComponent(ResourceSelectStub).props('cacheData')).toEqual([]);
        expect(wrapper.emitted('update:code')?.at(-1)).toEqual(['']);
        wrapper.unmount();
    });

    it('清空模型时同步复位实例、库名和缓存，不留下陈旧选中项', async () => {
        const wrapper = mountTree({ dbId: 11, dbName: 'app' });
        await flushPromises();
        await wrapper.find('.clear-node').trigger('click');
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBeUndefined();
        expect(select.props('cacheData')).toEqual([]);
        expect(wrapper.emitted('update:dbId')?.at(-1)).toEqual([undefined]);
        expect(wrapper.emitted('update:dbName')?.at(-1)).toEqual(['']);
        expect(wrapper.emitted('update:instanceId')?.at(-1)).toEqual([undefined]);
        expect(wrapper.emitted('update:code')?.at(-1)).toEqual(['']);
        wrapper.unmount();
    });
});
