import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const { showOverlay, hasPerm } = vi.hoisted(() => ({
    showOverlay: vi.fn(),
    hasPerm: vi.fn(() => true),
}));

vi.mock('@/components/auth/auth', () => ({ hasPerm }));
// 只替换浮层入口：其余底座导出（注册表/命令/树）保留真实实现。
// 不能 importOriginal('@/views/ops/resource')：会触发 resource.ts 的 glob 自注册，
// 把被测模块的命令提前登记，reset 后二次 import 命中的是缓存模块。
vi.mock('@/views/ops/resource', async () => {
    const base = await import('@/views/ops/resource/base');
    return { ...base, showResourceOpOverlay: showOverlay };
});
vi.mock('../api', () => ({
    redisApi: { redisInfo: { request: vi.fn() } },
}));

import { resetCommandsForTest, resolveNodeMenu, type TreeCommandCtx, type TreeNode } from '@/views/ops/resource';

let redisResource: typeof import('../resource');
const items = () => resolveNodeMenu(redisResource.RedisKind);

const makeCtx = (params: Record<string, unknown>): TreeCommandCtx => {
    const node: TreeNode = {
        key: String(params.code ?? 'redis'),
        kind: redisResource.RedisKind,
        label: String(params.name ?? 'redis'),
        hasChildren: true,
        path: [],
        params,
    };
    return {
        node,
        tree: { locate: async () => {}, refresh: () => {}, expandNode: async () => {}, getNode: () => undefined, version: 0, appendChildren: () => {} },
    };
};

beforeAll(async () => {
    resetCommandsForTest();
    redisResource = await import('../resource');
});

beforeEach(() => {
    vi.clearAllMocks();
    hasPerm.mockReturnValue(true);
});

/**
 * Redis 实例 INFO 入口接线守卫：Info.vue 曾在统一资源建模后失去全部入口沦为孤儿。
 * 这里钉住「实例节点菜单有查看信息、权限可隐藏、点击经浮层通道带实例上下文打开」，
 * 防止再次漂成无入口组件。
 */
describe('redis 实例节点「查看信息」入口', () => {
    it('实例节点菜单提供 redis.info，并受 redis:base 权限控制', () => {
        expect(items().filter((item) => item.clickId === 'redis.info')).toHaveLength(1);
        const ctx = makeCtx({ code: 'r1', name: 'local', host: '127.0.0.1:6379' });
        const item = items().find((entry) => entry.clickId === 'redis.info')!;

        expect(item.isHide(ctx)).toBe(false);
        hasPerm.mockReturnValue(false);
        expect(item.isHide(ctx)).toBe(true);
        expect(hasPerm).toHaveBeenCalledWith('redis:base');
    });

    it('点击菜单经统一浮层打开 Info 弹窗并带上 code/host/title', () => {
        const ctx = makeCtx({ code: 'r1', name: 'local', host: '127.0.0.1:6379' });

        items().find((entry) => entry.clickId === 'redis.info')!.onClickFunc(ctx);

        expect(showOverlay).toHaveBeenCalledWith('redis_info', expect.anything(), {
            code: 'r1',
            host: '127.0.0.1:6379',
            title: 'local => 127.0.0.1:6379',
        });
    });

    it('无 host 时标题回落实例名，host 传空串交由弹窗按 code 取数', () => {
        const ctx = makeCtx({ code: 'r2', name: 'standalone' });

        items().find((entry) => entry.clickId === 'redis.info')!.onClickFunc(ctx);

        expect(showOverlay).toHaveBeenCalledWith('redis_info', expect.anything(), {
            code: 'r2',
            host: '',
            title: 'standalone',
        });
    });
});
