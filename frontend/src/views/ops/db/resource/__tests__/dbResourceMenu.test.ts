import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import path from 'node:path';

const { hasPerm, createResourceOpTab, addQueryTab } = vi.hoisted(() => ({
    hasPerm: vi.fn(() => true),
    createResourceOpTab: vi.fn(),
    addQueryTab: vi.fn(),
}));

vi.mock('@/components/auth/auth', () => ({ hasPerm }));
vi.mock('@/router', () => ({ default: { resolve: vi.fn() } }));
vi.mock('@/views/ops/resource', async () => {
    const base = await import('@/views/ops/resource/base');
    return {
        ...base,
        createResourceOpTab,
        allResourceOpTabs: new Map(),
        activeResourceOpTabKey: { value: '' },
        getResourceOpTab: vi.fn(() => undefined),
    };
});
vi.mock('../../api', () => ({
    dbApi: {
        getCompatibleDbVersion: { request: vi.fn() },
        tableInfos: { request: vi.fn() },
    },
}));
vi.mock('../../db', () => ({ DbInst: { getDbNames: vi.fn() } }));

import { resolveNodeActions, resolveNodeMenu, validateMenuCommands } from '@/views/ops/resource';
import { resetCommandsForTest } from '@/views/ops/resource';
import { DbKind, DbSchemaKind, DbTableMenuKind, DbObjectMenuKind, DbSqlMenuKind, DbInstKind, DbDbsKind, DbSqlKind } from '../helpers';

/** 取指定节点 kind 的菜单项 id 序列（未注册命令会被 resolveNodeMenu 过滤掉） */
const menuIds = (kind: string) => resolveNodeMenu(kind).map((item) => item.clickId);

beforeAll(async () => {
    resetCommandsForTest();
    // 菜单注册发生在 commands.ts 的模块副作用里，必须先加载才能查到
    await import('../commands');
});

beforeEach(() => {
    createResourceOpTab.mockReset().mockResolvedValue({ componentInstance: { addQueryTab } });
    addQueryTab.mockReset();
});

/**
 * 「新建查询」的树侧入口守卫
 *
 * 这个入口存在的理由是「不想先开一张表才能写 SQL」。入口挂在哪些节点上是产品决策（规则：已确定
 * 单一库/schema 上下文的容器节点一律挂），改错了不会有任何类型或运行时报错，只会让用户右键时
 * 找不到，故在此把正反两面都锁住。
 */
describe('DB 资源树的新建查询入口', () => {
    it('菜单注册表完整（挂载引用的命令都已注册）', () => {
        expect(validateMenuCommands()).toEqual([]);
    });

    // 库与 schema 节点、它们展开出的三个分组节点（表 / 扩展对象 / SQL）都要有，漏一个就得滚回上层重右键
    it.each([
        ['库节点', DbKind],
        ['schema 节点', DbSchemaKind],
        ['表分组节点', DbTableMenuKind],
        ['扩展对象分组节点', DbObjectMenuKind],
        ['SQL 分组节点', DbSqlMenuKind],
    ])('%s 右键菜单提供新建查询', (_label, kind) => {
        expect(menuIds(kind)).toContain('db.query.new');
    });

    // 反向：库未选定的层级与具体脚本叶子不挂，否则右键菜单变成噪声且控制台不知道连哪
    it.each([
        ['实例节点', DbInstKind],
        ['库列表分组节点', DbDbsKind],
        ['SQL 模板叶子节点', DbSqlKind],
    ])('%s 不提供新建查询', (_label, kind) => {
        expect(menuIds(kind)).not.toContain('db.query.new');
    });

    it('分组节点上排在「创建表」之前：先给查询，再给建表等重操作', () => {
        const ids = menuIds(DbTableMenuKind);
        const queryIdx = ids.indexOf('db.query.new');
        // 不先卡「存在」就会漏判：两项同缺时 indexOf 同为 -1，-1 < -1 不成立但 -1 < 1 成立
        expect(queryIdx, '新建查询未挂在表分组节点上').toBeGreaterThan(-1);
        expect(queryIdx).toBeLessThan(ids.indexOf('db.table.create'));
    });
});

/**
 * 点「新建查询」后落进哪个工作区。
 *
 * 分组节点与上层节点是两个不同的树节点 key，而工作区是按库/schema 粒度命名的：若命令从 node.key
 * 推导工作区键，在 SQL 分组节点上点一下就会给同一个库多开一个资源页签（刷新入口踩过这个坑）。
 * 此处把「上层节点与分组节点解析出同一个工作区键」锁成断言，而不是依赖 params 继承的推断。
 */
