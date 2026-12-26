import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import MaskColumnTagEdit from '../MaskColumnTagEdit.vue';
import { buildDbNodeKey } from '../../resource/helpers';
import AutoFormDrawer from '@/components/auto-form/AutoFormDrawer.vue';
import type { DbMaskColumn, DbMaskColumnSaveForm } from '@/views/ops/db/types';
import zhDb from '@/i18n/zh-cn/db';
import enDb from '@/i18n/en/db';

const apiMocks = vi.hoisted(() => ({
    dbs: vi.fn(),
    tableInfos: vi.fn(),
    columnMetadata: vi.fn(),
    maskRules: vi.fn(),
    saveMaskColumn: vi.fn(),
    updateMaskColumn: vi.fn(),
}));

vi.mock('@/views/ops/resource/tagResources', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@/views/ops/resource/tagResources')>();
    return { ...actual, loadResourceTags: vi.fn().mockResolvedValue([]) };
});
vi.mock('@/views/ops/resource', async () => {
    const base = await import('@/views/ops/resource/base');
    return { ...base, loadResourceTags: vi.fn().mockResolvedValue([]) };
});
vi.mock('@/views/ops/db/api', () => ({
    dbApi: {
        dbs: { request: apiMocks.dbs },
        tableInfos: { request: apiMocks.tableInfos },
        columnMetadata: { request: apiMocks.columnMetadata },
    },
    dbMaskApi: {
        maskRules: { request: apiMocks.maskRules },
        saveMaskColumn: { request: apiMocks.saveMaskColumn },
        updateMaskColumn: { request: apiMocks.updateMaskColumn },
    },
}));
vi.mock('@/i18n', () => ({ i18n: { global: { t: (key: string) => key } } }));
vi.mock('@/common/request', () => ({ default: { request: vi.fn().mockResolvedValue([]) } }));

const DbSelectTreeStub = defineComponent({
    name: 'DbSelectTreeStub',
    props: {
        dbCode: String,
        instName: String,
        instanceCode: String,
        dbName: String,
        dbType: String,
        tagPath: String,
        nodeKey: String,
        nodeLabel: String,
        databaseOnly: Boolean,
    },
    template: '<div class="db-select-tree-stub" />',
});

const ResourceSelectStub = defineComponent({
    name: 'ResourceSelectStub',
    props: ['modelValue', 'cacheData'],
    emits: ['update:modelValue', 'change'],
    setup(_, { emit, slots }) {
        return () =>
            h('div', { class: 'resource-select-stub' }, [
                slots.iconPrefix?.(),
                h('button', {
                    class: 'select-db',
                    onClick: () => {
                        emit('update:modelValue', buildDbNodeKey('inst-code', 'right', 'app'));
                        emit('change', {
                            key: buildDbNodeKey('inst-code', 'right', 'app'),
                            label: 'app',
                            params: { instCode: 'inst-code', dbCode: 'right', db: 'app', name: 'app', type: 'mysql', tagPath: 'default/' },
                        });
                    },
                }),
            ]);
    },
});

const TagCodePathStub = defineComponent({ props: ['code'], template: '<span class="tag-code-path-stub">{{ code }}</span>' });

const common = {
    cancel: '取消',
    confirm: '确定',
    saveSuccess: '保存成功',
    remark: '备注',
    pleaseInput: '请输入{label}',
    pleaseSelect: '请选择{label}',
};

const i18n = createI18n({
    missingWarn: false,
    fallbackWarn: false,
    legacy: false,
    globalInjection: true,
    locale: 'zh-cn',
    fallbackLocale: 'en',
    messages: { 'zh-cn': { db: zhDb.db, common }, en: { db: enDb.db, common } },
});

const tagRow: DbMaskColumn = {
    id: 1,
    instanceCode: 'inst-code',
    dbCode: 'right',
    dbName: 'app',
    tableName: 't_user',
    columnName: 'phone',
    action: 1,
    ruleId: 0,
    algorithm: 'phone',
    params: '',
    remark: '',
    createTime: '',
    creator: '',
    updateTime: '',
    modifier: '',
};

const mountEditor = (
    data: DbMaskColumn | { instanceCode?: string; dbName?: string } | null,
    initialDb?: { dbCode?: string; nodeKey?: string; instName?: string; instanceCode?: string; dbName?: string },
    realTree = false,
    epTree = false
) =>
    mount(MaskColumnTagEdit, {
        attachTo: document.body,
        props: { visible: true, title: '列标签', data, initialDb },
        global: {
            plugins: [ElementPlus, i18n],
            stubs: epTree
                ? { TagCodePath: TagCodePathStub, SvgIcon: { template: '<i />' } }
                : realTree
                  ? { ResourceSelect: ResourceSelectStub, TagCodePath: TagCodePathStub, SvgIcon: { template: '<i />' } }
                  : { DbSelectTree: DbSelectTreeStub },
        },
    });

const isMaskColumnForm = (value: unknown): value is DbMaskColumnSaveForm => typeof value === 'object' && value !== null && !Array.isArray(value);

