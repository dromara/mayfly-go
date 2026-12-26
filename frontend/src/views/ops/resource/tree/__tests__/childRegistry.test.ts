import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
    getChildProviders,
    hasChildProvider,
    listChildProviders,
    providerHasChildren,
    registerChildProvider,
    resetChildProvidersForTest,
    validateChildProviders,
    type ChildProvider,
} from '../childRegistry';
import { registerContributor, resetContributorsForTest } from '../registry';
import { ERROR_KIND, LOADING_KIND, TAG_NODE_KIND, type TreeNode } from '../types';

const makeProvider = (overrides: Partial<ChildProvider> = {}): ChildProvider => ({
    id: 'ut.p',
    parentKinds: ['ut-parent'],
    order: 10,
    childKinds: ['ut-child'],
    loadChildren: async () => [],
    ...overrides,
});

const node = (overrides: Partial<TreeNode> = {}): TreeNode => ({
    key: 'ut-parent:root',
    kind: 'ut-parent',
    label: 'root',
    path: [{ kind: 'ut-parent', code: 'root' }],
    params: {},
    hasChildren: true,
    ...overrides,
});

describe('childRegistry 注册与排序', () => {
    beforeEach(() => {
        resetChildProvidersForTest();
        resetContributorsForTest();
        vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        resetChildProvidersForTest();
        resetContributorsForTest();
        vi.restoreAllMocks();
    });

    it('按父 kind 取 provider，hasChildProvider 反映是否存在', () => {
        registerChildProvider(makeProvider());
        expect(hasChildProvider('ut-parent')).toBe(true);
        expect(hasChildProvider('ut-other')).toBe(false);
        expect(getChildProviders('ut-parent').map((p) => p.id)).toEqual(['ut.p']);
    });

    it('同 id 重复注册按 id 覆盖不累加，并输出开发期告警', async () => {
        registerChildProvider(makeProvider({ order: 10 }));
        registerChildProvider(makeProvider({ order: 20 }));
        // reportDuplicateRegistration 按微任务批量合并告警
        await Promise.resolve();
        expect(listChildProviders()).toHaveLength(1);
        expect(getChildProviders('ut-parent')[0].order).toBe(20);
        expect(console.warn).toHaveBeenCalled();
    });

    it('按 (order, id 字典序) 稳定排序，与注册顺序无关', () => {
        registerChildProvider(makeProvider({ id: 'b', order: 10 }));
        registerChildProvider(makeProvider({ id: 'a', order: 10 }));
        registerChildProvider(makeProvider({ id: 'c', order: 5 }));
        expect(getChildProviders('ut-parent').map((p) => p.id)).toEqual(['c', 'a', 'b']);
    });

    it('注册时对 parentKinds/childKinds 去重', () => {
        registerChildProvider(makeProvider({ parentKinds: ['ut-parent', 'ut-parent'], childKinds: ['ut-child', 'ut-child'] }));
        const [provider] = listChildProviders();
        expect(provider.parentKinds).toEqual(['ut-parent']);
        expect(provider.childKinds).toEqual(['ut-child']);
    });

    it('providerHasChildren：父 path 为空时恒为 false，否则按 hasChildren 回调（缺省 true）', () => {
        registerChildProvider(makeProvider());
        expect(providerHasChildren('ut-parent', node({ path: [] }))).toBe(false);
        expect(providerHasChildren('ut-parent', node())).toBe(true);

        resetChildProvidersForTest();
        registerChildProvider(makeProvider({ hasChildren: (n) => n.params.allow === true }));
        expect(providerHasChildren('ut-parent', node({ params: { allow: false } }))).toBe(false);
        expect(providerHasChildren('ut-parent', node({ params: { allow: true } }))).toBe(true);
    });
});

