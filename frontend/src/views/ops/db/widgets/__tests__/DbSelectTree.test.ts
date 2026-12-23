import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import DbSelectTree from '../DbSelectTree.vue';

const apiMocks = vi.hoisted(() => ({ dbs: vi.fn() }));
vi.mock('@/views/ops/db/api', () => ({ dbApi: { dbs: { request: apiMocks.dbs } } }));
vi.mock('@/views/ops/resource/tagResources', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@/views/ops/resource/tagResources')>();
    return { ...actual, loadResourceTags: vi.fn().mockResolvedValue([]) };
});
vi.mock('@/views/ops/resource', async () => {
    const base = await import('@/views/ops/resource/base');
    return { ...base, loadResourceTags: vi.fn().mockResolvedValue([]) };
});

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
                params: { instCode: 'inst-code', dbCode: 'tree-code', db: 'app', name: 'local', type: 'mysql', tagPath: 'default/' },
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
    props: { dbCode?: string; dbName?: string; instanceCode?: string; databaseOnly?: boolean; nodeKey?: string; nodeLabel?: string } = {}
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
            list: [{ code: 'db-code', name: 'app', instanceCode: 'inst-code' }],
        });
    });

    it('脱敏等数据库粒度入口禁止继续选择 schema', () => {
        const wrapper = mountTree({ databaseOnly: true });
        expect(wrapper.findComponent(ResourceSelectStub).props('leafKinds')).toEqual(['db']);
        wrapper.unmount();
    });

    it('首次挂载不清空宿主尚未完成回填的实例、库名和 code', async () => {
        const wrapper = mountTree({ dbName: 'app', instanceCode: 'inst-code', dbCode: 'existing-code' });
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('existing-code');
        expect(wrapper.emitted('update:dbName')).toBeUndefined();
        expect(wrapper.emitted('update:instanceCode')).toBeUndefined();
        expect(wrapper.emitted('update:dbCode')).toBeUndefined();
        wrapper.unmount();
    });

    it('外部回填会生成真实节点 key 和缓存项，供选择器显示与清除', async () => {
        const wrapper = mountTree({ dbCode: 'db-code', dbName: 'app' });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code.app');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code.app', label: 'app' }]);
        expect(wrapper.emitted('update:instanceCode')?.at(-1)).toEqual(['inst-code']);
        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('db-code');
        wrapper.unmount();
    });

    it('宿主只绑定 v-model:db-code 时，外部回填不会被选择器自身清空', async () => {
        const Host = defineComponent({
            components: { DbSelectTree },
            data: () => ({ dbCode: 'db-code', dbName: 'app' }),
            template: '<DbSelectTree v-model:db-code="dbCode" v-model:db-name="dbName" />',
        });
        const wrapper = mount(Host, {
            global: {
                plugins: [ElementPlus, i18n],
                stubs: {
                    ResourceSelect: ResourceSelectStub,
                    TagCodePath: { props: ['code'], template: '<span class="tag-code-path-stub" :data-code="code" />' },
                    SvgIcon: { template: '<i />' },
                },
            },
        });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code.app');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code.app', label: 'app' }]);
        expect((wrapper.vm as unknown as { dbCode: string }).dbCode).toBe('db-code');
        wrapper.unmount();
    });

    it('真实 Element Plus 选择器能显示回填库名并同步实例 code', async () => {
        const wrapper = mount(DbSelectTree, {
            props: { dbCode: 'db-code', dbName: 'app' },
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

        expect(wrapper.emitted('update:instanceCode')?.at(-1)).toEqual(['inst-code']);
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
            params: { instCode: 'inst-code', dbCode: 'tree-code', db: 'app/public', name: 'local', type: 'postgres', tagPath: 'default/' },
        });
        expect(wrapper.emitted('update:instanceCode')?.at(-1)).toEqual(['inst-code']);
        expect(wrapper.emitted('update:dbCode')?.at(-1)).toEqual(['tree-code']);
        await flushPromises();

        expect(select.props('modelValue')).toBe('inst-code.tree-code.app/public');
        expect(wrapper.emitted('update:dbName')?.at(-1)).toEqual(['app/public']);
        expect(apiMocks.dbs).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it('外部回填保留物理库名，不用资源记录名覆盖节点身份', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ code: 'db-code', name: 'resource-label', instanceCode: 'inst-code' }],
        });
        const wrapper = mountTree({ dbCode: 'db-code', dbName: 'physical_db' });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code.physical_db');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code.physical_db', label: 'physical_db' }]);
        expect(wrapper.emitted('update:dbName')).toBeUndefined();
        wrapper.unmount();
    });

    it('缺少物理库位时只水合资源节点，不伪造物理库名', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ code: 'db-code', name: 'resource-label', instanceCode: 'inst-code' }],
        });
        const wrapper = mountTree({ dbCode: 'db-code' });
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBe('inst-code.db-code');
        expect(select.props('cacheData')).toEqual([{ key: 'inst-code.db-code', label: 'resource-label' }]);
        expect(wrapper.emitted('update:dbName')).toBeUndefined();
        wrapper.unmount();
    });

    it('外部真实 nodeKey 可直接水合，切换同一 dbCode 也能更新', async () => {
        const wrapper = mountTree({ dbCode: 'db-code', dbName: 'app', nodeKey: 'inst-code.db-code.app', nodeLabel: 'app' });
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

    it('快速切换外部 dbCode 时丢弃过期响应，不覆盖新库路径', async () => {
        type DbResponse = { list: { code: string; name: string; instanceCode: string }[] };
        const pending = new Map<string, (response: DbResponse) => void>();
        apiMocks.dbs.mockImplementation(({ code }: { code: string }) => new Promise<DbResponse>((resolve) => pending.set(code, resolve)));

        const wrapper = mountTree({ dbCode: 'db-1', dbName: 'first' });
        await flushPromises();
        await wrapper.setProps({ dbCode: 'db-2', dbName: 'second' });
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('db-2');
        expect(wrapper.findComponent(ResourceSelectStub).props('cacheData')).toEqual([]);

        pending.get('db-2')!({ list: [{ code: 'second-code', name: 'second', instanceCode: 'inst-code' }] });
        await flushPromises();
        expect(wrapper.findComponent(ResourceSelectStub).props('modelValue')).toBe('inst-code.second-code.second');

        pending.get('db-1')!({ list: [{ code: 'first-code', name: 'first', instanceCode: 'inst-code' }] });
        await flushPromises();
        expect(wrapper.findComponent(ResourceSelectStub).props('modelValue')).toBe('inst-code.second-code.second');
        expect(wrapper.findComponent(ResourceSelectStub).props('cacheData')).toEqual([{ key: 'inst-code.second-code.second', label: 'second' }]);
        wrapper.unmount();
    });

    it('外部清空 dbCode 时同步清除资源路径缓存', async () => {
        const wrapper = mountTree({ dbCode: 'db-code', dbName: 'app' });
        await flushPromises();
        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('db-code');

        await wrapper.setProps({ dbCode: '' });
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').attributes('data-code')).toBe('');
        expect(wrapper.findComponent(ResourceSelectStub).props('cacheData')).toEqual([]);
        wrapper.unmount();
    });

    it('清空模型时同步复位实例、库名和缓存，不留下陈旧选中项', async () => {
        const wrapper = mountTree({ dbCode: 'db-code', dbName: 'app' });
        await flushPromises();
        await wrapper.find('.clear-node').trigger('click');
        await flushPromises();

        const select = wrapper.findComponent(ResourceSelectStub);
        expect(select.props('modelValue')).toBeUndefined();
        expect(select.props('cacheData')).toEqual([]);
        expect(wrapper.emitted('update:dbCode')?.at(-1)).toEqual(['']);
        expect(wrapper.emitted('update:dbName')?.at(-1)).toEqual(['']);
        expect(wrapper.emitted('update:instanceCode')?.at(-1)).toEqual([undefined]);
        wrapper.unmount();
    });
});
