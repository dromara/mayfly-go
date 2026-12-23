import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h, onMounted, type PropType } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import { createPinia, setActivePinia } from 'pinia';
import { useUserInfo } from '@/store/userInfo';
import MaskRuleList from '../MaskRuleList.vue';
import zhDb from '@/i18n/zh-cn/db';
import enDb from '@/i18n/en/db';

const apiMocks = vi.hoisted(() => ({
    maskRules: vi.fn(),
    maskColumns: vi.fn(),
}));

vi.mock('@/views/ops/db/api', () => ({
    dbApi: {},
    dbMaskApi: {
        maskRules: { request: apiMocks.maskRules },
        maskColumns: { request: apiMocks.maskColumns },
        saveMaskRule: { request: vi.fn() },
        updateMaskRule: { request: vi.fn() },
        deleteMaskRule: { request: vi.fn() },
        saveMaskColumn: { request: vi.fn() },
        updateMaskColumn: { request: vi.fn() },
        deleteMaskColumn: { request: vi.fn() },
    },
}));

// defineAsyncComponent 动态 import 的 mock 必须声明 ESM 语义，否则 Vue 会把整个 mock 对象当组件渲染。
vi.mock('../MaskRuleEdit.vue', () => ({
    __esModule: true,
    default: defineComponent({ name: 'MaskRuleEditStub', props: ['data', 'visible', 'title'], template: '<div class="rule-edit-stub" />' }),
}));
vi.mock('../MaskColumnTagEdit.vue', () => ({
    __esModule: true,
    default: defineComponent({ name: 'MaskColumnTagEditStub', props: ['data', 'initialDb', 'visible', 'title'], template: '<div class="tag-edit-stub" />' }),
}));
vi.mock('@/hooks/useI18n', () => ({
    Msg: { operateSuccess: vi.fn(), deleteSuccess: vi.fn() },
    useI18nDeleteConfirm: vi.fn(),
}));

type TestApi = { request: (params: Record<string, unknown>) => Promise<unknown> };

/** 保留 DataTable 的挂载即查询契约，便于验证页面是否仍会发出缺少 instanceCode 的请求。 */
const DataTableStub = defineComponent({
    name: 'DataTableStub',
    props: {
        pageApi: { type: Object as PropType<TestApi>, required: true },
        queryForm: { type: Object as PropType<Record<string, unknown>>, required: true },
        searchItems: { type: Array as PropType<{ prop: string; slot?: string }[]>, default: () => [] },
        columns: { type: Array as PropType<Record<string, unknown>[]>, default: () => [] },
        beforeQueryFn: Function as PropType<(params: Record<string, unknown>) => Record<string, unknown>>,
        lazy: Boolean,
    },
    emits: { 'update:queryForm': (value: Record<string, unknown>) => true },
    setup(props, { slots }) {
        const getQuery = () => (props.beforeQueryFn ? props.beforeQueryFn(props.queryForm) : props.queryForm);
        onMounted(async () => {
            if (!props.lazy) {
                await props.pageApi.request(getQuery());
            }
        });
        const search = async () => {
            await props.pageApi.request(getQuery());
        };
        // 与 DataTable.reset 同形：清掉 queryForm 中所有非分页字段后立即重新查询。
        const reset = async () => {
            for (const key of Object.keys(props.queryForm)) {
                if (key !== 'pageNum' && key !== 'pageSize') {
                    props.queryForm[key] = null;
                }
            }
            await props.pageApi.request(getQuery());
        };
        return () =>
            h('div', { class: 'data-table-stub' }, [
                h('div', { class: 'search-slots' }, slots.tagDatabaseFilter?.() ?? []),
                ...(slots.instanceCode
                    ? [
                          h(
                              'div',
                              { class: 'instance-cell' },
                              slots.instanceCode({
                                  data: {
                                      instanceCode: 'inst-7',
                                      dbCode: 'db-7',
                                  },
                              })
                          ),
                      ]
                    : []),
                h('button', { class: 'search-stub', onClick: search }),
                h('button', { class: 'reset-stub', onClick: reset }),
                ...(slots.tableHeader?.() ?? []),
            ]);
    },
});

