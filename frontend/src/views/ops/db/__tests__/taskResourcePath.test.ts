import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h, type PropType } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import SyncTaskList from '../sync/SyncTaskList.vue';
import DbTransferList from '../transfer/DbTransferList.vue';
import zhDb from '@/i18n/zh-cn/db';
import zhCommon from '@/i18n/zh-cn/common';
import type { DataSyncTaskListVO, DbTransferTaskListVO } from '../types';
import TagCodePath from '@/views/ops/component/TagCodePath.vue';

const apiMocks = vi.hoisted(() => ({
    syncTasks: vi.fn(),
    transferTasks: vi.fn(),
}));
const tagMocks = vi.hoisted(() => ({ listByQuery: vi.fn() }));
vi.mock('@/views/ops/tag/api', () => ({ tagApi: { listByQuery: { request: tagMocks.listByQuery } } }));

vi.mock('@/components/auth/auth', () => ({ hasPerms: () => ({}) }));
vi.mock('@/views/ops/db/sync/api', () => ({
    dbSyncApi: {
        datasyncTasks: { request: apiMocks.syncTasks },
        runDatasyncTask: { request: vi.fn() },
        stopDatasyncTask: { request: vi.fn() },
        deleteDatasyncTask: { request: vi.fn() },
        updateDatasyncTaskStatus: { request: vi.fn() },
    },
}));
vi.mock('@/views/ops/db/transfer/api', () => ({
    dbTransferApi: {
        dbTransferTasks: { request: apiMocks.transferTasks },
        runDbTransferTask: { request: vi.fn() },
        stopDbTransferTask: { request: vi.fn() },
        deleteDbTransferTask: { request: vi.fn() },
        updateDbTransferTaskStatus: { request: vi.fn() },
        verifyDbTransferTask: { request: vi.fn() },
    },
    buildTransferFileDownloadUrl: vi.fn(),
}));
vi.mock('../sync/SyncTaskEdit.vue', () => ({ __esModule: true, default: defineComponent({ template: '<div />' }) }));
vi.mock('../sync/SyncTaskLog.vue', () => ({ __esModule: true, default: defineComponent({ template: '<div />' }) }));
vi.mock('../transfer/DbTransferEdit.vue', () => ({ __esModule: true, default: defineComponent({ template: '<div />' }) }));
vi.mock('../transfer/DbTransferFile.vue', () => ({ __esModule: true, default: defineComponent({ template: '<div />' }) }));
vi.mock('../transfer/DbTransferLog.vue', () => ({ __esModule: true, default: defineComponent({ template: '<div />' }) }));

const DataTableStub = defineComponent({
    name: 'DataTableStub',
    props: {
        pageApi: { type: Object as PropType<{ request: (params: Record<string, unknown>) => Promise<unknown> }>, required: true },
        queryForm: { type: Object as PropType<Record<string, unknown>>, required: true },
    },
    setup(_, { slots }) {
        return () =>
            h('div', { class: 'data-table-stub' }, [
                h('div', { class: 'src-cell' }, slots.srcDb?.({ data: syncRow })),
                h('div', { class: 'target-cell' }, slots.targetTable?.({ data: syncRow }) ?? slots.targetDb?.({ data: transferRow })),
                ...(slots.tableHeader?.() ?? []),
            ]);
    },
});

const TagCodePathStub = defineComponent({
    name: 'TagCodePathStub',
    props: { code: { type: String, default: '' }, autoFold: Boolean },
    template: '<span class="tag-code-path-stub" :data-auto-fold="autoFold">{{ code }}</span>',
});

const i18n = createI18n({
    missingWarn: false,
    fallbackWarn: false,
    legacy: false,
    globalInjection: true,
    locale: 'zh-cn',
    messages: { 'zh-cn': { db: zhDb.db, common: zhCommon.common } },
});

const syncRow: DataSyncTaskListVO = {
    id: 1,
    taskName: 'sync-task',
    cron: '0 0 * * *',
    syncMode: 1,
    status: 1,
    recentState: 1,
    runningState: 2,
    srcDbId: 11,
    srcDbCode: 'src-code',
    srcDbName: 'src_db',
    srcDbType: 'mysql',
    targetDbId: 12,
    targetDbCode: 'target-code',
    targetDbName: 'target_db',
    targetTableName: 't_user',
    targetDbType: 'pgsql',
    updField: 'id',
    updFieldVal: '0',
    pageSize: 100,
    duplicateStrategy: -1,
    biDirEnabled: false,
    reverseTaskId: 0,
    createTime: '',
    creator: 'admin',
    updateTime: '',
    modifier: 'admin',
};

const transferRow: DbTransferTaskListVO = {
    id: 2,
    createTime: '',
    creator: 'admin',
    updateTime: '',
    modifier: 'admin',
    taskName: 'transfer-task',
    cronEnabled: -1,
    cron: '',
    mode: 1,
    targetFileDbType: '',
    fileSaveDays: 0,
    status: 1,
    runningState: 0,
    logId: 0,
    checkedKeys: 'all',
    deleteTable: 1,
    nameCase: 1,
    strategy: 1,
    concurrency: 4,
    srcDbId: 11,
    srcDbCode: 'src-code',
    srcDbName: 'src_db',
    srcDbType: 'mysql',
    targetDbId: 12,
    targetDbCode: 'target-code',
    targetDbName: 'target_db',
    targetDbType: 'pgsql',
};

