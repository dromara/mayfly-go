import { describe, expect, it, vi } from 'vitest';

import { registerContributor } from '../tree/registry';
import { loadResourceTypes } from '../model/useResourceTypes';
import { ERROR_KIND } from '../tree/types';
import type { TreeNodeData } from '../tree/types';
import { createTypeFilter, loadTagResources } from '../tagResources';

const typesRequest = vi.hoisted(() => vi.fn());
vi.mock('../api', () => ({ resourceApi: { types: { request: typesRequest } } }));

/**
 * 标签层取数策略专测：类型分组节点层移除后，原本由「一个分组一个懒加载节点」天然保证的
 * 三条性质全部收进 loadTagResources，必须逐条钉住：
 * ① 按类型顺序合并（同类资源仍相邻）；② 单个类型失败不拖垮整个标签；③ 未注册类型静默跳过。
 */

const TYPE_A = 'ut-tag-type-a';
const TYPE_B = 'ut-tag-type-b';
const TYPE_EMPTY = 'ut-tag-type-empty';
const TYPE_BOOM = 'ut-tag-type-boom';

const rows = (prefix: string, count: number): TreeNodeData[] =>
    Array.from({ length: count }, (_, i) => ({ key: `${prefix}.${i}`, kind: 'leaf', label: `${prefix}-${i}` }));

registerContributor({ kind: 'ut-root-a', resourceType: TYPE_A, loadRoots: async (tagPath) => rows(tagPath, 2) });
registerContributor({ kind: 'ut-root-b', resourceType: TYPE_B, loadRoots: async (tagPath) => rows(`${tagPath}-b`, 1) });
// 声明了根 kind 但不实现 loadRoots（如某资产只在子层出现）
registerContributor({ kind: 'ut-root-empty', resourceType: TYPE_EMPTY });
registerContributor({
    kind: 'ut-root-boom',
    resourceType: TYPE_BOOM,
    loadRoots: async () => {
        throw new Error('boom');
    },
});

it('按类型顺序合并，且每个贡献者收到的入参就是标签 codePath', async () => {
    const result = await loadTagResources('t1/', [TYPE_A, TYPE_B]);
    expect(result.map((n) => n.key)).toEqual(['t1/.0', 't1/.1', 't1/-b.0']);
});

it('未注册 / 未实现 loadRoots 的类型当空处理，不产生错误行', async () => {
    expect(await loadTagResources('t1/', ['ut-unknown-type'])).toEqual([]);
    expect(await loadTagResources('t1/', [TYPE_EMPTY])).toEqual([]);
});

it('单个类型取数失败：其余类型照常返回，末尾补一条指向标签的重试行', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    const result = await loadTagResources('t1/', [TYPE_A, TYPE_BOOM, TYPE_B]);

    expect(result.map((n) => n.key)).toEqual(['t1/.0', 't1/.1', 't1/-b.0', 't1/__load_error']);
    const errorRow = result[result.length - 1];
    expect(errorRow.kind).toBe(ERROR_KIND);
    // retryTarget 必须是标签节点本身：重试点亮整个标签的取数（与 useLazyTree 的错误占位同一协议）
    expect(errorRow.params).toEqual({ retryTarget: 't1/' });
    expect(err).toHaveBeenCalled();

    err.mockRestore();
});

it('全部类型失败时只剩重试行（不返回空集，避免看着像「这个标签没有资源」）', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    const result = await loadTagResources('t1/', [TYPE_BOOM]);

    expect(result).toHaveLength(1);
    expect(result[0].kind).toBe(ERROR_KIND);

    err.mockRestore();
});

describe('createTypeFilter', () => {
    const ROOT = 'ut-filter-root';
    const MACHINE_TYPE = 9201;
    const REDIS_TYPE = 9202;
    registerContributor({ kind: ROOT, resourceType: MACHINE_TYPE });

    it('标签层按骨架声明的类型清单判定：未展开的标签不得被整批隐藏（否则选完类型树就空了）', () => {
        const filter = createTypeFilter(ROOT);
        expect(filter({ kind: 'tag', params: { resourceTypes: [MACHINE_TYPE] } })).toBe(true);
        expect(filter({ kind: 'tag', params: { resourceTypes: [REDIS_TYPE] } })).toBe(false);
    });

    it('资源层按 path 首段 root kind 判定：任意深度子节点随资源根可见，标签/空 path 不命中', () => {
        const filter = createTypeFilter(ROOT);

        expect(filter({ kind: ROOT, path: [{ kind: ROOT, code: 'm1' }] })).toBe(true);
        // 深层子节点（凭证/库/表）的 path 首段仍是资源根，不设深度上限
        expect(
            filter({
                kind: 'ut-cert',
                path: [
                    { kind: ROOT, code: 'm1' },
                    { kind: 'ut-cert', code: 'ac1' },
                ],
            })
        ).toBe(true);
        expect(filter({ kind: 'ut-redis', path: [{ kind: 'ut-other-root', code: 'r1' }] })).toBe(false);
        expect(filter({ kind: 'tag', path: [] })).toBe(false);
        expect(filter({ kind: 'leaf' })).toBe(false);
    });

    it('第 13 层子节点仍随根类型可见（按 path 首段判定，无祖先深度上限）', () => {
        const filter = createTypeFilter(ROOT);
        const path = [
            { kind: ROOT, code: 'm1' },
            ...Array.from({ length: 12 }, (_, i) => ({ kind: `ut-level-${i + 1}`, code: `c${i + 1}` })),
        ];
        expect(path).toHaveLength(13);
        expect(filter({ kind: 'ut-deepest', path })).toBe(true);
    });
});
