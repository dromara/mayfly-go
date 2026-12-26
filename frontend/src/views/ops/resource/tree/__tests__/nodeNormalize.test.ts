import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { registerChildProvider, resetChildProvidersForTest } from '../childRegistry';
import { encodeNodePath } from '../nodePath';
import { childKeyScope, normalizeNodeData, resolveNodeHasChildren, warnDuplicateNodeKeys } from '../nodeNormalize';
import { registerContributor, resetContributorsForTest } from '../registry';
import type { TreeNodeData } from '../types';

const resetAll = () => {
    resetContributorsForTest();
    resetChildProvidersForTest();
};

describe('nodeNormalize 归一规则', () => {
    let warnSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        resetAll();
        warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {});
        registerContributor({ kind: 'nn-leaf' });
        registerContributor({ kind: 'nn-parent', hasChildren: true });
        registerContributor({ kind: 'nn-locate', locateCode: (n) => n.params.code as string });
        registerContributor({ kind: 'nn-release', releaseOnCollapse: true });
    });

    afterEach(() => {
        resetAll();
        vi.restoreAllMocks();
    });

    it('path 非空时按 path 派生 key，忽略不一致的 d.key 并 DEV 告警', () => {
        const n = normalizeNodeData({
            key: 'raw-key',
            kind: 'nn-leaf',
            label: 'L',
            path: [{ kind: 'nn-leaf', code: 'a' }],
        });
        expect(n.key).toBe(encodeNodePath([{ kind: 'nn-leaf', code: 'a' }]));
        expect(n.path).toEqual([{ kind: 'nn-leaf', code: 'a' }]);
        expect(warnSpy).toHaveBeenCalledWith(expect.stringContaining('节点 key 与 path 不一致'));
    });

    it('path 为空/缺省时保留原 key（标签骨架），path 归一为空数组、params 兜底空对象', () => {
        const n = normalizeNodeData({ key: 'tag1/', kind: 'tag', label: 't' });
        expect(n.key).toBe('tag1/');
        expect(n.path).toEqual([]);
        expect(n.params).toEqual({});
        expect(warnSpy).not.toHaveBeenCalled();
    });

    it('key 与 path 一致时不告警', () => {
        const path = [{ kind: 'nn-leaf', code: 'ok' }];
        const n = normalizeNodeData({ key: encodeNodePath(path), kind: 'nn-leaf', label: 'L', path });
        expect(n.key).toBe('nn-leaf:ok');
        expect(warnSpy).not.toHaveBeenCalled();
    });

    it('标签分支作用域：key = 标签 codePath + path 编码并写入 keyScope，贡献者原 path key 不告警', () => {
        const path = [{ kind: 'nn-leaf', code: 'a' }];
        const n = normalizeNodeData({ key: encodeNodePath(path), kind: 'nn-leaf', label: 'L', path }, 'tag1/', [], 'tag1/');
        expect(n.key).toBe('tag1/nn-leaf:a');
        expect(n.keyScope).toBe('tag1/');
        expect(n.path).toEqual(path);
        expect(warnSpy).not.toHaveBeenCalled();

        // 已带作用域的节点重新归一：未显式传 scope 时沿用自身 keyScope，key 保持不变
        const again = normalizeNodeData(n);
        expect(again.key).toBe('tag1/nn-leaf:a');
        expect(again.keyScope).toBe('tag1/');
    });

    it('childKeyScope：标签节点以其 codePath 为子级作用域，资源节点后代继承自身作用域', () => {
        expect(childKeyScope({ kind: 'tag', key: 'tag1/' })).toBe('tag1/');
        expect(childKeyScope({ kind: 'nn-leaf', key: 'tag1/nn-leaf:a', keyScope: 'tag1/' })).toBe('tag1/');
        expect(childKeyScope({ kind: 'nn-leaf', key: 'nn-leaf:a' })).toBeUndefined();
    });

    it('子节点 path 必须是父 path 追加一段，错前缀/错长度 DEV 告警', () => {
        const parentPath = [{ kind: 'nn-parent', code: 'p' }];
        const childPath = [...parentPath, { kind: 'nn-leaf', code: 'c' }];
        normalizeNodeData({ key: encodeNodePath(childPath), kind: 'nn-leaf', label: 'L', path: childPath }, 'nn-parent:p', parentPath);
        expect(warnSpy).not.toHaveBeenCalled();

        normalizeNodeData({ key: 'x', kind: 'nn-leaf', label: 'L', path: [{ kind: 'nn-leaf', code: 'c' }] }, 'nn-parent:p', parentPath);
        expect(warnSpy).toHaveBeenCalledWith(expect.stringContaining('子节点 path 与父 path 不连续'));
    });

    it('声明 locateCode 时返回值必须等于 path 末段 code，否则 DEV 告警', () => {
        normalizeNodeData({
            key: 'nn-locate:same',
            kind: 'nn-locate',
            label: 'L',
            path: [{ kind: 'nn-locate', code: 'same' }],
            params: { code: 'same' },
        });
        expect(warnSpy).not.toHaveBeenCalled();

        normalizeNodeData({
            key: 'ignored',
            kind: 'nn-locate',
            label: 'L',
            path: [{ kind: 'nn-locate', code: 'path-code' }],
            params: { code: 'other-code' },
        });
        expect(warnSpy).toHaveBeenCalledWith(expect.stringContaining('locateCode 与 path 末段不一致'));
    });

    it('locateCode 抛错时记录告警而不中断归一', () => {
        registerContributor({
            kind: 'nn-locate-throw',
            locateCode: () => {
                throw new Error('boom');
            },
        });
        const n = normalizeNodeData({
            key: 'ignored',
            kind: 'nn-locate-throw',
            label: 'L',
            path: [{ kind: 'nn-locate-throw', code: 'x' }],
        });
        expect(n.key).toBe('nn-locate-throw:x');
        expect(warnSpy).toHaveBeenCalledWith(expect.stringContaining('locateCode 校验失败'), expect.any(Error));
    });

    it('contributor 声明 releaseOnCollapse 时继承，显式 false 优先', () => {
        const inherited = normalizeNodeData({ key: 'r', kind: 'nn-release', label: 'L', path: [{ kind: 'nn-release', code: 'a' }] });
        expect(inherited.releaseOnCollapse).toBe(true);
        const explicit = normalizeNodeData({
            key: 'nn-release:a',
            kind: 'nn-release',
            label: 'L',
            path: [{ kind: 'nn-release', code: 'a' }],
            releaseOnCollapse: false,
        } as TreeNodeData & { releaseOnCollapse?: boolean });
        expect(explicit.releaseOnCollapse).toBe(false);
    });

    it('同父重复 key 时 DEV 告警并带出重复 key 与 kind', () => {
        warnDuplicateNodeKeys(
            [
                { key: 'k1', kind: 'nn-leaf' },
                { key: 'k1', kind: 'nn-parent' },
                { key: 'k2', kind: 'nn-leaf' },
            ],
            'parent'
        );
        expect(warnSpy).toHaveBeenCalledTimes(1);
        expect(warnSpy).toHaveBeenCalledWith(expect.stringContaining('key=k1 kinds=nn-leaf,nn-parent'));

        warnSpy.mockClear();
        warnDuplicateNodeKeys([
            { key: 'k1', kind: 'nn-leaf' },
            { key: 'k2', kind: 'nn-leaf' },
        ]);
        expect(warnSpy).not.toHaveBeenCalled();
    });
});

