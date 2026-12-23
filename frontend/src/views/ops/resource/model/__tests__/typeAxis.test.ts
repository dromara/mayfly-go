import { describe, expect, it, beforeEach } from 'vitest';
import { ALL_TYPES, buildTypeAxis, isAllTypes, kindOfType, shouldResetTypeSelection, typeLabelKeyOf, visibleTypeItems } from '../typeAxis';
import { registerContributor, resetContributorsForTest } from '../../tree/registry';
import type { ResourceTypeDesc } from '../../types';

/**
 * 类型轴是「资源类型」这个维度的唯一推导处：列表切换条、树筛选 chip、属性定义页左栏都从它取。
 * 值空间（后端数字 type）与 type↔kind 换算若分叉，同一维度就无法在两个界面之间传递。
 */
const MACHINE = 9401;
const DB = 9402;
const NO_TREE = 9403;

const descs: ResourceTypeDesc[] = [
    { type: MACHINE, key: 'machine', label: 'tag.machine', icon: 'Server' } as ResourceTypeDesc,
    { type: DB, key: 'db', label: 'tag.db' } as ResourceTypeDesc,
    // 已注册但没注册根贡献者：列表里有它，树里不占一层
    { type: NO_TREE, key: 'milvus', label: 'tag.milvus' } as ResourceTypeDesc,
];

describe('typeAxis', () => {
    beforeEach(() => {
        resetContributorsForTest();
        registerContributor({ kind: 'ut-axis-machine', resourceType: MACHINE });
        registerContributor({ kind: 'ut-axis-db', resourceType: DB });
    });

    it('列出全部已注册类型，顺序沿用注册表下发序', () => {
        const axis = buildTypeAxis(descs);
        expect(axis.map((e) => e.type)).toEqual([MACHINE, DB, NO_TREE]);
    });

    it('条目带齐身份四件套（type/key/labelKey/icon），消费者不必再回注册表查', () => {
        const machine = buildTypeAxis(descs)[0];
        expect(machine.key).toBe('machine');
        expect(machine.labelKey).toBe('tag.machine');
        expect(machine.icon.name).toBe('Server');
        expect(machine.kind).toBe('ut-axis-machine');
    });

    it('无根贡献者的类型 kind 为空（树侧据此筛掉，列表侧照常显示）', () => {
        const axis = buildTypeAxis(descs);
        expect(axis.find((e) => e.type === NO_TREE)?.kind).toBeUndefined();
        expect(axis.filter((e) => e.kind).map((e) => e.type)).toEqual([MACHINE, DB]);
    });

    it('type → kind 换算按注册表声明', () => {
        expect(kindOfType(MACHINE)).toBe('ut-axis-machine');
        expect(kindOfType(DB)).toBe('ut-axis-db');
    });

    it('「全部」不产生假 kind', () => {
        expect(kindOfType(ALL_TYPES)).toBeUndefined();
        expect(isAllTypes(ALL_TYPES)).toBe(true);
        expect(isAllTypes(MACHINE)).toBe(false);
    });

    it('文案键查不到时返回 undefined，由调用方决定兜底显示', () => {
        const axis = buildTypeAxis(descs);
        expect(typeLabelKeyOf(axis, MACHINE)).toBe('tag.machine');
        expect(typeLabelKeyOf(axis, ALL_TYPES)).toBeUndefined();
        expect(typeLabelKeyOf(axis, 9999)).toBeUndefined();
    });

    // 开闭原则的直接证明：新类型只要注册贡献者，轴自动多一项，本模块与消费者零改动
    it('注册新类型贡献者后轴自动包含它（新增资产类型无需改本模块）', () => {
        expect(buildTypeAxis(descs).some((e) => e.kind === 'ut-axis-new')).toBe(false);
        registerContributor({ kind: 'ut-axis-new', resourceType: NO_TREE });
        const grown = buildTypeAxis(descs);
        expect(grown.find((e) => e.type === NO_TREE)?.kind).toBe('ut-axis-new');
        expect(grown.filter((e) => e.kind)).toHaveLength(3);
    });

    it('空注册表下派生为空数组而不是抛错', () => {
        resetContributorsForTest();
        const axis = buildTypeAxis(descs);
        expect(axis).toHaveLength(3);
        expect(axis.every((e) => e.kind === undefined)).toBe(true);
    });
});

describe('visibleTypeItems', () => {
    const items = [
        { value: 1, count: 3 },
        { value: 2, count: 0 },
        { value: 3, count: 1 },
    ];

    // 列表切换条与树类型筛选下拉共用：两边都不展示 0 计数类型
    it('计数就绪后隐藏 0 计数类型（全空时返回空数组）', () => {
        expect(visibleTypeItems(items, true).map((x) => x.value)).toEqual([1, 3]);
        expect(visibleTypeItems(items.map((x) => ({ ...x, count: 0 })), true)).toEqual([]);
    });

    // 未就绪时按全量项渲染：若也按 0 过滤，首帧只剩空列表，计数返回后整排冒出会跳一下
    it('计数未就绪时不过滤，保留全量项（包括暂时为 0 的）', () => {
        expect(visibleTypeItems(items, false).map((x) => x.value)).toEqual([1, 2, 3]);
    });
});

describe('shouldResetTypeSelection', () => {
    it('选中类型已不在可见项里（0 计数被隐藏）→ 回落', () => {
        expect(shouldResetTypeSelection(2, [1, 3])).toBe(true);
    });

    it('选中类型仍在可见项里 → 不回落', () => {
        expect(shouldResetTypeSelection(1, [1, 3])).toBe(false);
    });

    it('「全部类型」永不回落；可见项未就绪（null）不判定，避免加载态误清选中值', () => {
        expect(shouldResetTypeSelection(ALL_TYPES, [1, 3])).toBe(false);
        expect(shouldResetTypeSelection(2, null)).toBe(false);
    });
});
