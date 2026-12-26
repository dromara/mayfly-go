import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { registerRefLeaf, validateRefLeaves } from '../refLeaves';
import { registerContributor, resetContributorsForTest } from '../tree/registry';

/**
 * 引用叶子声明自检（DEV 启动期）：引用面板按 kind 查表、按 rootResourceTypes 加载标签树根，
 * 任一处对不上该资源在引用面板里会静默消失——启动期必须显式报出。
 */
describe('引用叶子声明自检 validateRefLeaves', () => {
    beforeEach(() => {
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        resetContributorsForTest();
    });

    afterEach(() => {
        resetContributorsForTest();
        vi.restoreAllMocks();
    });

    it('kind 无贡献者 / 贡献者未声明 selectable / rootResourceTypes 无根贡献者都要报出', () => {
        registerRefLeaf({
            kind: 'vl-kind',
            rootResourceTypes: [901],
            build: () => ({ resourceType: 'x', label: 'l', extra: {} }),
        });

        let problems = validateRefLeaves();
        expect(problems.some((p) => p.includes('vl-kind') && p.includes('无对应树贡献者'))).toBe(true);
        expect(problems.some((p) => p.includes('901'))).toBe(true);

        // 贡献者存在但未声明 selectable：选择场景选不到该节点
        registerContributor({ kind: 'vl-kind' });
        problems = validateRefLeaves();
        expect(problems.some((p) => p.includes('vl-kind') && p.includes('未声明 selectable'))).toBe(true);

        // 贡献者声明 selectable + 根贡献者登记该资源类型 → 该 kind 不再报问题
        registerContributor({ kind: 'vl-kind', selectable: true });
        registerContributor({ kind: 'vl-root', resourceType: 901, loadRoots: async () => [] });
        problems = validateRefLeaves();
        expect(problems.filter((p) => p.includes('vl-kind'))).toEqual([]);
    });

    it('多根声明只认领已注册根类型，未注册的根类型仍逐项报出', () => {
        registerContributor({ kind: 'vl-multi', selectable: true });
        registerContributor({ kind: 'vl-root-ok', resourceType: 902, loadRoots: async () => [] });
        registerRefLeaf({ kind: 'vl-multi', rootResourceTypes: [902, 903], build: () => ({ resourceType: 'x', label: 'l', extra: {} }) });

        const problems = validateRefLeaves();
        expect(problems.some((p) => p.includes('vl-multi') && p.includes('903'))).toBe(true);
        expect(problems.some((p) => p.includes('vl-multi') && p.includes('902'))).toBe(false);
    });
});
