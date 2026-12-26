// 隔离 pinia（auth.ts）与 reka-ui（index.vue）依赖，仅保留纯逻辑模型
vi.mock('@/components/auth/auth', () => ({
    hasPerm: vi.fn((code: string) => code === 'granted:perm'),
    hasPerms: vi.fn(),
}));

vi.mock('@/components/contextmenu', async () => {
    const item = await import('@/components/contextmenu/item');
    return { ...item };
});

import { beforeEach, describe, expect, it, vi } from 'vitest';

import { hasPerm } from '@/components/auth/auth';

import type { TreeCommandCtx, TreeNode } from '../types';
import {
    findTriggerCommand,
    registerCommand,
    registerMenu,
    registerNodeAction,
    resetCommandsForTest,
    resolveNodeActions,
    resolveNodeMenu,
    runTreeCommand,
    validateMenuCommands,
} from '../commands';

const makeNode = (kind: string, key = kind, params?: Record<string, unknown>): TreeNode => ({
    key,
    kind,
    label: key,
    hasChildren: false,
    path: [],
    params: params ?? {},
});
const makeCtx = (node: TreeNode): TreeCommandCtx => ({
    node,
    tree: { locate: async () => {}, refresh: () => {}, expandNode: async () => {}, getNode: () => undefined, version: 0, appendChildren: () => {} },
});