const mountList = (component: typeof SyncTaskList | typeof DbTransferList) =>
    mount(component, {
        attachTo: document.body,
        global: {
            plugins: [ElementPlus, i18n],
            directives: { auth: () => {} },
            stubs: {
                DataTable: DataTableStub,
                TagCodePath: TagCodePathStub,
                SvgIcon: { template: '<i />' },
            },
        },
    });

describe('同步与迁移列表资源路径展示', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        document.body.replaceChildren();
        Object.assign(transferRow, {
            mode: 1,
            targetFileDbType: '',
            targetDbCode: 'target-code',
            targetDbId: 12,
            targetDbName: 'target_db',
            targetDbType: 'pgsql',
        });
        apiMocks.syncTasks.mockResolvedValue({ list: [syncRow], total: 1 });
        apiMocks.transferTasks.mockResolvedValue({ list: [transferRow], total: 1 });
    });

    it('同步列表按稳定 code 展示源/目标最新路径，并保留库表名', async () => {
        const wrapper = mountList(SyncTaskList);
        await flushPromises();

        expect(wrapper.find('.src-cell .tag-code-path-stub').text()).toBe('src-code');
        expect(wrapper.find('.src-cell .tag-code-path-stub').attributes('data-auto-fold')).toBe('false');
        expect(wrapper.find('.src-cell').text()).toContain('src_db');
        expect(wrapper.find('.target-cell .tag-code-path-stub').text()).toBe('target-code');
        expect(wrapper.find('.target-cell .tag-code-path-stub').attributes('data-auto-fold')).toBe('false');
        expect(wrapper.find('.target-cell').text()).toContain('target_db.t_user');
        wrapper.unmount();
    });

    it('迁移列表按稳定 code 展示源/目标最新路径，并保留库名', async () => {
        const wrapper = mountList(DbTransferList);
        await flushPromises();

        expect(wrapper.find('.src-cell .tag-code-path-stub').text()).toBe('src-code');
        expect(wrapper.find('.src-cell .tag-code-path-stub').attributes('data-auto-fold')).toBe('false');
        expect(wrapper.find('.src-cell').text()).toContain('src_db');
        expect(wrapper.find('.target-cell .tag-code-path-stub').text()).toBe('target-code');
        expect(wrapper.find('.target-cell .tag-code-path-stub').attributes('data-auto-fold')).toBe('false');
        expect(wrapper.find('.target-cell').text()).toContain('target_db');
        wrapper.unmount();
    });

    it('文件迁移只展示目标方言，不渲染残留的目标库路径', async () => {
        Object.assign(transferRow, { mode: 2, targetFileDbType: 'mysql', targetDbCode: 'stale-target-code' });
        const wrapper = mountList(DbTransferList);
        await flushPromises();

        expect(wrapper.find('.src-cell .tag-code-path-stub').text()).toBe('src-code');
        expect(wrapper.find('.target-cell .tag-code-path-stub').exists()).toBe(false);
        expect(wrapper.find('.target-cell').text()).toContain('MySQL');
        expect(wrapper.find('.target-cell').text()).not.toContain('stale-target-code');
        wrapper.unmount();
    });
});

describe('TagCodePath 异步路径', () => {
    it('快速切换 code 时丢弃旧响应，不覆盖新资源路径', async () => {
        type TagInfo = { code: string; codePath: string; name: string };
        let resolveFirst!: (value: TagInfo[]) => void;
        const firstResponse = new Promise<TagInfo[]>((resolve) => {
            resolveFirst = resolve;
        });
        tagMocks.listByQuery.mockReset();
        tagMocks.listByQuery.mockImplementation((params: { codes?: string; tagPaths?: string[] }) => {
            // 真实接口回包带 code（合批加载器按 codePath 与 code 两个维度建索引分发）
            if (params.codes === 'first') return firstResponse;
            if (params.codes === 'second') return Promise.resolve([{ code: 'second', codePath: 'default/second/', name: 'Second' }]);
            return Promise.resolve(
                (params.tagPaths ?? []).map((codePath) => ({
                    code: codePath.split('/').filter(Boolean).pop() ?? '',
                    codePath,
                    name: codePath.endsWith('/second/') ? 'Second' : 'Default',
                }))
            );
        });

        const wrapper = mount(TagCodePath, {
            props: { code: 'first' },
            global: {
                plugins: [ElementPlus],
                stubs: {
                    TagPathItem: { props: ['path'], template: '<span class="tag-path-item">{{ path.map((item) => item.name).join("/") }}</span>' },
                    SvgIcon: { template: '<i />' },
                },
            },
        });
        await flushPromises();
        await wrapper.setProps({ code: 'second' });
        await flushPromises();
        expect(wrapper.text()).toContain('Second');

        resolveFirst([{ code: 'first', codePath: 'default/first/', name: 'First' }]);
        await flushPromises();
        expect(wrapper.text()).toContain('Second');
        expect(wrapper.text()).not.toContain('First');
        wrapper.unmount();
    });
});