describe('childRegistry 注册期必填校验', () => {
    beforeEach(() => {
        resetChildProvidersForTest();
        vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        resetChildProvidersForTest();
        vi.restoreAllMocks();
    });

    it.each([
        ['空 id', { id: '  ' }, /缺少 id/],
        ['空 parentKinds', { parentKinds: [] }, /parentKinds/],
        ['空 childKinds', { childKinds: [] }, /childKinds/],
        ['parentKinds 含占位 kind', { parentKinds: [LOADING_KIND] }, /parentKinds/],
        ['childKinds 含占位 kind', { childKinds: [ERROR_KIND] }, /childKinds/],
        ['order 为 0', { order: 0 }, /order 必须为正整数/],
        ['order 为负数', { order: -1 }, /order 必须为正整数/],
        ['order 非整数', { order: 1.5 }, /order 必须为正整数/],
        ['order 为 NaN', { order: Number.NaN }, /order 必须为正整数/],
        ['loadChildren 非函数', { loadChildren: null as never }, /缺少 loadChildren/],
    ])('%s 时 fail-fast 抛错', (_label, overrides, pattern) => {
        expect(() => registerChildProvider(makeProvider(overrides as Partial<ChildProvider>))).toThrow(pattern);
        expect(listChildProviders()).toHaveLength(0);
    });
});

describe('validateChildProviders 启动自检', () => {
    beforeEach(() => {
        resetChildProvidersForTest();
        resetContributorsForTest();
        vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        resetChildProvidersForTest();
        resetContributorsForTest();
        vi.restoreAllMocks();
    });

    it('parentKinds/childKinds 均有贡献者且 order 合法时返回空问题列表', () => {
        registerContributor({ kind: 'ut-parent' });
        registerContributor({ kind: 'ut-child' });
        registerChildProvider(makeProvider());
        expect(validateChildProviders()).toEqual([]);
    });

    it('parentKind 为标签节点或伪占位时报错', () => {
        registerContributor({ kind: TAG_NODE_KIND });
        registerChildProvider(makeProvider({ id: 'tag.p', parentKinds: [TAG_NODE_KIND] }));
        expect(validateChildProviders().some((p) => p.includes('tag.p') && p.includes('不允许挂载子级'))).toBe(true);
    });

    it('parentKind / childKind 无对应贡献者时报错', () => {
        registerChildProvider(makeProvider({ id: 'ghost.p', parentKinds: ['ghost-parent'], childKinds: ['ghost-child'] }));
        const problems = validateChildProviders();
        expect(problems.some((p) => p.includes('ghost.p') && p.includes('ghost-parent') && p.includes('无对应树贡献者'))).toBe(true);
        expect(problems.some((p) => p.includes('ghost.p') && p.includes('ghost-child') && p.includes('无对应树贡献者'))).toBe(true);
    });

    it('同一父 kind 下多个 provider 共用 order 时自检报错；不同父同 order 不报错', () => {
        registerContributor({ kind: 'ut-parent' });
        registerContributor({ kind: 'ut-child' });
        registerContributor({ kind: 'ut-parent2' });
        registerContributor({ kind: 'ut-child2' });
        registerChildProvider(makeProvider({ id: 'p1', parentKinds: ['ut-parent'], order: 10 }));
        registerChildProvider(makeProvider({ id: 'p2', parentKinds: ['ut-parent'], childKinds: ['ut-child2'], order: 10 }));
        registerChildProvider(makeProvider({ id: 'p3', parentKinds: ['ut-parent2'], childKinds: ['ut-child2'], order: 10 }));

        const problems = validateChildProviders();
        expect(problems.some((p) => p.includes('ut-parent') && p.includes('order=10') && p.includes('p1, p2'))).toBe(true);
        expect(problems.some((p) => p.includes('ut-parent2') && p.includes('order=10'))).toBe(false);
    });

    it('resetChildProvidersForTest 清空注册表', () => {
        registerChildProvider(makeProvider());
        expect(listChildProviders()).toHaveLength(1);
        resetChildProvidersForTest();
        expect(listChildProviders()).toHaveLength(0);
        expect(hasChildProvider('ut-parent')).toBe(false);
    });
});
