/**
 * 树外节点动作视图（useNodeActions）的解析契约。
 *
 * 这里的断言分别对应真机踩过的四个坑：作用对象文本必须是转义后的（屏幕曾直接印出 db.table）、
 * 版本推进后必须重新解析（节点索引不是响应式的，漏订阅就会把游离节点交给命令）、
 * 节点摘除后视图必须同时清空、动作过滤必须与右键菜单同源（权限或 when 变了要立刻掉出视图）。
 */
import { computed, ref } from 'vue';
import { beforeEach, expect, it, vi } from 'vitest';

import { hasPerm } from '@/components/auth/auth';

import { registerCommand, registerNodeAction, resetCommandsForTest } from '../commands';
import { resolveActionView } from '../useNodeActions';
import type { TreeApi, TreeNode } from '../types';

// 常驻动作与菜单共用准入：只验「过滤确实生效」，具体语义由 commands 的用例覆盖
vi.mock('@/components/auth/auth', () => ({
    hasPerm: vi.fn((code: string) => code === 'granted:perm'),
    hasPerms: vi.fn(),
}));

const version = ref(0);

/** 与真实树同构：索引是裸 Map（非响应式），只有 version 是响应式的 */
const makeTree = (index: Map<string, TreeNode>): TreeApi => ({
    locate: async () => {},
    refresh: () => {},
    expandNode: async () => {},
    getNode: (key: string) => index.get(key),
    get version() {
        return version.value;
    },
    appendChildren: () => {},
});

const makeNode = (key: string, kind: string, label: string, params?: Record<string, unknown>): TreeNode => ({
    key,
    kind,
    label,
    hasChildren: true,
    path: [],
    params: params ?? {},
});

beforeEach(() => {
    resetCommandsForTest();
    vi.clearAllMocks();
    // clearAllMocks 只清调用记录不清实现，某条用例改写过权限会前向泄漏
    (hasPerm as ReturnType<typeof vi.fn>).mockImplementation((code: string) => code === 'granted:perm');
    version.value = 0;
});

it('菜单类节点的作用对象走单源转义，不把 i18n key 交出去', () => {
    const index = new Map([['db.table', { ...makeNode('db.table', 'db/table-menu', ''), labelKey: 'db.table' }]]);

    const view = resolveActionView(makeTree(index), 'db.table');

    expect(view?.label).not.toBe('db.table');
    expect(view?.label, '菜单节点的 labelKey 应被翻译成可读文案').toBeTruthy();
});

it('原始名称与 displayLabel 覆盖按原样展示', () => {
    const index = new Map([
        ['orders', makeNode('orders', 'db/table', 'orders')],
        ['host', { ...makeNode('host', 'machine/instance', '10.0.0.1'), displayLabel: '内网机器 10.0.0.1' }],
    ]);
    const tree = makeTree(index);

    expect(resolveActionView(tree, 'orders')?.label).toBe('orders');
    expect(resolveActionView(tree, 'host')?.label).toBe('内网机器 10.0.0.1');
});

// 宿主只在 computed 里调本函数：不订阅 version 则 computed 缓存住旧节点，刷新后动作作用在已游离的对象上
it('树版本推进后重新解析，视图跟着换成新的活节点', () => {
    const index = new Map([['t1', makeNode('t1', 'db/table', 'orders')]]);
    const tree = makeTree(index);
    const view = computed(() => resolveActionView(tree, 't1'));

    expect(view.value?.label).toBe('orders');

    // 刷新：同名节点换了对象，旧对象不再在索引里
    index.set('t1', makeNode('t1', 'db/table', 'orders_v2'));
    version.value++;

    expect(view.value?.label).toBe('orders_v2');
});

it('节点被摘除或未选中时视图为空，动作与文案同时失效', () => {
    const index = new Map([['t1', makeNode('t1', 'db/table', 'orders')]]);
    const tree = makeTree(index);
    const view = computed(() => resolveActionView(tree, 't1'));

    expect(view.value).not.toBeNull();

    index.delete('t1');
    version.value++;

    expect(view.value, '节点已不在树上时不该再给出动作').toBeNull();
    expect(resolveActionView(tree, ''), '未选中节点不该给出作用对象').toBeNull();
});

it('动作解析与注册表同源：权限不足或 when 为假的不进视图', () => {
    registerCommand({ id: 'act.ok', txt: 'ok', handler: vi.fn() });
    registerCommand({ id: 'act.denied', txt: 'denied', handler: vi.fn() });
    registerCommand({ id: 'act.hidden', txt: 'hidden', handler: vi.fn() });
    registerNodeAction({ command: 'act.ok', kinds: ['db/table'] });
    registerNodeAction({ command: 'act.denied', kinds: ['db/table'], permission: 'locked:perm' });
    registerNodeAction({ command: 'act.hidden', kinds: ['db/table'], when: (ctx) => ctx.node.params.ready === true });
    const index = new Map([['t1', makeNode('t1', 'db/table', 'orders')]]);

    expect(resolveActionView(makeTree(index), 't1')?.actions.map((c) => c.id)).toEqual(['act.ok']);

    // when 依赖节点上下文：上下文变了（水合出参数）动作就该出现
    index.set('t1', makeNode('t1', 'db/table', 'orders', { ready: true }));
    version.value++;

    expect(resolveActionView(makeTree(index), 't1')?.actions.map((c) => c.id)).toEqual(['act.ok', 'act.hidden']);
});
