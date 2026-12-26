import { beforeEach, describe, expect, it } from 'vitest';
import { ALL_TYPES } from '../typeAxis';
import { treeUsableType, useTypeSelection } from '../typeSelection';
import { registerContributor, resetContributorsForTest } from '../../tree/registry';

describe('useTypeSelection', () => {
    beforeEach(() => {
        resetContributorsForTest();
    });

    it('每次调用返回互相独立的选中值，默认全部类型', () => {
        const listSelection = useTypeSelection();
        const treeSelection = useTypeSelection();
        expect(listSelection.value).toBe(ALL_TYPES);
        expect(treeSelection.value).toBe(ALL_TYPES);

        listSelection.value = 1;
        expect(listSelection.value).toBe(1);
        expect(treeSelection.value).toBe(ALL_TYPES);
    });

    it('treeUsableType 对无根贡献者的类型按不筛选处理', () => {
        registerContributor({ kind: 'ut-sel-machine', resourceType: 7201 });
        expect(treeUsableType(7201)).toBe(7201);
        expect(treeUsableType(9999)).toBe(ALL_TYPES);
        expect(treeUsableType(ALL_TYPES)).toBe(ALL_TYPES);
    });
});