const DbSelectTreeStub = defineComponent({
    name: 'DbSelectTreeStub',
    emits: {
        'update:dbCode': (value: string) => true,
        'update:instName': (value: string) => true,
        'update:instanceCode': (value: string | undefined) => true,
        'update:dbName': (value: string) => true,
        'update:dbType': (value: string) => true,
        'update:tagPath': (value: string) => true,
        selectDb: (value: Record<string, unknown>) => true,
    },
    setup(_, { emit }) {
        const select = (instanceCode: string, dbCode: string, dbName: string) => {
            emit('update:dbCode', dbCode);
            emit('update:instanceCode', instanceCode);
            emit('update:dbName', dbName);
            emit('update:instName', `instance-${instanceCode}`);
            emit('update:dbType', 'mysql');
            emit('update:tagPath', 'default/');
            emit('selectDb', {
                instCode: instanceCode,
                dbCode,
                db: dbName,
                name: `instance-${instanceCode}`,
                type: 'mysql',
                tagPath: 'default/',
                nodeKey: `${instanceCode}.${dbCode}.${dbName}`,
            });
        };
        const clear = () => {
            emit('update:dbCode', '');
            emit('update:instanceCode', undefined);
            emit('update:dbName', '');
            emit('update:instName', '');
            emit('update:dbType', '');
            emit('update:tagPath', '');
        };
        return () =>
            h('div', { class: 'db-select-tree-stub' }, [
                h('button', { class: 'select-db-7', onClick: () => select('inst-7', 'right', 'app') }),
                h('button', { class: 'select-db-8', onClick: () => select('inst-8', 'other', 'other') }),
                h('button', { class: 'clear-db', onClick: clear }),
            ]);
    },
});

const common = {
    create: '创建',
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

const mountList = () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    // 权限门控（v-auth / canSave）按真实授权态走：本套用例覆盖的是编辑态交互
    useUserInfo().userInfo.permissions = ['db:mask:save', 'db:mask:del'];
    return mount(MaskRuleList, {
        attachTo: document.body,
        global: {
            plugins: [pinia, ElementPlus, i18n],
            stubs: {
                DataTable: DataTableStub,
                DbSelectTree: DbSelectTreeStub,
                TagCodePath: { props: ['code'], template: '<div class="tag-code-path-stub">{{ code }}</div>' },
            },
        },
    });
};

