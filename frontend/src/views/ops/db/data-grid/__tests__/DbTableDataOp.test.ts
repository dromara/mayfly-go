import { describe, expect, it, vi, beforeEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import { createPinia } from 'pinia';

/**
 * 数据网格的请求序号与分页下限
 *
 * 翻页/刷新时旧请求可能还在路上：先发的那页（慢）后到，会把后发的那页（快）结果覆盖掉，
 * 界面上就是「第 2 页却显示第 1 页的数据」。序号是唯一的裁决依据。
 *
 * 这里钉三条：
 * 1. 迟到响应被丢弃（旧请求后到不得覆盖新请求的结果）；
 * 2. 新请求发起时中断上一次（signal.aborted 为真）；
 * 3. count 失败保留原有分页与数据（不得把页码算成 0 也不得清空表格）。
 */

// mock 工厂在模块导入时即被求值，故用 vi.hoisted 提前准备可被工厂引用的桩
const h = vi.hoisted(() => ({
    runSql: vi.fn(),
    loadColumns: vi.fn(async () => [] as any[]),
    getDefaultSelectSql: vi.fn((db: string, table: string) => `select * from ${table}`),
    getDefaultCountSql: vi.fn((table: string) => `select count(*) as count from ${table}`),
    msgError: vi.fn(),
}));

vi.mock('@/hooks/useI18n', () => ({ Msg: { error: (...args: unknown[]) => h.msgError(...args), success: vi.fn() } }));

vi.mock('@/views/ops/db/db', () => ({
    DbInst: {
        DefaultLimit: 20,
        isNumber: () => false,
        getInst: () => ({
            loadColumns: h.loadColumns,
            runSql: h.runSql,
            getDefaultSelectSql: h.getDefaultSelectSql,
            getDefaultCountSql: h.getDefaultCountSql,
            getDialect: () => ({}),
        }),
    },
}));

import DbTableDataOp from '../DbTableDataOp.vue';

const i18n = createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'en', messages: { en: {} } });

interface PendingQuery {
    sql: string;
    signal: AbortSignal;
    resolve: (v: unknown) => void;
}

/**
 * 组件实例上可用的内部状态与动作。
 *
 * script setup 的顶层绑定不进组件实例的公开类型，但运行时就在 wrapper.vm 上；
 * 这里显式声明用到的几个，避免测试里散落 any。
 */
interface OpVm {
    pageNum: number;
    datas: Record<string, unknown>[];
    handleEndPage: () => Promise<void>;
}

const pending: PendingQuery[] = [];

const mountOp = async () => {
    const wrapper = mount(DbTableDataOp, {
        props: { dbCode: 'db_1', dbName: 'db1', tableName: 't1' },
        global: {
            plugins: [createPinia(), i18n, ElementPlus],
            stubs: {
                DbTableData: true,
                DbTableDataForm: true,
                DbTableDataImport: true,
                DbTableFilterBuilder: true,
                SvgIcon: { template: '<i />' },
            },
        },
    });
    await flushPromises();
    return wrapper;
};

describe('DbTableDataOp 请求序号与分页', () => {
    beforeEach(() => {
        pending.length = 0;
        h.runSql.mockReset();
        h.loadColumns.mockClear();
        h.msgError.mockClear();
        h.runSql.mockImplementation((db: string, sql: string, _remark: string, _atomic: boolean, signal: AbortSignal) => {
            // count 语句直接失败（用于 count 失败场景），其余查询挂在手上由用例决定何时返回
            if (/count/i.test(sql)) {
                return Promise.reject(new Error('count failed'));
            }
            return new Promise((resolve) => {
                pending.push({ sql, signal, resolve });
            });
        });
    });

    it('迟到响应被丢弃：先发后到的旧页不得覆盖新页数据', async () => {
        const wrapper = await mountOp();
        const vm = wrapper.vm as unknown as OpVm;
        expect(pending).toHaveLength(1);

        // 翻到第 2 页 → 触发第二次查询
        vm.pageNum = 2;
        await flushPromises();
        expect(pending).toHaveLength(2);

        // 后发的那页先返回
        pending[1].resolve([{ res: [{ id: 'page2' }] }]);
        await flushPromises();
        expect(vm.datas).toEqual([{ id: 'page2' }]);

        // 先发的那页后到：必须被丢弃，不得覆盖当前页
        pending[0].resolve([{ res: [{ id: 'page1' }] }]);
        await flushPromises();
        expect(vm.datas).toEqual([{ id: 'page2' }]);
    });

    it('新请求发起时中断上一次未完成的查询', async () => {
        const wrapper = await mountOp();
        const vm = wrapper.vm as unknown as OpVm;
        vm.pageNum = 2;
        await flushPromises();

        expect(pending[0].signal.aborted).toBe(true);
        expect(pending[1].signal.aborted).toBe(false);
    });

    it('count 失败：保留原有分页与表格数据，不把页码算成 0', async () => {
        const wrapper = await mountOp();
        const vm = wrapper.vm as unknown as OpVm;
        pending[0].resolve([{ res: [{ id: 'row1' }] }]);
        await flushPromises();

        vm.pageNum = 2;
        await flushPromises();
        pending[1].resolve([{ res: [{ id: 'row2' }] }]);
        await flushPromises();

        // 跳末页：count 失败时不得改动当前分页
        await vm.handleEndPage();
        await flushPromises();

        expect(h.msgError).toHaveBeenCalled();
        expect(vm.pageNum).toBe(2);
        expect(vm.datas).toEqual([{ id: 'row2' }]);
    });
});