const openedForm = (wrapper: ReturnType<typeof mountEditor>) => {
    const drawer = wrapper.findComponent(AutoFormDrawer);
    const form = drawer.emitted('opened')?.[0]?.[0];
    if (!isMaskColumnForm(form)) {
        throw new Error('抽屉未触发 opened');
    }
    return { drawer, form };
};

describe('MaskColumnTagEdit 列标签编辑', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        document.body.replaceChildren();
        i18n.global.locale.value = 'zh-cn';
        apiMocks.dbs.mockResolvedValue({
            list: [{ name: 'app', code: 'right', instanceCode: 'inst-code' }],
        });
        apiMocks.tableInfos.mockResolvedValue([{ tableName: 't_user' }]);
        apiMocks.columnMetadata.mockResolvedValue([{ columnName: 'phone' }]);
        apiMocks.maskRules.mockResolvedValue({ list: [{ id: 3, name: '手机号' }] });
        apiMocks.saveMaskColumn.mockResolvedValue(undefined);
        apiMocks.updateMaskColumn.mockResolvedValue(undefined);
    });

    it('列表预填的实例和库会进入表单，并自动加载表选项', async () => {
        const wrapper = mountEditor({ instanceCode: 'inst-code', dbName: 'app' }, { dbCode: 'right', nodeKey: buildDbNodeKey('inst-code', 'right', 'app'), instName: 'pg-main' });
        await flushPromises();

        const { form } = openedForm(wrapper);
        expect(form).toMatchObject({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app', action: 1 });
        expect(apiMocks.tableInfos).toHaveBeenCalledWith({ dbCode: 'right', db: 'app' });
        expect(wrapper.findComponent(DbSelectTreeStub).props('dbCode')).toBe('right');
        expect(wrapper.findComponent(DbSelectTreeStub).props('nodeKey')).toBe(buildDbNodeKey('inst-code', 'right', 'app'));
        wrapper.unmount();
    });

    it('编辑态按实例和库名反查正确数据库，不误选实例下第一张库记录', async () => {
        const wrapper = mountEditor(tagRow);
        await flushPromises();

        openedForm(wrapper);
        expect(apiMocks.dbs).toHaveBeenCalledWith({ code: 'right' });
        expect(apiMocks.tableInfos).toHaveBeenCalledWith({ dbCode: 'right', db: 'app' });
        expect(apiMocks.columnMetadata).toHaveBeenCalledWith({ dbCode: 'right', db: 'app', tableName: 't_user' });
        expect(wrapper.findComponent(DbSelectTreeStub).props('dbCode')).toBe('right');
        wrapper.unmount();
    });

    it('编辑直接按已存 dbCode 回查，不覆盖标签业务身份', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ name: 'vastbase', code: 'right', database: '', instanceCode: 'inst-code' }],
            total: 1,
        });
        const wrapper = mountEditor(tagRow);
        await flushPromises();
        const { form } = openedForm(wrapper);
        const tree = wrapper.findComponent(DbSelectTreeStub);

        expect(form).toMatchObject({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app' });
        expect(tree.props('dbCode')).toBe('right');
        expect(tree.props('nodeKey')).toBe(buildDbNodeKey('inst-code', 'right', 'app'));
        expect(tree.props('nodeLabel')).toBe('app');
        expect(tree.props('databaseOnly')).toBe(true);
        expect(apiMocks.dbs).toHaveBeenCalledTimes(1);
        wrapper.unmount();
    });

    it('编辑异步反查只水合选择器，不反向覆盖标签业务身份', async () => {
        let resolveDbs!: (value: { list: { name: string; code: string; instanceCode: string }[] }) => void;
        apiMocks.dbs.mockReturnValue(
            new Promise((resolve) => {
                resolveDbs = resolve;
            })
        );

        const wrapper = mountEditor(tagRow);
        const { form } = openedForm(wrapper);
        expect(apiMocks.dbs).toHaveBeenCalledWith({ code: 'right' });

        resolveDbs({ list: [{ name: 'app', code: 'right', instanceCode: 'inst-code' }] });
        await flushPromises();

        expect(form).toMatchObject({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app' });
        expect(wrapper.findComponent(DbSelectTreeStub).props('dbCode')).toBe('right');
        expect(apiMocks.tableInfos).toHaveBeenCalledWith({ dbCode: 'right', db: 'app' });
        expect(apiMocks.columnMetadata).toHaveBeenCalledWith({ dbCode: 'right', db: 'app', tableName: 't_user' });
        wrapper.unmount();
    });

    it('快速切换编辑记录时丢弃旧 code 回查响应', async () => {
        type DbResponse = { list: { name: string; code: string; instanceCode: string }[] };
        const pending = new Map<string, (response: DbResponse) => void>();
        apiMocks.dbs.mockImplementation(({ code }: { code: string }) => new Promise<DbResponse>((resolve) => pending.set(code, resolve)));

        const wrapper = mountEditor(tagRow);
        const { drawer } = openedForm(wrapper);
        const secondForm: DbMaskColumnSaveForm = { ...tagRow, id: 2, instanceCode: 'inst-second', dbCode: 'second', dbName: 'analytics' };
        drawer.vm.$emit('opened', secondForm);
        await flushPromises();

        pending.get('second')!({ list: [{ name: 'second-resource', code: 'second', instanceCode: 'inst-second' }] });
        await flushPromises();
        const tree = wrapper.findComponent(DbSelectTreeStub);
        expect(tree.props('dbCode')).toBe('second');
        expect(tree.props('nodeKey')).toBe(buildDbNodeKey('inst-second', 'second', 'analytics'));

        pending.get('right')!({ list: [{ name: 'first-resource', code: 'right', instanceCode: 'inst-first' }] });
        await flushPromises();
        expect(tree.props('dbCode')).toBe('second');
        expect(tree.props('nodeKey')).toBe(buildDbNodeKey('inst-second', 'second', 'analytics'));
        wrapper.unmount();
    });

    it('真实选择器选库后 instanceCode 进入同一表单并通过必填校验', async () => {
        const wrapper = mountEditor(null, undefined, true);
        await flushPromises();
        const { drawer, form } = openedForm(wrapper);

        await wrapper.find('.select-db').trigger('click');
        expect(form).toMatchObject({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app' });
        form.tableName = 't_user';
        form.columnName = 'phone';
        form.algorithm = 'phone';

        if (!drawer.vm.submit) throw new Error('抽屉未暴露 submit');
        await drawer.vm.submit();
        await flushPromises();

        expect(apiMocks.saveMaskColumn).toHaveBeenCalledWith(
            expect.objectContaining({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app', tableName: 't_user', columnName: 'phone' })
        );
        wrapper.unmount();
    });

    it('真实选择器编辑回填后保留实例身份并可直接提交', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ name: 'app', code: 'right', instanceCode: 'inst-code' }],
            total: 1,
        });
        const wrapper = mountEditor(tagRow, undefined, true);
        await flushPromises();
        const { drawer, form } = openedForm(wrapper);

        expect(form).toMatchObject({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app' });
        if (!drawer.vm.submit) throw new Error('抽屉未暴露 submit');
        await drawer.vm.submit();
        await flushPromises();

        expect(apiMocks.updateMaskColumn).toHaveBeenCalledWith(
            expect.objectContaining({ id: 1, instanceCode: 'inst-code', dbCode: 'right', dbName: 'app', tableName: 't_user', columnName: 'phone' })
        );
        wrapper.unmount();
    });

    it('真实 Element Plus 编辑回显显示库名且保留实例身份', async () => {
        apiMocks.dbs.mockResolvedValue({
            list: [{ name: 'app', code: 'right', instanceCode: 'inst-code' }],
            total: 1,
        });
        const wrapper = mountEditor(tagRow, undefined, false, true);
        await flushPromises();
        const { form } = openedForm(wrapper);

        expect(form).toMatchObject({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app' });
        expect(wrapper.find('.el-select__selection .el-select__placeholder').text()).toBe('app');
        expect(apiMocks.dbs).toHaveBeenCalledTimes(1);
        wrapper.unmount();
    });

    it('新建提交携带预填范围，保存成功后只通知父级刷新一次', async () => {
        const wrapper = mountEditor({ instanceCode: 'inst-code', dbName: 'app' }, { dbCode: 'right', instName: 'pg-main' });
        await flushPromises();
        const { drawer, form } = openedForm(wrapper);
        form.tableName = 't_user';
        form.columnName = 'phone';
        form.algorithm = 'phone';
        form.ruleId = 0;

        if (!drawer.vm.submit) {
            throw new Error('抽屉未暴露 submit');
        }
        await drawer.vm.submit();
        await flushPromises();

        expect(apiMocks.saveMaskColumn).toHaveBeenCalledTimes(1);
        expect(apiMocks.saveMaskColumn).toHaveBeenCalledWith(
            expect.objectContaining({ instanceCode: 'inst-code', dbCode: 'right', dbName: 'app', tableName: 't_user', columnName: 'phone' })
        );
        expect(apiMocks.updateMaskColumn).not.toHaveBeenCalled();
        expect(wrapper.emitted('val-change')).toHaveLength(1);
        wrapper.unmount();
    });

    it('豁免动作不要求规则或算法，提交时清空绑定字段并更新原标签', async () => {
        const wrapper = mountEditor({ ...tagRow, ruleId: 3, algorithm: 'phone', params: '{"keepFirst":3}' });
        await flushPromises();
        const { drawer, form } = openedForm(wrapper);
        form.action = 2;

        if (!drawer.vm.submit) {
            throw new Error('抽屉未暴露 submit');
        }
        await drawer.vm.submit();
        await flushPromises();

        expect(apiMocks.updateMaskColumn).toHaveBeenCalledTimes(1);
        expect(apiMocks.updateMaskColumn).toHaveBeenCalledWith(expect.objectContaining({ id: 1, action: 2, ruleId: 0, algorithm: '' }));
        expect(apiMocks.saveMaskColumn).not.toHaveBeenCalled();
        expect(wrapper.emitted('val-change')).toHaveLength(1);
        wrapper.unmount();
    });
});