describe('tree/commands 命令与菜单注册表', () => {
    beforeEach(() => {
        resetCommandsForTest();
        vi.clearAllMocks();
        // clearAllMocks 只清调用记录不清实现：某条用例改写过权限实现会前向泄漏给后续用例
        (hasPerm as ReturnType<typeof vi.fn>).mockImplementation((code: string) => code === 'granted:perm');
    });

    it('resolveNodeMenu 只返回挂载到对应 kind 的菜单项', () => {
        registerCommand({ id: 'a.cmd1', txt: 'cmd1', handler: vi.fn() });
        registerCommand({ id: 'a.cmd2', txt: 'cmd2', handler: vi.fn() });
        registerMenu({ command: 'a.cmd1', kinds: ['k1'] });
        registerMenu({ command: 'a.cmd2', kinds: ['k2'] });

        expect(resolveNodeMenu('k1').map((i) => i.clickId)).toEqual(['a.cmd1']);
        expect(resolveNodeMenu('k2').map((i) => i.clickId)).toEqual(['a.cmd2']);
        expect(resolveNodeMenu('k3')).toEqual([]);
    });

    it('group/order 排序：同组按 order，组间按组名字典序', () => {
        registerCommand({ id: 'c', txt: 'c', handler: vi.fn() });
        registerCommand({ id: 'a', txt: 'a', handler: vi.fn() });
        registerCommand({ id: 'b', txt: 'b', handler: vi.fn() });
        registerMenu({ command: 'c', kinds: ['k'], group: 'b', order: 1 });
        registerMenu({ command: 'a', kinds: ['k'], group: 'a', order: 9 });
        registerMenu({ command: 'b', kinds: ['k'], group: 'a', order: 1 });

        expect(resolveNodeMenu('k').map((i) => i.clickId)).toEqual(['b', 'a', 'c']);
    });

    it('permission 未授权的菜单项在展示判定时被隐藏（惰性求值，随用户态实时判定）', () => {
        registerCommand({ id: 'p1', txt: 'p1', handler: vi.fn() });
        registerCommand({ id: 'p2', txt: 'p2', handler: vi.fn() });
        registerMenu({ command: 'p1', kinds: ['k'], permission: 'granted:perm' });
        registerMenu({ command: 'p2', kinds: ['k'], permission: 'denied:perm' });

        // 菜单项保留（权限不在注册期过滤），展示时经 isHide 隐藏未授权项
        const items = resolveNodeMenu('k');
        expect(items.map((i) => i.clickId)).toEqual(['p1', 'p2']);
        const ctx = makeCtx(makeNode('k'));
        expect(items[0].isHide(ctx)).toBe(false);
        expect(items[1].isHide(ctx)).toBe(true);
    });

    it('when 以 hideFunc 惰性求值，菜单点击分发到命令 handler', () => {
        const handler = vi.fn();
        registerCommand({ id: 'w', txt: 'w', handler });
        registerMenu({ command: 'w', kinds: ['k'], when: (ctx) => ctx.node.params?.show === true });

        const items = resolveNodeMenu('k');
        const shown = makeCtx(makeNode('k', 'k1', { show: true }));
        const hidden = makeCtx(makeNode('k', 'k2', { show: false }));
        expect(items[0].isHide(shown)).toBe(false);
        expect(items[0].isHide(hidden)).toBe(true);

        items[0].onClickFunc(shown);
        expect(handler).toHaveBeenCalledWith(shown);
    });

    it('findTriggerCommand 按触发方式过滤并求值 when/permission', () => {
        const handler = vi.fn();
        registerCommand({ id: 't1', txt: 't1', handler });
        registerCommand({ id: 't2', txt: 't2', handler });
        registerMenu({ command: 't1', kinds: ['k'], trigger: 'click' });
        registerMenu({ command: 't2', kinds: ['k'], trigger: 'dblclick', when: (ctx) => ctx.node.key === 'ok' });

        expect(findTriggerCommand(makeNode('k'), makeCtx(makeNode('k')).tree, 'click')?.id).toBe('t1');
        expect(findTriggerCommand(makeNode('k', 'ok'), makeCtx(makeNode('k', 'ok')).tree, 'dblclick')?.id).toBe('t2');
        expect(findTriggerCommand(makeNode('k', 'no'), makeCtx(makeNode('k', 'no')).tree, 'dblclick')).toBeUndefined();
        // 右键菜单不受 click/dblclick 声明影响
        expect(resolveNodeMenu('k')).toEqual([]);
    });

    it('validateMenuCommands 揪出挂了未注册命令的菜单项；渲染期防御性跳过不抛错', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        registerCommand({ id: 'good.cmd', txt: 'ok', handler: vi.fn() });
        registerMenu({ command: 'good.cmd', kinds: ['k'] });
        registerMenu({ command: 'ghost.cmd', kinds: ['k'] });

        const problems = validateMenuCommands();
        expect(problems).toHaveLength(1);
        expect(problems[0]).toContain('ghost.cmd');
        // 校验器本身是纯函数（不打印），告警统一由 selfCheck 启动引导输出，避免同一问题被重复打印
        expect(warn).not.toHaveBeenCalled();
        // 悬空菜单不进入渲染项（不抛错不崩树），正常菜单不受影响
        expect(resolveNodeMenu('k').map((i) => i.clickId)).toEqual(['good.cmd']);
    });

    it('注册表完整时 validateMenuCommands 静默无告警', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        registerCommand({ id: 'only.cmd', txt: 'ok', handler: vi.fn() });
        registerMenu({ command: 'only.cmd', kinds: ['k'] });
        expect(validateMenuCommands()).toEqual([]);
        expect(warn).not.toHaveBeenCalled();
    });

    it('registerCommand 会使按 kind 缓存的菜单失效（命令后注册/重注册也能立即生效）', () => {
        // 先挂菜单再注册命令：解析时缓存了「无可用菜单项」的空结果
        registerMenu({ command: 'late.cmd', kinds: ['late-kind'] });
        expect(resolveNodeMenu('late-kind')).toEqual([]);

        registerCommand({ id: 'late.cmd', txt: 'late', handler: vi.fn() });
        expect(resolveNodeMenu('late-kind').map((i) => i.clickId)).toEqual(['late.cmd']);

        // 命令重注册（HMR）后缓存也必须失效，文案取新定义
        registerCommand({ id: 'late.cmd', txt: 'late-v2', handler: vi.fn() });
        expect(resolveNodeMenu('late-kind')[0].txt).toBe('late-v2');
    });

    it('runTreeCommand 兜住同步异常与异步拒绝（不产生 unhandled rejection）', async () => {
        const error = vi.spyOn(console, 'error').mockImplementation(() => {});
        const ctx = makeCtx(makeNode('k'));

        expect(() => runTreeCommand({ id: 'sync.fail', txt: 'x', handler: () => { throw new Error('sync boom'); } }, ctx)).not.toThrow();
        runTreeCommand({ id: 'async.fail', txt: 'x', handler: async () => { throw new Error('async boom'); } }, ctx);
        await new Promise((resolve) => setTimeout(resolve, 0));

        expect(error).toHaveBeenCalledTimes(2);
        expect(String(error.mock.calls[0][0])).toContain('sync.fail');
        expect(String(error.mock.calls[1][0])).toContain('async.fail');
    });
});

/**
 * 常驻动作注册表（资源空态等不依赖手势的面）。
 *
 * 它与菜单同源但渲染点不同，一旦「权限/when 不通过仍返回」或「重复注册累加」，
 * 用户看到的就是点了没反应的按钮或一排同名按钮，且只在特定节点上出现，很难靠肉眼发现。
 */
