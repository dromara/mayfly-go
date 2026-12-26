import { beforeAll, describe, expect, it, vi } from 'vitest';

const { openDbManage, openDbRecordEdit, deleteDb, useI18nDeleteConfirm, deleteSuccess } = vi.hoisted(() => ({
    openDbManage: vi.fn(),
    openDbRecordEdit: vi.fn(),
    deleteDb: { request: vi.fn() },
    useI18nDeleteConfirm: vi.fn(async () => true),
    deleteSuccess: vi.fn(),
}));

// 只关心「命令挂在哪、传什么参」，浮层实现与接口调用以 spy 替身
vi.mock('../dbManage', () => ({ openDbManage, openDbRecordEdit }));
vi.mock('@/hooks/useI18n', () => ({ useI18nDeleteConfirm, Msg: { deleteSuccess } }));
vi.mock('@/components/auth/auth', () => ({ hasPerm: () => true }));
vi.mock('@/router', () => ({ default: { resolve: vi.fn() } }));
vi.mock('@/views/ops/resource', async () => {
    const base = await import('@/views/ops/resource/base');
    return {
        ...base,
        createResourceOpTab: vi.fn(),
        showResourceOpOverlay: vi.fn(),
        allResourceOpTabs: new Map(),
        activeResourceOpTabKey: { value: '' },
        getResourceOpTab: vi.fn(() => undefined),
    };
});
vi.mock('../../api', () => ({ dbApi: { deleteDb, getCompatibleDbVersion: { request: vi.fn() }, tableInfos: { request: vi.fn() } } }));
vi.mock('../../db', () => ({ DbInst: { getDbNames: vi.fn() } }));

import { resolveNodeMenu } from '@/views/ops/resource';
import { resetCommandsForTest } from '@/views/ops/resource';
import { DbInstKind, DbDbsKind, DbKind, buildDbInstNodeKey, buildDbResourceNodeKey } from '../helpers';

const menuIds = (kind: string) => resolveNodeMenu(kind).map((item) => item.clickId);

const instCode = 'YXJzgY38XO';
const dbCode = 'wnucwhg044';
const instKey = buildDbInstNodeKey(instCode);
const recordKey = buildDbResourceNodeKey(instCode, dbCode);
const instNode = {
    key: instKey,
    path: [{ kind: DbInstKind, code: instCode }],
    kind: DbInstKind,
    label: 'local',
    hasChildren: true,
    params: { instCode, code: instCode },
};
const recordNode = {
    key: recordKey,
    path: [
        { kind: DbInstKind, code: instCode },
        { kind: DbDbsKind, code: dbCode },
    ],
    parentKey: instKey,
    kind: DbDbsKind,
    label: 'test',
    hasChildren: true,
    params: { instCode, dbCode, name: 'test', authCertCode: 'dgfmievuhh', getDatabaseMode: -1, database: '', remark: '' },
};

const clickMenu = async (kind: string, command: string, node: Record<string, unknown>) => {
    const item = resolveNodeMenu(kind).find((entry) => entry.clickId === command);
    expect(item, `${kind} 上找不到 ${command}`).toBeTruthy();
    item!.onClickFunc({ node, tree: { refresh: treeRefresh } });
    await new Promise((resolve) => setTimeout(resolve, 0));
};

const treeRefresh = vi.fn();

beforeAll(async () => {
    resetCommandsForTest();
    // 命令与菜单挂载在模块副作用里完成
    await import('../commands');
});

/**
 * 库记录（实例下的数据库）配置的树侧入口。
 *
 * 统一资源列表只管到实例，库是 t_db 子资源：入口必须在树上补齐，否则重构后
 * 「实例建好了却加不了库」（旧 DbList/DbEdit 页面已删除，saveDb/deleteDb 无人调用）。
 */
describe('库记录配置的树侧命令', () => {
    it('「库管理」只挂实例节点，不挂库记录/库名节点（下层节点重复出现是噪声）', () => {
        expect(menuIds(DbInstKind)).toContain('db.manage');
        expect(menuIds(DbDbsKind)).not.toContain('db.manage');
        expect(menuIds(DbKind)).not.toContain('db.manage');
    });

    it('点「库管理」带上实例 code 与节点名（抽屉标题要用）', async () => {
        await clickMenu(DbInstKind, 'db.manage', instNode);
        expect(openDbManage).toHaveBeenCalledWith('YXJzgY38XO', 'local');
    });

    it('库记录节点提供编辑与删除，实例节点不提供（缺 dbCode 会误删）', () => {
        expect(menuIds(DbDbsKind)).toEqual(expect.arrayContaining(['db.record.edit', 'db.record.delete']));
        expect(menuIds(DbInstKind)).not.toContain('db.record.delete');
    });

    it('编辑传入库记录字段（不是整份节点 params）', async () => {
        await clickMenu(DbDbsKind, 'db.record.edit', recordNode);
        expect(openDbRecordEdit).toHaveBeenCalledWith('YXJzgY38XO', {
            code: 'wnucwhg044',
            name: 'test',
            authCertCode: 'dgfmievuhh',
            getDatabaseMode: -1,
            database: '',
            remark: '',
        });
    });

    it('删除走 dbCode 并刷新父实例节点（否则树上留着已删的库）', async () => {
        await clickMenu(DbDbsKind, 'db.record.delete', recordNode);
        expect(deleteDb.request).toHaveBeenCalledWith({ dbCode });
        expect(treeRefresh).toHaveBeenCalledWith(instKey);
    });

    it('取消删除确认时不请求接口', async () => {
        useI18nDeleteConfirm.mockResolvedValueOnce(false);
        deleteDb.request.mockClear();
        await clickMenu(DbDbsKind, 'db.record.delete', recordNode);
        expect(deleteDb.request).not.toHaveBeenCalled();
        useI18nDeleteConfirm.mockResolvedValue(true);
    });
});
