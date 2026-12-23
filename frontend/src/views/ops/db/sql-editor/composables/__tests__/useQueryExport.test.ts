import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('vue-i18n', async (importOriginal) => {
    const actual = await importOriginal<typeof import('vue-i18n')>();
    return { ...actual, useI18n: () => ({ t: (key: string) => key }) };
});

const errors = vi.fn();
vi.mock('@/hooks/useI18n', () => ({
    Msg: {
        error: (...args: unknown[]) => errors(...args),
        success: vi.fn(),
    },
}));

const exportQueryResult = vi.fn();
vi.mock('@/views/ops/db/core/queryExport', async () => {
    const actual = await vi.importActual<typeof import('@/views/ops/db/core/queryExport')>('@/views/ops/db/core/queryExport');
    return { ...actual, exportQueryResult: (...args: unknown[]) => exportQueryResult(...args) };
});

import { registerQueryExportActions, useQueryExport, type QueryExportMenuAction } from '../useQueryExport';

const setup = (sqls: string[]) =>
    useQueryExport({
        dbCode: 'db_1',
        dbName: 'mayfly_go',
        getSql: () => sqls,
    });

describe('useQueryExport 按当前 SQL 直接导出', () => {
    beforeEach(() => {
        errors.mockReset();
        exportQueryResult.mockReset();
    });

    it('空 SQL：提示先选句/定位光标，不发导出请求', async () => {
        const { onExportQuery } = setup([]);

        await onExportQuery('xlsx');
        expect(errors).toHaveBeenCalledWith('db.exportNoSql');
        expect(exportQueryResult).not.toHaveBeenCalled();
    });

    it('多条 SQL：拒绝猜测导哪一条，提示只选单条', async () => {
        const { onExportQuery } = setup(['select 1', 'select 2']);

        await onExportQuery('xlsx');
        expect(errors).toHaveBeenCalledWith('db.exportSingleSqlOnly');
        expect(exportQueryResult).not.toHaveBeenCalled();
    });

    it('单条 SQL：把格式与库/SQL 原样交给导出链路', async () => {
        exportQueryResult.mockResolvedValue(true);
        const { onExportQuery } = setup(['select 1 as v']);

        await onExportQuery('xlsx');
        expect(exportQueryResult).toHaveBeenCalledWith({
            dbCode: 'db_1',
            db: 'mayfly_go',
            sql: 'select 1 as v',
            format: 'xlsx',
        });
    });

    it('导出进行中再次触发被忽略，请求结束后可再次导出', async () => {
        let finish: (value: boolean) => void = () => undefined;
        exportQueryResult.mockImplementation(
            () =>
                new Promise<boolean>((resolve) => {
                    finish = resolve;
                })
        );
        const { onExportQuery } = setup(['select 1']);

        const first = onExportQuery('csv');
        const second = onExportQuery('json');
        expect(exportQueryResult).toHaveBeenCalledTimes(1);

        finish(true);
        await Promise.all([first, second]);

        exportQueryResult.mockResolvedValue(true);
        await onExportQuery('json');
        expect(exportQueryResult).toHaveBeenCalledTimes(2);
    });

    it('导出链路意外抛错：兜底提示并允许后续再次导出', async () => {
        exportQueryResult.mockRejectedValue(new Error('boom'));
        const { onExportQuery } = setup(['select 1']);

        await onExportQuery('xlsx');
        expect(errors).toHaveBeenCalledWith('db.exportFailed');

        exportQueryResult.mockResolvedValue(true);
        await onExportQuery('csv');
        expect(exportQueryResult).toHaveBeenCalledTimes(2);
    });
});

describe('registerQueryExportActions 右键菜单注册', () => {
    it('按格式单一真源注册三项，排在保存 SQL 之后、AI 动作之前，点击回传对应格式', async () => {
        const actions: QueryExportMenuAction[] = [];
        const editor = {
            addAction: (action: QueryExportMenuAction) => {
                actions.push(action);
                return { dispose: () => undefined };
            },
        };
        const onExport = vi.fn(async () => undefined);
        const t = (key: string, named?: Record<string, string>) => (named ? `${key}:${named.format}` : key);

        registerQueryExportActions(editor, { t, getKey: () => 'k1', onExport });

        expect(actions.map((a) => a.id)).toEqual([
            'export-query-xlsx-action-k1',
            'export-query-csv-action-k1',
            'export-query-json-action-k1',
        ]);
        expect(actions.map((a) => a.label)).toEqual([
            'db.exportQueryMenu:db.exportExcel',
            'db.exportQueryMenu:db.exportCsv',
            'db.exportQueryMenu:db.exportJson',
        ]);
        expect(actions.every((a) => a.contextMenuGroupId === 'navigation')).toBe(true);
        expect(actions.map((a) => a.contextMenuOrder)).toEqual([3.1, 3.2, 3.3]);

        await actions[1].run();
        expect(onExport).toHaveBeenCalledWith('csv');
    });
});