describe('tree/commands 常驻动作注册表', () => {
    const api = makeCtx(makeNode('k')).tree;

    beforeEach(() => {
        resetCommandsForTest();
        vi.clearAllMocks();
    });

    it('只返回挂载到当前 kind 的动作，菜单挂载不串用', () => {
        registerCommand({ id: 'act.menu', txt: 'menu', handler: vi.fn() });
        registerCommand({ id: 'act.bar', txt: 'bar', handler: vi.fn() });
        registerMenu({ command: 'act.menu', kinds: ['k1'] });
        registerNodeAction({ command: 'act.bar', kinds: ['k2'] });

        expect(resolveNodeActions(makeNode('k1'), api).map((c) => c.id)).toEqual([]);
        expect(resolveNodeActions(makeNode('k2'), api).map((c) => c.id)).toEqual(['act.bar']);
    });

    it('按 order 排序；未声明 order 的回落到注册序', () => {
        registerCommand({ id: 'act.a', txt: 'a', handler: vi.fn() });
        registerCommand({ id: 'act.b', txt: 'b', handler: vi.fn() });
        registerCommand({ id: 'act.c', txt: 'c', handler: vi.fn() });
        // 乱序注册仍按 order 落位：声明顺序是 a→b→c，期望顺序是 b→c→a
        registerNodeAction({ command: 'act.a', kinds: ['k'], order: 3 });
        registerNodeAction({ command: 'act.b', kinds: ['k'], order: 1 });
        registerNodeAction({ command: 'act.c', kinds: ['k'], order: 2 });
        expect(resolveNodeActions(makeNode('k'), api).map((c) => c.id)).toEqual(['act.b', 'act.c', 'act.a']);

        // 不写 order 的项用注册序参与比较，彼此间保持声明顺序
        resetCommandsForTest();
        registerCommand({ id: 'act.a', txt: 'a', handler: vi.fn() });
        registerCommand({ id: 'act.b', txt: 'b', handler: vi.fn() });
        registerCommand({ id: 'act.c', txt: 'c', handler: vi.fn() });
        registerNodeAction({ command: 'act.a', kinds: ['k'] });
        registerNodeAction({ command: 'act.b', kinds: ['k'] });
        registerNodeAction({ command: 'act.c', kinds: ['k'], order: -1 });
        expect(resolveNodeActions(makeNode('k'), api).map((c) => c.id)).toEqual(['act.c', 'act.a', 'act.b']);
    });

    it('权限不足或 when 为假的动作不出现', () => {
        registerCommand({ id: 'act.denied', txt: 'd', handler: vi.fn() });
        registerCommand({ id: 'act.hidden', txt: 'h', handler: vi.fn() });
        registerCommand({ id: 'act.ok', txt: 'o', handler: vi.fn() });
        registerNodeAction({ command: 'act.denied', kinds: ['k'], permission: 'granted:perm' });
        registerNodeAction({ command: 'act.hidden', kinds: ['k'], when: () => false });
        registerNodeAction({ command: 'act.ok', kinds: ['k'] });

        // mock 的 hasPerm 只对 granted:perm 返 true，此处先证「有权时可见」再证「无权时隐藏」
        expect(resolveNodeActions(makeNode('k'), api).map((c) => c.id)).toEqual(['act.denied', 'act.ok']);
        (hasPerm as ReturnType<typeof vi.fn>).mockImplementation((code: string) => code !== 'granted:perm');
        expect(resolveNodeActions(makeNode('k'), api).map((c) => c.id)).toEqual(['act.ok']);
    });

    it('挂了未注册命令的动作被丢弃，不会渲染一个无内容的按钮', () => {
        registerNodeAction({ command: 'ghost.action', kinds: ['k'] });
        expect(resolveNodeActions(makeNode('k'), api)).toEqual([]);
    });

    it('重复注册（HMR 重放）替换而非累加', () => {
        registerCommand({ id: 'act.dup', txt: 'dup', handler: vi.fn() });
        registerNodeAction({ command: 'act.dup', kinds: ['k1', 'k2'] });
        registerNodeAction({ command: 'act.dup', kinds: ['k2', 'k1'] });

        expect(resolveNodeActions(makeNode('k1'), api)).toHaveLength(1);
    });

    it('同一命令的菜单面与常驻面各自去重，不会互相顶掉', () => {
        registerCommand({ id: 'act.dual', txt: 'dual', handler: vi.fn() });
        registerMenu({ command: 'act.dual', kinds: ['k'] });
        registerNodeAction({ command: 'act.dual', kinds: ['k'] });
        registerNodeAction({ command: 'act.dual', kinds: ['k'] });

        expect(resolveNodeActions(makeNode('k'), api).map((c) => c.id)).toEqual(['act.dual']);
        expect(resolveNodeMenu('k')).toHaveLength(1);
    });

    it('完整性自检也扫常驻动作面（只锁菜单面等于拼写错误漏一半）', () => {
        registerNodeAction({ command: 'ghost.action', kinds: ['k'] });

        expect(validateMenuCommands(), '常驻面引用未注册命令应被报出').toEqual([expect.stringContaining('ghost.action')]);

        registerCommand({ id: 'ghost.action', txt: 'ghost', handler: vi.fn() });
        expect(validateMenuCommands()).toEqual([]);
    });
});