describe('MaskRuleList 列标签实例查询', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        document.body.replaceChildren();
        i18n.global.locale.value = 'zh-cn';
        apiMocks.maskRules.mockResolvedValue({ list: [], total: 0 });
        apiMocks.maskColumns.mockResolvedValue({ list: [], total: 0 });
    });

    it('首屏默认展示全部列标签，数据库树只是可选筛选', async () => {
        const wrapper = mountList();
        await flushPromises();

        expect(apiMocks.maskRules).toHaveBeenCalledTimes(1);
        expect(apiMocks.maskColumns).toHaveBeenCalledTimes(1);
        expect(apiMocks.maskColumns.mock.calls[0][0]).not.toHaveProperty('instanceCode');
        expect(apiMocks.maskColumns.mock.calls[0][0]).not.toHaveProperty('dbCode');
        expect(wrapper.findAllComponents(DataTableStub)).toHaveLength(2);
        expect(wrapper.find('.el-empty').exists()).toBe(false);
        expect(wrapper.findComponent(DbSelectTreeStub).exists()).toBe(true);
        expect(wrapper.findAllComponents(DataTableStub)[1].props('searchItems')?.[0]).toMatchObject({ prop: 'dbCode', slot: 'tagDatabaseFilter' });
        expect(wrapper.findComponent({ name: 'ElSelect' }).exists()).toBe(false);
        wrapper.unmount();
    });

    it('实例/库列直接按数据库 code 展示完整资源路径', async () => {
        const wrapper = mountList();
        await flushPromises();

        expect(wrapper.find('.tag-code-path-stub').text()).toBe('db-7');
        wrapper.unmount();
    });

    it('生效范围列按真实文案自适应并允许更宽', async () => {
        const wrapper = mountList();
        await flushPromises();
        const tagTable = wrapper.findAllComponents(DataTableStub)[1];
        const scope = tagTable.props('columns')?.find((column) => column.prop === 'scope');

        expect(scope).toMatchObject({ autoWidth: true, flexible: true, autoWidthLimit: 600 });
        expect(scope?.measureContentWidth).toBeTypeOf('function');
        wrapper.unmount();
    });

    it('选中数据库后按 instanceCode 筛选列标签', async () => {
        const wrapper = mountList();
        await flushPromises();

        await wrapper.find('.select-db-7').trigger('click');
        await flushPromises();
        const tagTable = wrapper.findAllComponents(DataTableStub)[1];

        expect(apiMocks.maskColumns).toHaveBeenCalledTimes(1);
        await tagTable.find('.search-stub').trigger('click');
        await flushPromises();

        expect(apiMocks.maskColumns).toHaveBeenCalledTimes(2);
        expect(apiMocks.maskColumns).toHaveBeenLastCalledWith(expect.objectContaining({ instanceCode: 'inst-7', pageNum: 1 }));
        expect(apiMocks.maskColumns.mock.calls[1][0]).not.toHaveProperty('dbCode');
        expect(wrapper.findAllComponents(DataTableStub)).toHaveLength(2);
        wrapper.unmount();
    });

    it('表格重置清空数据库筛选并恢复全量查询', async () => {
        const wrapper = mountList();
        await flushPromises();
        await wrapper.find('.select-db-7').trigger('click');
        await flushPromises();
        const tagTable = wrapper.findAllComponents(DataTableStub)[1];
        tagTable.props('queryForm').dbName = 'old_db';

        await tagTable.find('.reset-stub').trigger('click');
        await flushPromises();

        expect(apiMocks.maskColumns).toHaveBeenCalledTimes(2);
        expect(apiMocks.maskColumns.mock.calls[1][0]).not.toHaveProperty('instanceCode');
        expect(apiMocks.maskColumns.mock.calls[1][0]).not.toHaveProperty('dbCode');
        expect(apiMocks.maskColumns).toHaveBeenLastCalledWith(expect.objectContaining({ dbName: null, pageNum: 1 }));
        expect(tagTable.props('queryForm').dbCode).toBeNull();
        wrapper.unmount();
    });

    it('规则搜索使用后端实际接收的 keyword 维度', async () => {
        const wrapper = mountList();
        await flushPromises();

        const ruleTable = wrapper.findAllComponents(DataTableStub)[0];
        expect(ruleTable.props('queryForm')).toHaveProperty('keyword', '');
        expect(ruleTable.props('queryForm')).not.toHaveProperty('pattern');
        wrapper.unmount();
    });

    it('从列表选择数据库后新建列标签会预填当前实例和库', async () => {
        const wrapper = mountList();
        await flushPromises();
        await wrapper.find('.select-db-7').trigger('click');
        await flushPromises();

        const tagTable = wrapper.findAllComponents(DataTableStub)[1];
        const createButton = tagTable.findAll('button').find((button) => button.text() === '创建');
        if (!createButton) {
            throw new Error('列标签工具条缺少创建按钮');
        }
        await createButton.trigger('click');

        const editor = wrapper.findComponent({ name: 'MaskColumnTagEditStub' });
        expect(editor.props('data')).toEqual({ instanceCode: 'inst-7', dbCode: 'right', dbName: 'app' });
        expect(editor.props('initialDb')).toMatchObject({
            dbCode: 'right',
            instanceCode: 'inst-7',
            dbName: 'app',
            nodeKey: 'inst-7.right.app',
            instName: 'instance-inst-7',
        });
        wrapper.unmount();
    });

    it('切换实例重置旧筛选，清空实例后恢复全量查询', async () => {
        const wrapper = mountList();
        await flushPromises();
        await wrapper.find('.select-db-7').trigger('click');
        await flushPromises();
        const tagTable = wrapper.findAllComponents(DataTableStub)[1];
        await tagTable.find('.search-stub').trigger('click');
        await flushPromises();
        tagTable.props('queryForm').dbName = 'old_db';
        tagTable.props('queryForm').tableName = 'old_table';
        tagTable.props('queryForm').columnName = 'old_column';
        tagTable.props('queryForm').pageNum = 3;

        await wrapper.find('.select-db-8').trigger('click');
        await flushPromises();
        await tagTable.find('.search-stub').trigger('click');
        await flushPromises();

        expect(apiMocks.maskColumns).toHaveBeenCalledTimes(3);
        expect(apiMocks.maskColumns).toHaveBeenLastCalledWith(
            expect.objectContaining({ instanceCode: 'inst-8', dbName: '', tableName: '', columnName: '', pageNum: 1 })
        );

        await wrapper.find('.clear-db').trigger('click');
        await flushPromises();
        await tagTable.find('.search-stub').trigger('click');
        await flushPromises();

        expect(apiMocks.maskColumns).toHaveBeenCalledTimes(4);
        expect(apiMocks.maskColumns.mock.calls[3][0]).not.toHaveProperty('instanceCode');
        expect(wrapper.findAllComponents(DataTableStub)).toHaveLength(2);
        expect(wrapper.find('.el-empty').exists()).toBe(false);
        wrapper.unmount();
    });
});
