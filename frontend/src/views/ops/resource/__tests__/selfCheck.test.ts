import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// 隔离 auth（pinia）与 contextmenu（reka-ui）依赖，仅测自检聚合逻辑
vi.mock('@/components/auth/auth', () => ({
    hasPerm: vi.fn(() => true),
    hasPerms: vi.fn(),
}));
vi.mock('@/components/contextmenu', async () => {
    const item = await import('@/components/contextmenu/item');
    return { ...item };
});

import { registerResource, resetResourcesForTest } from '../resourceRegistry';
import { registerContributor, resetContributorsForTest } from '../tree/registry';
import { registerChildProvider, resetChildProvidersForTest } from '../tree/childRegistry';
import { registerMenu, resetCommandsForTest } from '../tree/commands';
import { registerRefLeaf, resetRefLeavesForTest } from '../refLeaves';
import { resourceRegistryDigest, resourceSelfChecks, runResourceStartupSelfChecks, validateAllResourceRegistrations } from '../selfCheck';

const resetAll = () => {
    resetResourcesForTest();
    resetContributorsForTest();
    resetChildProvidersForTest();
    resetCommandsForTest();
    resetRefLeavesForTest();
};

/**
 * 启动期自检聚合：每个不变量是纯校验器，统一由清单登记、统一归因与打印；
 * 新增校验项只需加清单一项，不修改启动引导层。
 */
describe('资源底座启动期自检 selfCheck', () => {
    beforeEach(() => {
        resetAll();
        vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        resetAll();
        vi.restoreAllMocks();
    });

    it('validateAllResourceRegistrations 汇总全部校验并带归因前缀', () => {
        // tree-links：注册了资源类型但根贡献者缺 loadRoots
        registerResource(778, { resourceType: 778 });
        registerContributor({ kind: 'sc-root-missing-roots', resourceType: 778 });
        // contributor-resource-types：同类型被两个贡献者声明为根
        registerContributor({ kind: 'sc-root-a', resourceType: 777 });
        registerContributor({ kind: 'sc-root-b', resourceType: 777, loadRoots: async () => [] });
        // kind-format：kind 含路径分隔符
        registerContributor({ kind: 'sc/bad:kind' });
        // child-providers：父 kind 无对应贡献者
        registerChildProvider({ id: 'sc-provider', parentKinds: ['sc-ghost-parent'], order: 1, childKinds: ['sc-ghost-child'], loadChildren: async () => [] });
        // menu-commands：菜单引用了未注册命令
        registerMenu({ command: 'ghost.sc', kinds: ['k'] });
        // ref-leaves：叶子 kind 无对应贡献者
        registerRefLeaf({ kind: 'sc-leaf', rootResourceTypes: [777], build: () => ({ resourceType: 'x', label: '', extra: {} }) });

        const problems = validateAllResourceRegistrations();
        expect(problems.some((p) => p.startsWith('[tree-links]') && p.includes('loadRoots'))).toBe(true);
        expect(problems.some((p) => p.startsWith('[contributor-resource-types]') && p.includes('777'))).toBe(true);
        expect(problems.some((p) => p.startsWith('[kind-format]') && p.includes('sc/bad:kind'))).toBe(true);
        expect(problems.some((p) => p.startsWith('[child-providers]') && p.includes('sc-provider'))).toBe(true);
        expect(problems.some((p) => p.startsWith('[menu-commands]') && p.includes('ghost.sc'))).toBe(true);
        expect(problems.some((p) => p.startsWith('[ref-leaves]') && p.includes('sc-leaf'))).toBe(true);
    });

    it('runResourceStartupSelfChecks 统一以 [resource] 前缀告警并返回问题列表', () => {
        registerMenu({ command: 'ghost.sc2', kinds: ['k'] });

        const problems = runResourceStartupSelfChecks();
        expect(problems.length).toBeGreaterThan(0);
        const warn = console.warn as unknown as ReturnType<typeof vi.fn>;
        expect(warn).toHaveBeenCalled();
        expect(String(warn.mock.calls[0][0])).toBe(`[resource] ${problems[0]}`);
    });

    it('自检清单可扩展：新增一项即被聚合执行', () => {
        resourceSelfChecks.push({ name: 'custom-check', run: () => ['custom problem'] });
        try {
            expect(validateAllResourceRegistrations()).toContain('[custom-check] custom problem');
        } finally {
            resourceSelfChecks.pop();
        }
    });
});

/**
 * 装配摘要（DEV 启动日志）：把「各模块自注册到底装了什么」变成可观测事实——
 * 每个已加载类型一行：类型 / 根贡献者 / 声明式扩展条数，按类型数值升序。
 */
describe('启动装配摘要 resourceRegistryDigest', () => {
    beforeEach(() => {
        resetAll();
    });
    afterEach(() => {
        resetAll();
    });

    it('每个已加载类型一行，按类型数值升序，含根贡献者与扩展条数', () => {
        registerResource(20, {
            resourceType: 20,
            list: {
                rowActions: [{ key: 'a', labelKey: 'x' }, { key: 'b', labelKey: 'y' }],
                liveColumns: [{ key: 'l', labelKey: 'x', loader: async () => ({}) }],
                toolbarActions: [{ key: 't', labelKey: 'x' }],
            },
        });
        registerContributor({ kind: 'dg-root-20', resourceType: 20, loadRoots: async () => [] });
        registerContributor({ kind: 'dg-child', resourceType: 21 });
        registerChildProvider({ id: 'dg.p', parentKinds: ['dg-root-20'], order: 1, childKinds: ['dg-child'], loadChildren: async () => [] });
        registerResource(3, { resourceType: 3 });

        const lines = resourceRegistryDigest();
        expect(lines.length).toBe(2);
        // 数值序：3 在 20 前（不能按字符串排序）
        expect(lines[0]).toBe('type=3 root=- rowActions=0 liveColumns=0 toolbarActions=0 childProviders=0');
        expect(lines[1]).toBe('type=20 root=dg-root-20 rowActions=2 liveColumns=1 toolbarActions=1 childProviders=1');
    });
});
