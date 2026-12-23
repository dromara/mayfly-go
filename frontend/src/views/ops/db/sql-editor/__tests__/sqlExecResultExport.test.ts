import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus, { ElDropdown } from 'element-plus';
import { createI18n } from 'vue-i18n';
import { defineComponent, h } from 'vue';

const exportQueryResult = vi.fn();
vi.mock('@/views/ops/db/core/queryExport', async () => {
    const actual = await vi.importActual<typeof import('@/views/ops/db/core/queryExport')>('@/views/ops/db/core/queryExport');
    return { ...actual, exportQueryResult: (...args: unknown[]) => exportQueryResult(...args) };
});

import SqlExecResultTabs from '../SqlExecResultTabs.vue';

const i18n = createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'en', messages: { en: {} } });

const DbTableDataStub = defineComponent({
    name: 'DbTableData',
    setup: () => () => h('div', { class: 'db-table-data-stub' }),
});

const makeTab = (overrides: Record<string, unknown> = {}) => ({
    id: 1,
    sql: 'select * from big',
    data: [{ id: 1 }],
    table: 'big',
    tableColumn: [{ columnName: 'id', key: 'id', show: true }],
    errorMsg: '',
    notice: '',
    cancelled: false,
    truncated: true,
    rowLimit: 100,
    exportSql: 'select * from big',
    hasUpdatedFields: false,
    needApprovalSqls: [],
    dbTableRef: null,
    ...overrides,
});

const mountResultTabs = (tab: Record<string, unknown> = makeTab()) =>
    mount(SqlExecResultTabs, {
        props: {
            execResTabs: [tab] as never,
            activeTab: 1,
            dbCode: 'db_1',
            db: 'mayfly_go',
            tableDataEmptyText: '',
        },
        global: {
            plugins: [i18n, ElementPlus],
            stubs: {
                DbTableData: DbTableDataStub,
                SvgIcon: { template: '<i />' },
                ElPopover: { template: '<div><slot /></div>' },
            },
        },
    });

describe('结果页签截断条导出全量', () => {
    beforeEach(() => {
        exportQueryResult.mockReset();
    });

    it('按菜单选中的格式请求全量导出，并在导出期间禁用重复触发', async () => {
        let finishExport: (value: boolean) => void = () => undefined;
        exportQueryResult.mockImplementation(
            () =>
                new Promise<boolean>((resolve) => {
                    finishExport = resolve;
                })
        );
        const wrapper = mountResultTabs();
        const dropdown = wrapper.findComponent(ElDropdown);
        expect(dropdown.exists()).toBe(true);
        expect(dropdown.props('disabled')).toBe(false);

        await dropdown.vm.$emit('command', 'xlsx');
        expect(exportQueryResult).toHaveBeenCalledWith({
            dbCode: 'db_1',
            db: 'mayfly_go',
            sql: 'select * from big',
            format: 'xlsx',
        });
        expect(dropdown.props('disabled')).toBe(true);

        await dropdown.vm.$emit('command', 'csv');
        expect(exportQueryResult).toHaveBeenCalledTimes(1);

        finishExport(true);
        await flushPromises();
        expect(dropdown.props('disabled')).toBe(false);
    });

    it('未截断或缺少可导出 SQL 时不渲染导出入口', () => {
        const wrapper = mountResultTabs(makeTab({ id: 2, truncated: false }));
        expect(wrapper.findComponent(ElDropdown).exists()).toBe(false);

        const noSql = mountResultTabs(makeTab({ id: 3, exportSql: '' }));
        expect(noSql.findComponent(ElDropdown).exists()).toBe(false);
    });
});