describe('从各层节点新建查询复用同一工作区', () => {
    const base = { id: 7, instCode: 'local', dbCode: 'local', name: 'local', type: 'postgres', db: 'mayfly_go/public', schema: 'public', dbs: ['public'] };

    const nodeOf = (key: string, kind: string, params: Record<string, unknown>) => ({
        node: { key, kind, label: key, hasChildren: true, params },
        tree: {},
    });

    const clickNewQuery = async (key: string, kind: string, params: Record<string, unknown>) => {
        const item = resolveNodeMenu(kind).find((entry) => entry.clickId === 'db.query.new');
        expect(item, `${kind} 上没有新建查询`).toBeTruthy();
        // onClickFunc 不回吐 handler 的 Promise（菜单层不关心异步结果），故让出一个事件循环再断言
        item!.onClickFunc(nodeOf(key, kind, params));
        await new Promise((resolve) => setTimeout(resolve, 0));
    };

    it.each([
        ['schema 节点', DbSchemaKind],
        ['SQL 分组节点', DbSqlMenuKind],
        ['表分组节点', DbTableMenuKind],
        ['扩展对象分组节点', DbObjectMenuKind],
    ])('%s 点击后向工作区加查询页签', async (_label, kind) => {
        await clickNewQuery(`local.local.mayfly_go.public.${kind}`, kind, { ...base, parentKey: 'local.local.mayfly_go.public' });

        expect(createResourceOpTab).toHaveBeenCalledTimes(1);
        expect(addQueryTab).toHaveBeenCalledWith(
            { code: 'local', dbCode: 'local', instCode: 'local', dbs: ['public'], nodeKey: `local.local.mayfly_go.public.${kind}` },
            'mayfly_go/public'
        );
    });

    it('分组节点与 schema 节点解析出同一个工作区键（不多开一个资源页签）', async () => {
        await clickNewQuery('local.local.mayfly_go.public', DbSchemaKind, base);
        await clickNewQuery('local.local.mayfly_go.public.sql-menu', DbSqlMenuKind, { ...base, parentKey: 'local.local.mayfly_go.public' });

        const [schemaCall, sqlMenuCall] = createResourceOpTab.mock.calls;
        expect(sqlMenuCall[0].key).toBe(schemaCall[0].key);
    });
});

/**
 * 资源空态的常驻动作与右键菜单同源。
 *
 * 用户的原话是「还是要点一张表才出现新建查询」：菜单要手势才能看见，空态按钮不要。
 * 两面必须同时命中同一批 kind，否则会出现「菜单有、空态没有」这类分叉。
 */
describe('资源空态的常驻动作', () => {
    const api = { locate: async () => {}, refresh: () => {}, expandNode: async () => {}, getNode: () => undefined, appendChildren: () => {} };
    const actionsOf = (kind: string) =>
        resolveNodeActions({ key: 'n', kind, label: 'n', hasChildren: true, path: [], params: {} }, api as never).map((cmd) => cmd.id);

    it.each([
        ['库节点', DbKind],
        ['schema 节点', DbSchemaKind],
        ['表分组节点', DbTableMenuKind],
        ['扩展对象分组节点', DbObjectMenuKind],
        ['SQL 分组节点', DbSqlMenuKind],
    ])('选中 %s 时空态给出新建查询按钮', (_label, kind) => {
        expect(actionsOf(kind)).toContain('db.query.new');
    });

    it.each([
        ['实例节点', DbInstKind],
        ['库列表分组节点', DbDbsKind],
        ['SQL 模板叶子节点', DbSqlKind],
    ])('选中 %s 时空态不给新建查询按钮', (_label, kind) => {
        expect(actionsOf(kind)).not.toContain('db.query.new');
    });

    it('常驻动作与菜单挂载的 kind 集合完全一致（两面不分叉）', () => {
        const menuKinds = [DbKind, DbSchemaKind, DbTableMenuKind, DbObjectMenuKind, DbSqlMenuKind].filter((kind) => menuIds(kind).includes('db.query.new'));
        const actionKinds = [DbKind, DbSchemaKind, DbTableMenuKind, DbObjectMenuKind, DbSqlMenuKind].filter((kind) => actionsOf(kind).includes('db.query.new'));
        expect(actionKinds).toEqual(menuKinds);
    });

    // 刷新靠显式 order 0 占首位：不声明时它回落到全局注册序号，哪个模块先被 import 就会改变菜单顺序
    it('库节点菜单里「刷新」排在新建查询之前', () => {
        const ids = menuIds(DbKind);
        const refresh = ids.indexOf('db.node.refresh');
        const queryNew = ids.indexOf('db.query.new');

        expect(refresh, '刷新应挂在库节点菜单上').toBeGreaterThan(-1);
        expect(queryNew, '新建查询应挂在库节点菜单上').toBeGreaterThan(-1);
        expect(refresh, '刷新应排在业务动作之前').toBeLessThan(queryNew);

        // 上面三条在本模块单独加载时，靠注册序也能成立；这里再钉一次「顺序来自显式 order 而非注册先后」
        const source = readFileSync(path.resolve(import.meta.dirname, '../commands.ts'), 'utf-8');
        expect(source, '刷新必须显式声明 order 0，不得依赖全局注册序号').toMatch(/command: CmdRefresh,[^\n]*order: 0/);
    });
});