describe('resolveNodeHasChildren 判定优先级', () => {
    beforeEach(() => {
        resetAll();
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        registerContributor({ kind: 'nh-leaf' });
        registerContributor({ kind: 'nh-parent', hasChildren: true });
        registerContributor({ kind: 'nh-fn', hasChildren: (n) => n.params.dynamic === true });
    });

    afterEach(() => {
        resetAll();
        vi.restoreAllMocks();
    });

    const node = (kind: string, overrides: Partial<TreeNodeData> = {}): TreeNodeData => ({
        key: 'k',
        kind,
        label: 'L',
        ...overrides,
    });

    it('显式 hasChildren 优先于贡献者与 provider', () => {
        expect(resolveNodeHasChildren(node('nh-parent', { hasChildren: false }))).toBe(false);
        expect(resolveNodeHasChildren(node('nh-leaf', { hasChildren: true }))).toBe(true);
    });

    it('未显式声明时取贡献者判定（布尔或函数）', () => {
        expect(resolveNodeHasChildren(node('nh-leaf'))).toBe(false);
        expect(resolveNodeHasChildren(node('nh-parent'))).toBe(true);
        expect(resolveNodeHasChildren(node('nh-fn', { params: { dynamic: true } }))).toBe(true);
        expect(resolveNodeHasChildren(node('nh-fn', { params: { dynamic: false } }))).toBe(false);
    });

    it('贡献者为空时由 provider 判定（父 path 为空则 provider 不声称可展开）', () => {
        registerChildProvider({
            id: 'nh.p',
            parentKinds: ['nh-leaf'],
            order: 1,
            childKinds: ['nh-child'],
            loadChildren: async () => [],
        });
        expect(resolveNodeHasChildren(node('nh-leaf', { path: [{ kind: 'nh-leaf', code: 'a' }] }))).toBe(true);
        expect(resolveNodeHasChildren(node('nh-leaf', { path: [] }))).toBe(false);
    });

    it('provider 的 hasChildren 回调可动态收窄', () => {
        registerChildProvider({
            id: 'nh.p2',
            parentKinds: ['nh-leaf'],
            order: 1,
            childKinds: ['nh-child'],
            hasChildren: (n) => n.params.allow === true,
            loadChildren: async () => [],
        });
        const path = [{ kind: 'nh-leaf', code: 'a' }];
        expect(resolveNodeHasChildren(node('nh-leaf', { path, params: { allow: true } }))).toBe(true);
        expect(resolveNodeHasChildren(node('nh-leaf', { path, params: { allow: false } }))).toBe(false);
    });
});
