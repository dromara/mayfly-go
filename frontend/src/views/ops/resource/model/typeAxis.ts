import { getRootContributor } from '../tree/registry';
import { resourceTypeIcon } from './useResourceTypes';
import type { ResourceTypeDesc } from '../types';

/**
 * 资源类型轴（视图轴）的统一模型。
 *
 * 为什么需要这一层：类型这个维度由本模块统一推导（列表切换条、树筛选 chip、属性定义页左栏、
 * 详情/编辑的类型标签），规范值是后端数字 `type`；资源树侧的根贡献者 `kind` 只在需要跟树
 * 打交道时经 `getRootContributor(type)?.kind` 现场换算，两个界面之间可直接传递同一值。
 *
 * 这里把两件事收口：
 * 1. 规范身份是数字 `type`（后端 `/resources/types` 下发、列表查询与属性索引都用它），
 *    `kind` 降级为「树侧贡献者适配器」，只在真正要跟树打交道时现取；
 * 2. 「哪些类型可展示、叫什么、什么图标」只在这里推导一次，消费者按自己的需要再筛
 *    （树只要占一层的、列表要全部 + 计数）。
 *
 * 开闭原则：本模块不认识任何具体类型。新增一类资产只要注册自己的 ResourceConfig 与
 * TreeContributor，这里自动多一项，无需改动本文件与任何消费者。
 */
export interface TypeAxisEntry {
    /** 后端资源类型码（轴上的规范值；0 保留给「全部类型」） */
    type: number;
    /** 类型英文键（后端 `/resources/counts` 等按它取数，属注册表身份，不在页面里再查一次） */
    key: string;
    /** 树侧根贡献者的 kind；未注册贡献者的类型在资源树里不占一层 */
    kind?: string;
    /** i18n 文案键（不在模型层翻译，保持纯函数可脱离 i18n 单测） */
    labelKey: string;
    icon: { name: string; color: string };
}

/** 「全部类型」在轴上的值（列表与树共用，避免各处写魔法 0/null） */
export const ALL_TYPES = 0;

export const isAllTypes = (type: number): boolean => !type;

/** 从类型清单派生类型轴条目（只保留可展示的，顺序沿用注册表下发的 order） */
export function buildTypeAxis(descs: readonly ResourceTypeDesc[]): TypeAxisEntry[] {
    return descs
        .map((desc) => ({
            type: desc.type,
            key: desc.key,
            kind: getRootContributor(desc.type)?.kind,
            labelKey: desc.label,
            icon: resourceTypeIcon(desc),
        }));
}

/** 数字类型 → 树侧根 kind（无根贡献者时 undefined，调用方据此决定该类型在树里不占一层） */
export function kindOfType(type: number): string | undefined {
    return type ? getRootContributor(type)?.kind : undefined;
}

/** 类型 → i18n 文案键（轴上查不到时返回 undefined，由调用方决定兜底显示） */
export function typeLabelKeyOf(entries: readonly TypeAxisEntry[], type: number): string | undefined {
    return entries.find((entry) => entry.type === type)?.labelKey;
}

/**
 * 类型 facet 可见项（列表切换条与树类型筛选下拉共用）：没有资源的类型（计数为 0）不占位。
 *
 * 计数未取到（countsReady=false）时不过滤：否则首帧只剩「全部」，等计数返回再整排冒出，
 * 布局会跳一次。
 */
export function visibleTypeItems<T extends { count: number }>(items: readonly T[], countsReady: boolean): T[] {
    if (!countsReady) {
        return [...items];
    }
    return items.filter((item) => item.count > 0);
}

/**
 * 选中类型是否应当回落「全部类型」：选中项已不在可见项里（如 0 计数被隐藏）。
 *
 * `visibleTypes` 传 null 表示不判定（计数未就绪或类型清单未加载），避免加载态把选中值误清；
 * 选中的本来就是「全部类型」时也不判。列表切换条与树筛选下拉的回落判定共用本函数。
 */
export function shouldResetTypeSelection(selected: number, visibleTypes: readonly number[] | null): boolean {
    if (isAllTypes(selected) || visibleTypes === null) {
        return false;
    }
    return !visibleTypes.includes(selected);
}
